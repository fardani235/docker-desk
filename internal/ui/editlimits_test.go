package ui

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/moby/moby/api/types/container"

	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/fakeengine"
	"github.com/fardani235/docker-desk/internal/jobs"
	"github.com/fardani235/docker-desk/internal/plan"
)

const mb = 1 << 20

func pidsPtr(v int64) *int64 { return &v }

// seedLimits is a daemon with a container of each kind the form treats
// differently.
func seedLimits(s *fakeengine.Server) {
	s.AddContainer(fakeengine.ContainerSpec{Name: "limited", Image: "shop/web:1", RestartPolicy: "on-failure", RestartRetries: 3,
		Resources: container.Resources{Memory: 512 * mb, MemorySwap: 1024 * mb, NanoCPUs: 15e8, CPUShares: 512, CpusetCpus: "0-1", PidsLimit: pidsPtr(100)}})
	s.AddContainer(fakeengine.ContainerSpec{Name: "unlimited", Image: "shop/web:1", Logs: []string{"hello from unlimited"}})
	s.AddContainer(fakeengine.ContainerSpec{Name: "quota", Image: "shop/web:1", Resources: container.Resources{CPUQuota: 50000, CPUPeriod: 100000}})
	s.AddContainer(fakeengine.ContainerSpec{Name: "ephemeral", Image: "shop/web:1", AutoRemove: true})
	s.AddContainer(fakeengine.ContainerSpec{Name: "shop-api-1", Image: "shop/api:1", State: "exited",
		Labels:    map[string]string{engine.LabelComposeProject: "shop", engine.LabelComposeService: "api"},
		Resources: container.Resources{Memory: 1024 * mb, MemorySwap: 2048 * mb}})
	s.AddContainer(fakeengine.ContainerSpec{Name: "frozen", Image: "shop/web:1", State: "paused"})
}

// openEdit brings the desk to the edit form of a container.
func (b *bench) openEdit(name string) *dialog {
	b.t.Helper()
	b.m.focus = PaneList
	b.kind(KindContainers)
	b.selectRow(name)
	b.keys("E")
	b.until("the edit form", func() bool { return b.m.dlg != nil })
	if b.m.dlg.kind != dlgForm || b.m.dlg.form != formEdit {
		b.t.Fatalf("E did not open the edit form:\n%s", b.screen())
	}
	return b.m.dlg
}

// editValue is the text of a form field, or ok false when it is not offered.
func (b *bench) editValue(f plan.Field) (string, bool) {
	d := b.m.dlg
	i, ok := d.ed.idx[f]
	if !ok {
		return "", false
	}
	return d.fields[i].value(), true
}

// setEdit tabs to a field, deletes its text and types s, key by key.
func (b *bench) setEdit(f plan.Field, s string) {
	b.t.Helper()
	d := b.m.dlg
	i, ok := d.ed.idx[f]
	if !ok {
		b.t.Fatalf("field %d is not offered", f)
	}
	b.toField(i)
	for range d.fields[i].value() {
		b.keys("backspace")
	}
	b.typeText(s)
}

func TestEditFormIsPrefilledWithTheDaemonsValues(t *testing.T) {
	b := newBench(t, benchOpts{seed: seedLimits})
	b.srv.ResetRequests()

	b.openEdit("limited")
	b.noMutations("opening the edit form")
	for f, want := range map[plan.Field]string{
		plan.FieldMemory: "512m", plan.FieldSwap: "1g", plan.FieldReservation: "", plan.FieldCPUs: "1.5",
		plan.FieldShares: "512", plan.FieldCpuset: "0-1", plan.FieldPids: "100",
	} {
		if got, ok := b.editValue(f); !ok || got != want {
			t.Errorf("field %d = %q (offered %v), want %q", f, got, ok, want)
		}
	}
	r := b.m.dlg.fields[b.m.dlg.ed.idx[plan.FieldUpdateRestart]]
	if r.choices[r.choice] != "on-failure" || r.rows[0].Value() != "3" {
		t.Errorf("restart %s:%s", r.choices[r.choice], r.rows[0].Value())
	}
	b.see("Edit container limits", "limited", "Memory", "512m", "An empty field leaves its value as it is")
	b.keys("esc")
	if b.m.dlg != nil || len(b.m.jobs.List()) != 0 {
		t.Fatal("Esc must close the form and record nothing")
	}

	b.openEdit("unlimited")
	for _, f := range []plan.Field{plan.FieldMemory, plan.FieldSwap, plan.FieldReservation, plan.FieldCPUs, plan.FieldShares, plan.FieldCpuset, plan.FieldPids} {
		if got, ok := b.editValue(f); !ok || got != "" {
			t.Errorf("an unset value is shown as %q (offered %v), not as an empty field", got, ok)
		}
	}
	scr := b.screen()
	if strings.Contains(scr, "0 B") || strings.Contains(scr, "> 0") {
		t.Errorf("the form says a limit is zero:\n%s", scr)
	}
	b.see("no limit")
	b.keys("esc")

	b.openEdit("quota")
	if _, ok := b.editValue(plan.FieldCPUs); ok {
		t.Error("a quota container's form offers a CPU count")
	}
	b.see("set by its quota (50000 µs every 100000 µs): not editable here")
	b.keys("esc")
	b.noMutations("three forms opened and cancelled")
}

func TestEditFormChecksThePairRules(t *testing.T) {
	b := newBench(t, benchOpts{seed: seedLimits})

	cases := []struct {
		name  string
		row   string
		set   map[plan.Field]string
		field plan.Field
		msg   string
	}{
		{"memory raised above swap", "limited", map[plan.Field]string{plan.FieldMemory: "2g"}, plan.FieldMemory, "swap (memory plus swap, 1 GiB) must be at least memory (2 GiB), or -1 for unlimited"},
		{"swap below memory", "limited", map[plan.Field]string{plan.FieldSwap: "256m"}, plan.FieldSwap, "must be at least memory"},
		{"memory without swap", "unlimited", map[plan.Field]string{plan.FieldMemory: "1g"}, plan.FieldSwap, "Swap must be set with memory"},
		{"more CPUs than the daemon has", "limited", map[plan.Field]string{plan.FieldCPUs: "64"}, plan.FieldCPUs, "the daemon has 8 CPUs"},
		{"a bad size", "limited", map[plan.Field]string{plan.FieldReservation: "lots"}, plan.FieldReservation, "not a size"},
	}
	b.m.info.NCPU = 8
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b.openEdit(tc.row)
			for f, v := range tc.set {
				b.setEdit(f, v)
			}
			b.toField(0) // the error must move the focus
			b.srv.ResetRequests()
			b.keys("enter")
			b.settle()
			d := b.m.dlg
			if d == nil || d.form != formEdit {
				t.Fatalf("the form closed:\n%s", b.screen())
			}
			if !strings.Contains(strings.ToLower(d.formErr), strings.ToLower(tc.msg)) || !strings.HasSuffix(d.formErr, "Nothing was sent.") {
				t.Errorf("error %q, want %q", d.formErr, tc.msg)
			}
			if d.focus != d.ed.idx[tc.field] {
				t.Errorf("focus on field %d, want %d", d.focus, d.ed.idx[tc.field])
			}
			if n := len(b.srv.Requests()); n != 0 {
				t.Errorf("a refused form sent %d request(s): %v", n, b.srv.Requests())
			}
			b.keys("esc")
		})
	}

	t.Run("a restart policy on auto-remove", func(t *testing.T) {
		d := b.openEdit("ephemeral")
		b.see("it is removed when it exits (--rm)")
		b.toField(d.ed.idx[plan.FieldUpdateRestart])
		b.keys("right") // always
		b.toField(0)
		b.srv.ResetRequests()
		b.keys("enter")
		b.settle()
		if !strings.Contains(d.formErr, "the daemon does not allow a restart policy with auto-remove") || d.focus != d.ed.idx[plan.FieldUpdateRestart] {
			t.Errorf("%q focus %d", d.formErr, d.focus)
		}
		if n := len(b.srv.Requests()); n != 0 {
			t.Errorf("%d request(s)", n)
		}
		b.keys("esc")
	})
	t.Run("nothing changed", func(t *testing.T) {
		d := b.openEdit("limited")
		b.keys("enter")
		b.settle()
		if !strings.Contains(d.formErr, "Nothing to change") {
			t.Errorf("%q", d.formErr)
		}
		b.keys("esc")
	})
}

func TestEditKeyRefusals(t *testing.T) {
	t.Run("read-only", func(t *testing.T) {
		b := newBench(t, benchOpts{seed: seedLimits, readOnly: true})
		b.m.focus = PaneList
		b.kind(KindContainers)
		b.selectRow("limited")
		b.srv.ResetRequests()
		b.keys("E")
		b.settle()
		if b.m.dlg != nil {
			t.Fatal("a form opened in read-only mode")
		}
		b.see(`Read-only mode: "edit limits…" is disabled. Nothing was sent to the daemon.`)
		if n := len(b.srv.Requests()); n != 0 {
			t.Errorf("read-only E sent %d request(s): %v", n, b.srv.Requests())
		}
	})
	t.Run("a selection", func(t *testing.T) {
		b := newBench(t, benchOpts{seed: seedLimits})
		b.kind(KindContainers)
		b.mark("limited", "unlimited")
		b.srv.ResetRequests()
		b.keys("E")
		b.settle()
		if b.m.dlg != nil {
			t.Fatal("a form opened for a selection")
		}
		b.see("An edit acts on one container, and 2 are selected")
		if n := len(b.srv.Requests()); n != 0 {
			t.Errorf("E with a selection sent %d request(s)", n)
		}
	})
	t.Run("the highlighted container, from either pane", func(t *testing.T) {
		b := newBench(t, benchOpts{seed: seedLimits})
		b.m.focus = PaneList
		b.kind(KindContainers)
		b.selectRow("quota")
		b.m.focus = PaneDetails
		b.step(keyMsg("E"))
		// The highlight moves before the answer arrives: the form is the
		// container the key was pressed on.
		b.m.ensureRows(KindContainers)
		for i, r := range b.m.rows[KindContainers] {
			if r.name == "limited" {
				b.m.selectIndex(i)
			}
		}
		b.until("the form", func() bool { return b.m.dlg != nil })
		if b.m.dlg.ed.id != b.srv.ContainerID("quota") {
			t.Fatalf("the form is for %s", b.m.dlg.ed.name)
		}
		b.keys("esc")
	})
	t.Run("a key dropped while it is read", func(t *testing.T) {
		b := newBench(t, benchOpts{seed: seedLimits})
		b.m.focus = PaneList
		b.kind(KindContainers)
		b.selectRow("limited")
		b.srv.Stall("GET", "/containers/"+b.srv.ContainerID("limited")+"/json$", 150*time.Millisecond)
		b.step(keyMsg("E"))
		b.step(keyMsg("j"))
		b.run(300 * time.Millisecond)
		if b.m.dlg != nil {
			t.Fatal("the form appeared after a key was pressed for something else")
		}
	})
	t.Run("not in the action menu, in the footer", func(t *testing.T) {
		// The footer is cut from its newest hint on a short line, as it
		// is for e; a wide terminal shows E.
		b := newBench(t, benchOpts{seed: seedLimits, width: 220, height: 40})
		b.m.focus = PaneList
		b.kind(KindContainers)
		b.selectRow("limited")
		b.keys("enter")
		if b.m.dlg == nil || b.m.dlg.kind != dlgMenu {
			t.Fatal("no menu")
		}
		for _, a := range b.m.dlg.menu {
			if a.key == "E" {
				t.Error("E is in the action menu")
			}
		}
		b.keys("esc")
		b.see("E edit limits")
	})
}

// confirmEdit opens the form, changes memory and opens the confirmation.
func (b *bench) confirmEdit(name string, set map[plan.Field]string) *dialog {
	b.t.Helper()
	b.openEdit(name)
	for f, v := range set {
		b.setEdit(f, v)
	}
	b.keys("enter")
	return b.planDialog("the edit's confirmation")
}

func TestEditConfirmation(t *testing.T) {
	for _, size := range []struct{ w, h int }{{100, 40}, {80, 24}} {
		b := newBench(t, benchOpts{seed: seedLimits, width: size.w, height: size.h})
		b.srv.ResetRequests()
		d := b.confirmEdit("limited", map[plan.Field]string{plan.FieldMemory: "256m"})
		b.noMutations("the confirmation opened")
		p := d.plan
		if p.Tier != plan.TierConfirm || len(p.Steps) != 1 || p.Steps[0].Op != plan.OpUpdateContainer {
			t.Fatalf("plan %+v", p)
		}
		b.assertFrameGeometry()
		b.see("Edit container limits", "limited", engine.ShortID(b.srv.ContainerID("limited")), "y proceed")
		scr := b.screen()
		for _, want := range []string{"Memory: 512 MiB -> 256 MiB", "Applied now", "may kill it"} {
			if !strings.Contains(strings.Join(strings.Fields(scr), " "), want) {
				t.Errorf("%dx%d: the confirmation does not say %q:\n%s", size.w, size.h, want, scr)
			}
		}
		// Enter is not consent; neither is any other key.
		for _, k := range []string{"enter", "Y", " ", "tab", "x"} {
			b.keys(k)
		}
		b.settle()
		b.noMutations("keys other than y")
		if b.m.dlg == nil || b.m.dlg.kind != dlgPlan {
			t.Fatal("the confirmation closed on a key that is not y")
		}
		b.keys("y")
		b.finishJobs()
		ups := b.srv.UpdateRequests()
		if len(ups) != 1 || ups[0].Body.Memory != 256*mb || ups[0].Body.MemorySwap != 0 || ups[0].Body.CPUShares != 0 {
			t.Fatalf("want one update of memory only: %+v", ups)
		}
		j := b.m.jobs.List()[0]
		if j.State != jobs.Succeeded || j.Title != "edit limits" {
			t.Errorf("job %+v", j)
		}
	}
}

func TestEditConfirmationStoppedAndCompose(t *testing.T) {
	b := newBench(t, benchOpts{seed: seedLimits})
	d := b.confirmEdit("shop-api-1", map[plan.Field]string{plan.FieldPids: "-1", plan.FieldShares: "256"})
	_ = d
	b.see("Stored: the container is not running", "compose project shop")
	b.keys("esc")
	b.noMutations("Esc on the confirmation")
}

func TestEditConfirmationIsArmed(t *testing.T) {
	const arm = 150 * time.Millisecond
	b := newBench(t, benchOpts{seed: seedLimits, arm: arm})
	b.openEdit("unlimited")
	b.run(arm)
	b.setEdit(plan.FieldShares, "256")
	b.keys("enter")
	b.planDialog("confirmation")
	b.srv.ResetRequests()
	b.keys("y")
	b.settle()
	b.noMutations("y before the confirmation could have been read")
	b.run(arm)
	b.keys("y")
	b.finishJobs()
	if n := len(b.srv.UpdateRequests()); n != 1 {
		t.Fatalf("%d update requests", n)
	}
}

// TestEditFormContainerGone: removed while the form was open, the form is
// not submitted and nothing is sent.
func TestEditFormContainerGone(t *testing.T) {
	b := newBench(t, benchOpts{seed: seedLimits})
	b.openEdit("unlimited")
	b.setEdit(plan.FieldShares, "256")
	b.srv.RemoveContainer("unlimited")
	b.srv.ResetRequests()
	b.keys("enter")
	b.settle()
	d := b.m.dlg
	if d == nil || d.kind != dlgForm || !strings.Contains(d.formErr, "no longer exists") {
		t.Fatalf("%v\n%s", d, b.screen())
	}
	b.noMutations("an edit of a removed container")
}

// 3.5: the help and the README name E, the README's key table lists it,
// every limitation is named, and the README no longer says the desk never
// edits a container's configuration.
func TestEditLimitsIsDocumented(t *testing.T) {
	data, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	raw := string(data)
	readme := strings.Join(strings.Fields(raw), " ")
	b := newBench(t, benchOpts{})
	help := strings.Join(strings.Fields(ansi.Strip(strings.Join(b.m.helpLines(200), "\n"))), " ")
	for _, want := range []string{
		editAction.desc,
		"no limit can be removed except the process limit (0 or -1)",
		"A container whose CPU is set by a quota has no CPU field",
		"Environment, ports and mounts need a re-create; compose may reset the values",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("the help does not say %q", want)
		}
	}
	// The key table's Containers row.
	keyRow := ""
	for _, l := range strings.Split(raw, "\n") {
		if strings.HasPrefix(l, "| Containers | `n` new") {
			keyRow = l
		}
	}
	if !strings.Contains(keyRow, "`E` edit limits") {
		t.Errorf("the key table does not list E: %q", keyRow)
	}
	for _, want := range []string{
		"### Edit limits — memory, CPU and restart policy, in place",
		"**No limit can be removed, except the process limit.**",
		"**A container whose CPU is set by a quota and period has no CPU field.**",
		"**Environment, command, ports, mounts and networks need a re-create.**",
		"**Compose may reset the values.**",
		"An empty field leaves its value.",
		"docs/screens/108-edit-limits-form.txt", "docs/screens/109-edit-limits-confirm.txt",
		"docs/screens/110-edit-limits-confirm-80x24.txt",
		"edit limits (`E` on Containers) → the form shows the daemon's values",
	} {
		if !strings.Contains(readme, want) {
			t.Errorf("README.md does not say %q", want)
		}
	}
	if strings.Contains(readme, "It never edits a container's configuration") {
		t.Error("README.md still says the desk never edits a container's configuration")
	}
	for _, shot := range []string{"108-edit-limits-form", "109-edit-limits-confirm", "110-edit-limits-confirm-80x24"} {
		if _, err := os.Stat("../../docs/screens/" + shot + ".txt"); err != nil {
			t.Errorf("capture %s: %v", shot, err)
		}
	}
}

// A policy outside the four choices is said, and left alone.
func TestEditFormKeepsAnUnknownPolicy(t *testing.T) {
	b := newBench(t, benchOpts{seed: func(s *fakeengine.Server) {
		s.AddContainer(fakeengine.ContainerSpec{Name: "odd", Image: "shop/web:1", RestartPolicy: "sometimes\x1b[31m"})
	}})
	b.openEdit("odd")
	b.see("which is none of these", "left as it is unless a policy")
	if strings.Contains(b.m.View(), "\x1b[31m") {
		t.Error("the daemon's escape sequence reached the screen")
	}
	b.setEdit(plan.FieldShares, "300")
	b.keys("enter")
	b.planDialog("confirmation")
	b.keys("y")
	b.finishJobs()
	ups := b.srv.UpdateRequests()
	if len(ups) != 1 || ups[0].Body.RestartPolicy.Name != "" || ups[0].Body.CPUShares != 300 {
		t.Fatalf("%+v", ups)
	}
}
