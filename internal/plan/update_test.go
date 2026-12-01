package plan

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"

	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/fakeengine"
	"github.com/fardani235/docker-desk/internal/jobs"
)

// ---- 2.1 the parsers -------------------------------------------------------

func TestParseBytes(t *testing.T) {
	ok := map[string]int64{
		"512m": 512 * mib, "1g": gib, "1G": gib, "1.5g": gib + gib/2, "64M": 64 * mib,
		"100k": 100 * kib, "4096": 4096, "4096b": 4096, "2gb": 2 * gib, "2GiB": 2 * gib,
		"512 m": 512 * mib, " 1g ": gib, "0.5m": mib / 2,
	}
	for in, want := range ok {
		got, set, err := ParseBytes(in)
		if err != nil || !set || got != want {
			t.Errorf("ParseBytes(%q) = %d, %v, %v; want %d", in, got, set, err, want)
		}
	}
	if _, set, err := ParseBytes("  "); set || err != nil {
		t.Errorf("an empty field leaves the value: set %v err %v", set, err)
	}
	for _, in := range []string{"1t", "abc", "1.g", ".5g", "-1g", "1,5g", "5ib", "1e9", "1g; rm -rf /", "99999999999999999999g", "1.1234567890g"} {
		if _, _, err := ParseBytes(in); err == nil {
			t.Errorf("ParseBytes(%q) accepted", in)
		}
	}
}

func TestParseMemoryAndSwap(t *testing.T) {
	if _, _, err := ParseMemory("0"); err == nil || !strings.Contains(err.Error(), "leave the value") {
		t.Errorf("0: %v", err)
	}
	if _, _, err := ParseMemory("5m"); err == nil || !strings.Contains(err.Error(), "6 MiB") {
		t.Errorf("below the floor: %v", err)
	}
	if n, _, err := ParseMemory("6m"); err != nil || n != 6*mib {
		t.Errorf("the floor: %d %v", n, err)
	}
	if n, set, err := ParseSwap("-1"); err != nil || !set || n != -1 {
		t.Errorf("unlimited swap: %d %v %v", n, set, err)
	}
	if _, _, err := ParseSwap("0"); err == nil || !strings.Contains(err.Error(), "-1 for unlimited") {
		t.Errorf("0 swap: %v", err)
	}
	if _, _, err := ParseSwap("-2"); err == nil {
		t.Error("-2 swap accepted")
	}
}

func TestParseCPUs(t *testing.T) {
	ok := map[string]int64{"1": 1e9, "1.5": 15e8, "0.25": 25e7, "2.125": 2125e6, "0.01": 1e7, ".5": 5e8, " 4 ": 4e9}
	for in, want := range ok {
		got, set, err := ParseCPUs(in)
		if err != nil || !set || got != want {
			t.Errorf("ParseCPUs(%q) = %d %v %v, want %d", in, got, set, err, want)
		}
	}
	for in, want := range map[string]string{
		"1.2345": "three decimals", "0": "leave the value", "0.000": "leave the value",
		"-1": "not a CPU count", "1.": "not a CPU count", ".": "not a CPU count", "two": "not a CPU count", "1e3": "not a CPU count",
		"0.001": "below 0.01 CPUs", "0.009": "below 0.01 CPUs",
	} {
		if _, _, err := ParseCPUs(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseCPUs(%q): %v, want %q", in, err, want)
		}
	}
}

func TestParseCounts(t *testing.T) {
	if n, set, err := ParseShares("512"); err != nil || !set || n != 512 {
		t.Errorf("shares: %d %v %v", n, set, err)
	}
	for _, in := range []string{"0", "-5", "1.5", "300000", "x"} {
		if _, _, err := ParseShares(in); err == nil {
			t.Errorf("shares %q accepted", in)
		}
	}
	if n, _, err := ParseCPUQuota("50000"); err != nil || n != 50000 {
		t.Errorf("quota: %d %v", n, err)
	}
	if _, _, err := ParseCPUQuota("999"); err == nil {
		t.Error("quota below the daemon's 1000 accepted")
	}
	if n, _, err := ParseCPUPeriod("100000"); err != nil || n != 100000 {
		t.Errorf("period: %d %v", n, err)
	}
	for _, in := range []string{"500", "2000000"} {
		if _, _, err := ParseCPUPeriod(in); err == nil {
			t.Errorf("period %q accepted", in)
		}
	}
	for in, want := range map[string]int64{"100": 100, "0": 0, "-1": 0} {
		n, set, err := ParsePids(in)
		if err != nil || !set || n != want {
			t.Errorf("pids %q: %d %v %v", in, n, set, err)
		}
	}
	if _, set, _ := ParsePids(""); set {
		t.Error("an empty process limit is not a removal")
	}
	for _, in := range []string{"-2", "1.5", "lots"} {
		if _, _, err := ParsePids(in); err == nil {
			t.Errorf("pids %q accepted", in)
		}
	}
	for in, ok := range map[string]bool{"0-3": true, "0,2": true, "1": true, "0-1,4-7": true, "3-1": false, "a": false, "0;1": false, "0-": false, " ": true} {
		_, _, err := ParseCpuset(in)
		if (err == nil) != ok {
			t.Errorf("cpuset %q: %v", in, err)
		}
	}
}

func TestPrefillRoundTrips(t *testing.T) {
	l := Limits{Memory: 512 * mib, MemorySwap: gib + 512*mib, MemoryReservation: 100000001, NanoCPUs: 15e8, CPUShares: 512, CpusetCpus: "0-1", PidsLimit: 100,
		Restart: RestartSpec{Name: "on-failure", MaximumRetryCount: 3}}
	in := Prefill(l)
	want := UpdateInput{Memory: "512m", Swap: "1536m", Reservation: "100000001", CPUs: "1.5", Shares: "512", Cpuset: "0-1", Pids: "100", Restart: "on-failure:3"}
	if in != want {
		t.Fatalf("prefill %+v, want %+v", in, want)
	}
	if _, err := ParseUpdate(l, in, 4); err == nil || !strings.Contains(err.Error(), "nothing to change") {
		t.Errorf("the untouched form sends something: %v", err)
	}
	if u := Prefill(Limits{Restart: RestartSpec{Name: "no"}}); u != (UpdateInput{Restart: "no"}) {
		t.Errorf("an unlimited container's form is not empty: %+v", u)
	}
	if u := Prefill(Limits{MemorySwap: -1, NanoCPUs: 1234567890}); u.Swap != "-1" || u.CPUs != "1.23456789" {
		t.Errorf("unlimited swap, precise CPUs: %+v", u)
	}
}

// ---- the form's rules ------------------------------------------------------

func fieldOf(t *testing.T, err error) Field {
	t.Helper()
	var fe *FieldError
	if !errors.As(err, &fe) {
		t.Fatalf("not a field error: %v", err)
	}
	return fe.Field
}

func TestParseUpdateRules(t *testing.T) {
	gb1 := Limits{Memory: 512 * mib, MemorySwap: gib, Restart: RestartSpec{Name: "no"}}
	unlimited := Limits{Restart: RestartSpec{Name: "no"}}
	quota := Limits{CPUQuota: 50000, CPUPeriod: 100000, Restart: RestartSpec{Name: "no"}}
	count := Limits{NanoCPUs: 15e8, Restart: RestartSpec{Name: "no"}}
	edit := func(l Limits, f func(*UpdateInput)) UpdateInput {
		in := Prefill(l)
		f(&in)
		return in
	}
	refused := []struct {
		name  string
		cur   Limits
		in    UpdateInput
		field Field
		msg   string
	}{
		{"memory raised above swap", gb1, edit(gb1, func(in *UpdateInput) { in.Memory = "2g" }), FieldMemory, "swap (memory plus swap, 1 GiB) must be at least memory (2 GiB), or -1 for unlimited"},
		{"swap typed below memory", gb1, edit(gb1, func(in *UpdateInput) { in.Swap = "256m" }), FieldSwap, "must be at least memory"},
		{"memory on an unlimited container alone", unlimited, edit(unlimited, func(in *UpdateInput) { in.Memory = "1g" }), FieldSwap, "swap must be set with memory"},
		{"swap without memory", unlimited, edit(unlimited, func(in *UpdateInput) { in.Swap = "1g" }), FieldSwap, "needs a memory limit"},
		{"reservation above memory", gb1, edit(gb1, func(in *UpdateInput) { in.Reservation = "600m" }), FieldReservation, "must not be above the memory limit"},
		{"memory lowered below the reservation", Limits{Memory: gib, MemorySwap: 2 * gib, MemoryReservation: 600 * mib, Restart: RestartSpec{Name: "no"}},
			UpdateInput{Memory: "512m", Swap: "2g", Reservation: "600m", Restart: "no"}, FieldMemory, "reservation (600 MiB)"},
		{"a CPU count on a quota container", quota, edit(quota, func(in *UpdateInput) { in.CPUs = "2" }), FieldCPUs, "set by its quota"},
		{"a quota on a count container", count, edit(count, func(in *UpdateInput) { in.CPUQuota = "50000" }), FieldCPUQuota, "set by a count"},
		{"a period beside a new count", unlimited, edit(unlimited, func(in *UpdateInput) { in.CPUPeriod, in.CPUs = "100000", "1" }), FieldCPUPeriod, "set by a count"},
		{"more CPUs than the daemon has", count, edit(count, func(in *UpdateInput) { in.CPUs = "8" }), FieldCPUs, "the daemon has 4 CPUs"},
		{"a restart policy on auto-remove", Limits{AutoRemove: true, Restart: RestartSpec{Name: "no"}}, UpdateInput{Restart: "always"}, FieldUpdateRestart,
			"the daemon does not allow a restart policy with auto-remove"},
		{"an unknown restart policy", unlimited, UpdateInput{Restart: "sometimes"}, FieldUpdateRestart, "not a restart policy"},
		{"a bad size", unlimited, UpdateInput{Memory: "lots", Restart: "no"}, FieldMemory, "not a size"},
		{"a bad cpuset", unlimited, UpdateInput{Cpuset: "0;1", Restart: "no"}, FieldCpuset, "not a cpuset"},
		{"a bad process limit", unlimited, UpdateInput{Pids: "-3", Restart: "no"}, FieldPids, "process limit"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseUpdate(tc.cur, tc.in, 4)
			if err == nil {
				t.Fatal("accepted")
			}
			if f := fieldOf(t, err); f != tc.field {
				t.Errorf("placed on field %d, want %d (%v)", f, tc.field, err)
			}
			if !strings.Contains(err.Error(), tc.msg) {
				t.Errorf("%q does not say %q", err, tc.msg)
			}
		})
	}

	t.Run("both raised", func(t *testing.T) {
		u, err := ParseUpdate(gb1, edit(gb1, func(in *UpdateInput) { in.Memory, in.Swap = "2g", "4g" }), 4)
		if err != nil || u.Request != (engine.UpdateSpec{Memory: 2 * gib, MemorySwap: 4 * gib}) {
			t.Fatalf("%+v %v", u.Request, err)
		}
		if len(u.Changes) != 2 || u.Changes[0].Old != "512 MiB" || u.Changes[0].New != "2 GiB" || u.Changes[1].New != "4 GiB" {
			t.Errorf("changes %+v", u.Changes)
		}
	})
	t.Run("unlimited swap", func(t *testing.T) {
		cur := Limits{Memory: gib, MemorySwap: -1, Restart: RestartSpec{Name: "no"}}
		u, err := ParseUpdate(cur, edit(cur, func(in *UpdateInput) { in.Memory = "8g" }), 4)
		if err != nil {
			t.Fatal(err)
		}
		// The daemon compares -1 as a number: swap goes with the memory.
		if u.Request != (engine.UpdateSpec{Memory: 8 * gib, MemorySwap: -1}) || !u.SwapCarried {
			t.Errorf("%+v carried %v", u.Request, u.SwapCarried)
		}
		if len(u.Changes) != 1 || u.Changes[0].Name != "memory" {
			t.Errorf("a carried swap is not a change: %+v", u.Changes)
		}
	})
	t.Run("memory below swap alone", func(t *testing.T) {
		u, err := ParseUpdate(gb1, edit(gb1, func(in *UpdateInput) { in.Memory = "768m" }), 4)
		if err != nil || u.Request != (engine.UpdateSpec{Memory: 768 * mib}) || u.SwapCarried {
			t.Errorf("%+v %v", u.Request, err)
		}
	})
	t.Run("a cleared memory field leaves memory", func(t *testing.T) {
		u, err := ParseUpdate(gb1, edit(gb1, func(in *UpdateInput) { in.Memory, in.Shares = "", "512" }), 4)
		if err != nil || u.Request != (engine.UpdateSpec{CPUShares: 512}) {
			t.Errorf("%+v %v", u.Request, err)
		}
	})
	t.Run("memory, shares and restart policy exactly", func(t *testing.T) {
		u, err := ParseUpdate(gb1, edit(gb1, func(in *UpdateInput) { in.Memory, in.Shares, in.Restart = "768m", "512", "on-failure:3" }), 4)
		want := engine.UpdateSpec{Memory: 768 * mib, CPUShares: 512, Restart: engine.RestartPolicy{Name: "on-failure", MaximumRetryCount: 3}}
		if err != nil || u.Request != want {
			t.Errorf("%+v %v", u.Request, err)
		}
	})
	t.Run("a count container's count", func(t *testing.T) {
		u, err := ParseUpdate(count, edit(count, func(in *UpdateInput) { in.CPUs = "2" }), 4)
		if err != nil || u.Request != (engine.UpdateSpec{NanoCPUs: 2e9}) {
			t.Errorf("only the count: %+v %v", u.Request, err)
		}
	})
	t.Run("a quota container's quota", func(t *testing.T) {
		u, err := ParseUpdate(quota, edit(quota, func(in *UpdateInput) { in.CPUQuota = "25000" }), 4)
		if err != nil || u.Request != (engine.UpdateSpec{CPUQuota: 25000}) {
			t.Errorf("%+v %v", u.Request, err)
		}
	})
	t.Run("removing the process limit", func(t *testing.T) {
		cur := Limits{PidsLimit: 100, Restart: RestartSpec{Name: "no"}}
		for _, typed := range []string{"-1", "0"} {
			u, err := ParseUpdate(cur, edit(cur, func(in *UpdateInput) { in.Pids = typed }), 4)
			if err != nil || u.Request.PidsLimit == nil || *u.Request.PidsLimit != -1 {
				t.Errorf("%s: %+v %v", typed, u.Request, err)
			}
		}
		if _, err := ParseUpdate(unlimited, edit(unlimited, func(in *UpdateInput) { in.Pids = "-1" }), 4); err == nil {
			t.Error("removing a limit that is not there is a change")
		}
	})
	t.Run("no on auto-remove is not a change", func(t *testing.T) {
		cur := Limits{AutoRemove: true, Restart: RestartSpec{Name: "no"}}
		u, err := ParseUpdate(cur, UpdateInput{Restart: "no", Shares: "512"}, 4)
		if err != nil || u.Request.Restart.Name != "" {
			t.Errorf("%+v %v", u.Request, err)
		}
	})
	t.Run("precise CPUs untouched", func(t *testing.T) {
		cur := Limits{NanoCPUs: 1234567890, Restart: RestartSpec{Name: "no"}}
		u, err := ParseUpdate(cur, edit(cur, func(in *UpdateInput) { in.Shares = "100" }), 4)
		if err != nil || u.Request.NanoCPUs != 0 {
			t.Errorf("a value the form cannot type was rewritten: %+v %v", u.Request, err)
		}
	})
}

// ---- 2.2 the plan ----------------------------------------------------------

type updateRig struct {
	*rig
	id string
}

func newUpdateRig(t *testing.T, spec fakeengine.ContainerSpec) *updateRig {
	t.Helper()
	if spec.Name == "" {
		spec.Name = "web"
	}
	if spec.Image == "" {
		spec.Image = "shop/web:1"
	}
	r := newRig(t, func(s *fakeengine.Server) { s.AddContainer(spec) })
	return &updateRig{rig: r, id: r.srv.ContainerID(spec.Name)}
}

func (u *updateRig) limits() Limits {
	u.t.Helper()
	d, err := u.eng.InspectContainer(context.Background(), u.id)
	if err != nil {
		u.t.Fatal(err)
	}
	l, err := ReadLimits(d)
	if err != nil {
		u.t.Fatal(err)
	}
	return l
}

// plan builds the edit exactly as the desk does: the form's values read
// from inspect, the typed text, then a fresh snapshot and inspect.
func (u *updateRig) plan(edit func(*UpdateInput)) (Plan, error) {
	u.t.Helper()
	shown := u.limits()
	in := Prefill(shown)
	edit(&in)
	spec, err := ParseUpdate(shown, in, 4)
	if err != nil {
		u.t.Fatal(err)
	}
	d, err := u.eng.InspectContainer(context.Background(), u.id)
	if err != nil {
		u.t.Fatal(err)
	}
	return UpdateContainer(u.snap(), d, spec)
}

func TestUpdatePlanForEachState(t *testing.T) {
	for _, tc := range []struct {
		state, timing string
	}{
		{"running", "Applied now: the running container gets the new values without a restart, and stays running."},
		{"paused", "Applied now: the paused container gets the new values without a restart, and stays paused."},
		{"exited", "Stored: the container is not running, so the values apply at its next start; it stays exited."},
	} {
		t.Run(tc.state, func(t *testing.T) {
			u := newUpdateRig(t, fakeengine.ContainerSpec{State: tc.state, Resources: container.Resources{Memory: 512 * mib, MemorySwap: 2 * gib}})
			u.srv.ResetRequests()
			p, err := u.plan(func(in *UpdateInput) { in.Memory = "1g" })
			if err != nil {
				t.Fatal(err)
			}
			if !p.Runnable() || p.Tier != TierConfirm || len(p.Steps) != 1 || p.Steps[0].Op != OpUpdateContainer || p.Steps[0].ID != u.id {
				t.Fatalf("plan %+v", p)
			}
			if p.Title != "Edit container limits" || p.Target.Name != "web" || p.Target.ID != engine.ShortID(u.id) {
				t.Errorf("names %q %+v", p.Title, p.Target)
			}
			if !has(p.Effects, "Memory: 512 MiB -> 1 GiB") || !has(p.Effects, tc.timing) {
				t.Errorf("effects %q", p.Effects)
			}
			if len(p.Warnings) != 0 {
				t.Errorf("a raised limit warns: %q", p.Warnings)
			}
			if n := len(u.srv.Mutations()); n != 0 {
				t.Errorf("building the plan sent %d mutating request(s)", n)
			}
		})
	}
}

func TestUpdatePlanWarnings(t *testing.T) {
	u := newUpdateRig(t, fakeengine.ContainerSpec{
		Labels:    map[string]string{engine.LabelComposeProject: "shop"},
		Resources: container.Resources{Memory: gib, MemorySwap: 2 * gib},
	})
	p, err := u.plan(func(in *UpdateInput) { in.Memory = "256m" })
	if err != nil {
		t.Fatal(err)
	}
	if !has(p.Warnings, "Memory is lowered from 1 GiB to 256 MiB: if web uses more than 256 MiB, the kernel may kill it.") {
		t.Errorf("no lowered-memory warning: %q", p.Warnings)
	}
	if !has(p.Warnings, "web belongs to compose project shop: the compose tools may reset these values the next time they re-create the container. The compose file is not read or changed.") {
		t.Errorf("no compose warning: %q", p.Warnings)
	}
}

func TestUpdatePlanHostileNames(t *testing.T) {
	u := newUpdateRig(t, fakeengine.ContainerSpec{Name: "web\x1b[31m", Labels: map[string]string{engine.LabelComposeProject: "p\x1b]0;x\x07"}})
	p, err := u.plan(func(in *UpdateInput) { in.Shares = "512" })
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range append(append(append([]string{p.Target.Name, p.JobTarget, p.SuccessNote, p.Steps[0].Name}, p.Effects...), p.Warnings...), p.Steps[0].FailNote) {
		if strings.ContainsAny(s, "\x1b\x07") {
			t.Errorf("a daemon's control byte reached the plan's text: %q", s)
		}
	}
}

// ---- 2.3 the re-read guard -------------------------------------------------

func TestUpdateRefusedWhenAShownValueChanged(t *testing.T) {
	u := newUpdateRig(t, fakeengine.ContainerSpec{Resources: container.Resources{Memory: 512 * mib, MemorySwap: 2 * gib}})
	shown := u.limits()
	in := Prefill(shown)
	in.Memory = "1g"
	spec, err := ParseUpdate(shown, in, 4)
	if err != nil {
		t.Fatal(err)
	}
	// Another client changes memory after the form was read.
	u.srv.SetResources(u.id, container.Resources{Memory: 768 * mib, MemorySwap: 2 * gib})

	d, _ := u.eng.InspectContainer(context.Background(), u.id)
	p, err := UpdateContainer(u.snap(), d, spec)
	if err != nil {
		t.Fatal(err)
	}
	if p.Runnable() || len(p.Blockers) != 1 || !strings.Contains(p.Blockers[0], "memory was 512 MiB, is now 768 MiB") {
		t.Errorf("the plan does not refuse and name the value: %q", p.Blockers)
	}

	// The same guard at execution: a plan built before the change.
	u.srv.SetResources(u.id, container.Resources{Memory: 512 * mib, MemorySwap: 2 * gib})
	d, _ = u.eng.InspectContainer(context.Background(), u.id)
	p, err = UpdateContainer(u.snap(), d, spec)
	if err != nil || !p.Runnable() {
		t.Fatalf("%v %q", err, p.Blockers)
	}
	u.srv.SetResources(u.id, container.Resources{Memory: 768 * mib, MemorySwap: 2 * gib})
	u.srv.ResetRequests()
	j := u.run(p)
	if j.State != jobs.Failed || !strings.Contains(j.Err, "memory was 512 MiB, is now 768 MiB") || !strings.Contains(j.Err, "nothing was sent") {
		t.Errorf("job %v %q", j.State, j.Err)
	}
	if n := len(u.srv.UpdateRequests()); n != 0 {
		t.Errorf("%d update request(s) sent after a shown value changed", n)
	}
	if r, _, _ := u.srv.ContainerResources(u.id); r.Memory != 768*mib {
		t.Errorf("the other client's value was overwritten: %d", r.Memory)
	}
}

// TestUpdateStaleReservationNamesBytes pins the message for a reservation
// change too small to move its two-decimal display: the guard fires either
// way, and must name exact bytes rather than print the same text twice.
func TestUpdateStaleReservationNamesBytes(t *testing.T) {
	u := newUpdateRig(t, fakeengine.ContainerSpec{Resources: container.Resources{
		Memory: 2 * gib, MemorySwap: 4 * gib, MemoryReservation: 1536 * mib}})
	shown := u.limits()
	in := Prefill(shown)
	in.Shares = "512"
	spec, err := ParseUpdate(shown, in, 4)
	if err != nil {
		t.Fatal(err)
	}
	// Another client raises the reservation by 4 MiB: both texts are 1.5 GiB.
	u.srv.SetResources(u.id, container.Resources{
		Memory: 2 * gib, MemorySwap: 4 * gib, MemoryReservation: 1540 * mib})
	d, _ := u.eng.InspectContainer(context.Background(), u.id)
	p, err := UpdateContainer(u.snap(), d, spec)
	if err != nil {
		t.Fatal(err)
	}
	want := "memory reservation was 1610612736 bytes, is now 1614807040 bytes"
	if p.Runnable() || len(p.Blockers) != 1 || !strings.Contains(p.Blockers[0], want) {
		t.Errorf("the plan does not name the byte counts: %q", p.Blockers)
	}
}

func TestUpdateIgnoresSettingsTheFormDoesNotShow(t *testing.T) {
	u := newUpdateRig(t, fakeengine.ContainerSpec{Resources: container.Resources{Memory: 512 * mib, MemorySwap: 2 * gib}})
	p, err := u.plan(func(in *UpdateInput) { in.Memory = "1g" })
	if err != nil {
		t.Fatal(err)
	}
	// A label (and the image's tag) change under the confirmation.
	u.srv.SetLabel(u.id, "team", "payments")
	j := u.run(p)
	if j.State != jobs.Succeeded {
		t.Fatalf("a label change blocked the edit: %v %q %q", j.State, j.Err, j.Log)
	}
	if r, _, _ := u.srv.ContainerResources(u.id); r.Memory != gib {
		t.Errorf("memory %d", r.Memory)
	}
}

// ---- 2.4 execution ---------------------------------------------------------

func TestUpdateExecutesOneRequest(t *testing.T) {
	u := newUpdateRig(t, fakeengine.ContainerSpec{Resources: container.Resources{Memory: 512 * mib, MemorySwap: 2 * gib}})
	u.srv.WriteLog("web", 1, "before the update")
	p, err := u.plan(func(in *UpdateInput) { in.Memory, in.Shares, in.Restart = "1g", "512", "unless-stopped" })
	if err != nil {
		t.Fatal(err)
	}
	u.srv.ResetRequests()
	j := u.run(p)
	if j.State != jobs.Succeeded {
		t.Fatalf("%v %q %q", j.State, j.Err, j.Log)
	}
	muts := u.srv.Mutations()
	if len(muts) != 1 || !strings.HasSuffix(muts[0].Path, "/containers/"+u.id+"/update") {
		t.Fatalf("want exactly one update request, got %v", muts)
	}
	for _, want := range []string{
		"memory: 512 MiB -> 1 GiB", "CPU shares: default (1024) -> 512", "restart policy: no -> unless-stopped",
		"✓ edit the limits of container web done",
		"web runs with the new values now; its ID, state and logs are unchanged.",
	} {
		if !logHas(j, want) {
			t.Errorf("the job does not say %q: %q", want, j.Log)
		}
	}
	r, pol, _ := u.srv.ContainerResources(u.id)
	if r.Memory != gib || r.MemorySwap != 2*gib || r.CPUShares != 512 || pol.Name != "unless-stopped" {
		t.Errorf("stored %+v %+v", r, pol)
	}
	if st, _ := u.srv.ContainerState("web"); st != "running" || u.srv.ContainerID("web") != u.id {
		t.Errorf("the container changed identity or state: %s %s", st, u.srv.ContainerID("web"))
	}
	assertNoForce(t, u.srv)
}

func TestUpdateOfAStoppedContainerSaysWhenItApplies(t *testing.T) {
	u := newUpdateRig(t, fakeengine.ContainerSpec{State: "exited"})
	p, err := u.plan(func(in *UpdateInput) { in.Pids = "200" })
	if err != nil {
		t.Fatal(err)
	}
	j := u.run(p)
	if j.State != jobs.Succeeded || !logHas(j, "web's new values are stored and apply at its next start; it was not started.") || !logHas(j, "process limit: no limit -> 200") {
		t.Fatalf("%v %q %q", j.State, j.Err, j.Log)
	}
	if st, _ := u.srv.ContainerState("web"); st != "exited" {
		t.Errorf("state %s", st)
	}
}

func TestUpdateTheDaemonRefuses(t *testing.T) {
	u := newUpdateRig(t, fakeengine.ContainerSpec{Resources: container.Resources{Memory: 512 * mib, MemorySwap: 2 * gib}})
	p, err := u.plan(func(in *UpdateInput) { in.Cpuset = "0-63" })
	if err != nil {
		t.Fatal(err)
	}
	j := u.run(p)
	if j.State != jobs.Failed || !strings.Contains(j.Err, "Requested CPUs are not available - requested 0-63, available: 0-3") {
		t.Fatalf("the daemon's message is not the job's: %v %q", j.State, j.Err)
	}
	if !logHas(j, "web's limits are as they were") {
		t.Errorf("no fail note: %q", j.Log)
	}
	if r, _, _ := u.srv.ContainerResources(u.id); r.CpusetCpus != "" || r.Memory != 512*mib {
		t.Errorf("a refused update changed a value: %+v", r)
	}
}

func TestUpdateOfARemovedContainer(t *testing.T) {
	u := newUpdateRig(t, fakeengine.ContainerSpec{State: "exited"})
	p, err := u.plan(func(in *UpdateInput) { in.Shares = "512" })
	if err != nil {
		t.Fatal(err)
	}
	u.srv.RemoveContainer("web")
	u.srv.ResetRequests()
	j := u.run(p)
	if j.State != jobs.Failed || !strings.Contains(j.Err, "the container is gone") || !strings.Contains(j.Err, "nothing was sent") {
		t.Fatalf("%v %q", j.State, j.Err)
	}
	if len(u.srv.Mutations()) != 0 {
		t.Errorf("requests %v", u.srv.Mutations())
	}
	// Gone before the plan: no plan at all.
	d := engine.ContainerDetail{Container: engine.Container{ID: u.id}}
	if _, err := UpdateContainer(u.snap(), d, UpdateSpec{Request: engine.UpdateSpec{CPUShares: 2}}); err == nil {
		t.Error("a plan for a removed container")
	}
}

// unappliedEngine stores less than it is asked, as a daemon on a kernel
// without swap accounting does: the swap is accepted, warned about and
// discarded.
type unappliedEngine struct {
	engine.Engine
	srv *fakeengine.Server
}

func (e unappliedEngine) UpdateContainer(ctx context.Context, id string, u engine.UpdateSpec) ([]string, error) {
	before, _, _ := e.srv.ContainerResources(id)
	if _, err := e.Engine.UpdateContainer(ctx, id, u); err != nil {
		return nil, err
	}
	after, _, _ := e.srv.ContainerResources(id)
	after.MemorySwap = before.MemorySwap
	e.srv.SetResources(id, after)
	return []string{"Your kernel does not support swap limit capabilities\x1b[2J"}, nil
}

func TestUpdateSaysWhatTheDaemonDidNotApply(t *testing.T) {
	u := newUpdateRig(t, fakeengine.ContainerSpec{Resources: container.Resources{Memory: 512 * mib, MemorySwap: gib}})
	p, err := u.plan(func(in *UpdateInput) { in.Swap = "4g" })
	if err != nil {
		t.Fatal(err)
	}
	j := u.runOn(unappliedEngine{u.eng, u.srv}, p)
	if !logHas(j, "⚠ the daemon warns: Your kernel does not support swap limit capabilities") {
		t.Errorf("the daemon's warning is not in the job: %q", j.Log)
	}
	if !logHas(j, "⚠ the daemon reports memory plus swap as 1 GiB, not the 4 GiB asked for") {
		t.Errorf("the job claims more than the daemon did: %q", j.Log)
	}
	for _, l := range j.Log {
		if strings.Contains(l, "\x1b") {
			t.Errorf("a daemon's control byte reached the job: %q", l)
		}
	}
}

func TestReadLimits(t *testing.T) {
	pids := int64(-1)
	u := newUpdateRig(t, fakeengine.ContainerSpec{AutoRemove: true, Resources: container.Resources{
		Memory: 512 * mib, MemoryReservation: 256 * mib, CPUQuota: 50000, CPUPeriod: 100000, CPUShares: 256, CpusetCpus: "0-1", PidsLimit: &pids,
	}})
	l := u.limits()
	want := Limits{Memory: 512 * mib, MemorySwap: gib, MemoryReservation: 256 * mib, CPUQuota: 50000, CPUPeriod: 100000, CPUShares: 256, CpusetCpus: "0-1",
		Restart: RestartSpec{Name: "no"}, AutoRemove: true}
	if l != want {
		t.Errorf("read %+v\nwant %+v", l, want)
	}
	if !l.QuotaMode() {
		t.Error("not in quota mode")
	}
	if _, err := ReadLimits(engine.ContainerDetail{}); err == nil {
		t.Error("an empty document was read")
	}
	if _, err := ReadLimits(engine.ContainerDetail{Raw: []byte(`{"HostConfig":{"Memory":"TOKEN=secret"}}`)}); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("a bad document: %v", err)
	}
}

// TestSwapPrefillForMemoryAlone is task 4.2's answer, verified on Docker
// 29.10 with a scratch container: created with --memory 64m and no swap,
// inspect reports MemorySwap 128 MiB — twice the memory. The form shows
// that value, so raising memory above it asks for swap too.
func TestSwapPrefillForMemoryAlone(t *testing.T) {
	r := newRig(t, func(s *fakeengine.Server) { s.AddImage(7_000_000, 0, "alpine:3.20") })
	id, err := r.eng.CreateContainer(context.Background(), engine.ContainerCreateOptions{Image: "alpine:3.20", Name: "mem-only", Resources: engine.ResourceLimits{Memory: 64 * mib}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.eng.InspectContainer(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	l, err := ReadLimits(d)
	if err != nil {
		t.Fatal(err)
	}
	if in := Prefill(l); in.Memory != "64m" || in.Swap != "128m" {
		t.Fatalf("pre-fill %+v", in)
	}
	in := Prefill(l)
	in.Memory = "256m"
	if _, err := ParseUpdate(l, in, 4); err == nil || !strings.Contains(err.Error(), "swap (memory plus swap, 128 MiB) must be at least memory (256 MiB)") {
		t.Errorf("raising memory past the default swap: %v", err)
	}
}

// A restart policy the form cannot show is left alone, and every daemon
// string the plan draws is escaped.
func TestUpdateKeepsAPolicyTheFormCannotShow(t *testing.T) {
	cur := Limits{Restart: RestartSpec{Name: "weird\x1b[2J"}}
	in := Prefill(cur)
	in.Shares = "512"
	u, err := ParseUpdate(cur, in, 4)
	if err != nil || u.Request != (engine.UpdateSpec{CPUShares: 512}) {
		t.Fatalf("%+v %v", u.Request, err)
	}
	in.Restart = "always"
	u, err = ParseUpdate(cur, in, 4)
	if err != nil || u.Request.Restart.Name != "always" {
		t.Fatalf("%+v %v", u.Request, err)
	}
	for _, ch := range u.Changes {
		if strings.ContainsAny(ch.Old+ch.New, "\x1b") {
			t.Errorf("a daemon's control byte in a change: %+v", ch)
		}
	}
	for _, d := range differences(cur, Limits{Restart: RestartSpec{Name: "no"}, CpusetCpus: "0\x1b]0;x\x07"}) {
		if strings.ContainsAny(d, "\x1b\x07") {
			t.Errorf("a daemon's control byte in a difference: %q", d)
		}
	}
}

func TestUpdateWarnsOnAFirstMemoryLimit(t *testing.T) {
	u := newUpdateRig(t, fakeengine.ContainerSpec{})
	p, err := u.plan(func(in *UpdateInput) { in.Memory, in.Swap = "512m", "-1" })
	if err != nil {
		t.Fatal(err)
	}
	if !has(p.Warnings, "web has no memory limit now: if it uses more than 512 MiB when the limit applies, the kernel may kill it.") {
		t.Errorf("%q", p.Warnings)
	}
}

func TestUpdateOfAPausedContainerKeepsItPaused(t *testing.T) {
	u := newUpdateRig(t, fakeengine.ContainerSpec{State: "paused"})
	p, err := u.plan(func(in *UpdateInput) { in.Shares = "300" })
	if err != nil {
		t.Fatal(err)
	}
	j := u.run(p)
	if j.State != jobs.Succeeded || !logHas(j, "web runs with the new values now") {
		t.Fatalf("%v %q", j.State, j.Log)
	}
	if st, _ := u.srv.ContainerState("web"); st != "paused" {
		t.Errorf("state %s", st)
	}
}

// The job says when the values apply from the state it reads before the
// request, not the state the dialog was built on.
func TestUpdateTimingIsTheJobsOwn(t *testing.T) {
	u := newUpdateRig(t, fakeengine.ContainerSpec{})
	p, err := u.plan(func(in *UpdateInput) { in.Shares = "300" })
	if err != nil {
		t.Fatal(err)
	}
	if err := u.eng.StopContainer(context.Background(), u.id); err != nil {
		t.Fatal(err)
	}
	j := u.run(p)
	if j.State != jobs.Succeeded || !logHas(j, "web's new values are stored and apply at its next start") || logHas(j, "runs with the new values now") {
		t.Fatalf("%v %q", j.State, j.Log)
	}
}

func TestUpdateLeavesPortsAndMountsAlone(t *testing.T) {
	u := newUpdateRig(t, fakeengine.ContainerSpec{Volumes: []string{"data"}, Ports: []fakeengine.PortSpec{{Private: 80, Public: 8080, Proto: "tcp"}}})
	before, err := u.eng.InspectContainer(context.Background(), u.id)
	if err != nil {
		t.Fatal(err)
	}
	p, err := u.plan(func(in *UpdateInput) { in.Shares, in.Restart = "300", "always" })
	if err != nil {
		t.Fatal(err)
	}
	if j := u.run(p); j.State != jobs.Succeeded {
		t.Fatalf("%v %q", j.State, j.Err)
	}
	after, _ := u.eng.InspectContainer(context.Background(), u.id)
	if !reflect.DeepEqual(before.Ports, after.Ports) || !reflect.DeepEqual(before.Mounts, after.Mounts) || before.ID != after.ID || before.Name != after.Name {
		t.Errorf("ports or mounts changed:\n%+v %+v\n%+v %+v", before.Ports, before.Mounts, after.Ports, after.Mounts)
	}
}
