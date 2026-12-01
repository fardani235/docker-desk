package plan

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/escape"
	"github.com/fardani235/docker-desk/internal/jobs"
)

// UpdateStep is an OpUpdateContainer step's payload: what the form showed,
// re-checked against the daemon just before the request, and the request.
type UpdateStep struct {
	Spec UpdateSpec
	// Applies is when the daemon applies the values, as a sentence.
	Applies string
}

// updateTiming is when a container in state gets the new values. The
// daemon applies resources to a running or paused task at once and stores
// them for every other state (moby: daemon/update.go).
func updateTiming(state string) (now bool, sentence string) {
	switch state {
	case engine.StateRunning, engine.StatePaused:
		return true, "Applied now: the " + state + " container gets the new values without a restart, and stays " + state + "."
	case engine.StateRestarting:
		return false, "Stored: the container is restarting, so the values apply when it next starts."
	}
	return false, "Stored: the container is not running, so the values apply at its next start; it stays " + text(state) + "."
}

// UpdateContainer plans one in-place update of detail's container: exactly
// one OpUpdateContainer step carrying spec.Request, TierConfirm. Nothing is
// sent here. detail is the container read again for this plan; when a
// value the form showed differs from it now, the plan is blocked and names
// the value — the operator reopens the form and sees the new one.
func UpdateContainer(snap Snapshot, detail engine.ContainerDetail, spec UpdateSpec) (Plan, error) {
	c, ok := snap.container(detail.ID)
	if !ok {
		return Plan{}, na("that container no longer exists")
	}
	if spec.Request.IsEmpty() {
		return Plan{}, na("the edit changes nothing")
	}
	now, err := ReadLimits(detail)
	if err != nil {
		return Plan{}, na("%s", err.Error())
	}
	name := strings.TrimPrefix(c.Name, "/")
	shownName := text(name)
	p := Plan{
		Title:     "Edit container limits",
		JobTitle:  "edit limits",
		JobTarget: shownName,
		Target:    Target{Kind: "container", Name: shownName, ID: shortID(c.ID)},
		Tier:      TierConfirm,
	}
	if diff := differences(spec.Shown, now); len(diff) > 0 {
		p.Blockers = append(p.Blockers, "Changed since the form was read: "+strings.Join(diff, "; ")+". Nothing was sent: open the form again to see the daemon's values.")
	}
	// The state from the inspect this plan was built on (detail), not the
	// snapshot's older list read: it decides "applied now".
	applied, timing := updateTiming(detail.State)
	st := UpdateStep{Spec: spec, Applies: timing}
	p.Steps = []Step{{Op: OpUpdateContainer, Kind: "container", ID: c.ID, Name: shownName, Detail: text(detail.State), IDFrom: -1, Update: &st,
		FailNote: shownName + "'s limits are as they were: the daemon applies an update whole or not at all."}}

	for _, ch := range spec.Changes {
		p.Effects = append(p.Effects, fmt.Sprintf("%s: %s -> %s", upperFirst(ch.Name), ch.Old, ch.New))
	}
	if spec.SwapCarried {
		p.Effects = append(p.Effects, fmt.Sprintf("Memory plus swap is sent again at %s: the daemon refuses a memory value above the stored swap unless swap is in the same request.", SwapText(spec.Request.MemorySwap)))
	}
	p.Effects = append(p.Effects, timing,
		shownName+" keeps its ID, its name, its state and its logs; nothing else about it changes.")

	if spec.Request.Memory != 0 && spec.Shown.Memory == 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("%s has no memory limit now: if it uses more than %s when the limit applies, the kernel may kill it.", shownName, MemoryText(spec.Request.Memory)))
	}
	if spec.Request.Memory != 0 && spec.Shown.Memory > 0 && spec.Request.Memory < spec.Shown.Memory {
		warn := fmt.Sprintf("Memory is lowered from %s to %s: if %s uses more than %s, the kernel may kill it.", MemoryText(spec.Shown.Memory), MemoryText(spec.Request.Memory), shownName, MemoryText(spec.Request.Memory))
		if !applied {
			warn = fmt.Sprintf("Memory is lowered from %s to %s: if %s uses more than %s once it runs, the kernel may kill it.", MemoryText(spec.Shown.Memory), MemoryText(spec.Request.Memory), shownName, MemoryText(spec.Request.Memory))
		}
		p.Warnings = append(p.Warnings, warn)
	}
	if proj := c.Labels[engine.LabelComposeProject]; proj != "" {
		p.Warnings = append(p.Warnings, fmt.Sprintf("%s belongs to compose project %s: the compose tools may reset these values the next time they re-create the container. The compose file is not read or changed.", shownName, text(proj)))
	}
	// No SuccessNote: the job says when the values apply from the state it
	// reads just before the request (executeUpdate), which may no longer be
	// the state the dialog was built on.
	return p, nil
}

// executeUpdate sends an update step once the container has been read
// again and every value the form showed is still the daemon's: values are
// absolute, so an edit built on stale values would overwrite another
// client's change. A container that is gone, or a value that moved, sends
// nothing. After the request the container is read once more, and any
// value the daemon stored otherwise than asked is said: the job claims no
// more than the daemon did.
func executeUpdate(ctx context.Context, eng engine.Engine, st Step, run *jobs.Run) error {
	if st.Update == nil || st.ID == "" {
		return errors.New("internal error: an update step without its values")
	}
	u := st.Update.Spec
	if u.Request.IsEmpty() {
		return errors.New("internal error: an update step that changes nothing")
	}
	d, err := eng.InspectContainer(ctx, st.ID)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return err
		}
		if engine.IsNotFound(err) {
			return &engine.Error{Kind: engine.KindNotFound, Op: "update container", Msg: "the container is gone: it was removed after the form was read; nothing was sent"}
		}
		return fmt.Errorf("the container could not be read again before the update: %s; nothing was sent", shownMessage(err))
	}
	now, err := ReadLimits(d)
	if err != nil {
		return fmt.Errorf("%s; nothing was sent", err.Error())
	}
	if diff := differences(u.Shown, now); len(diff) > 0 {
		return fmt.Errorf("changed since the form was read: %s; nothing was sent", strings.Join(diff, "; "))
	}
	applied, _ := updateTiming(d.State)
	warnings, err := eng.UpdateContainer(ctx, st.ID, u.Request)
	if err != nil {
		return sentErr(err)
	}
	for _, ch := range u.Changes {
		run.Logf("  %s: %s -> %s", ch.Name, ch.Old, ch.New)
	}
	for _, w := range warnings {
		run.Logf("  ⚠ the daemon warns: %s", escape.Name(w))
	}
	checked := false
	if d, err := eng.InspectContainer(ctx, st.ID); err == nil {
		if after, err := ReadLimits(d); err == nil {
			checked = true
			for _, miss := range unapplied(u.Request, after) {
				run.Logf("  ⚠ %s", miss)
			}
		}
	}
	if !checked {
		run.Logf("  ⚠ the container could not be read back: the stored values were not checked")
	}
	// When they apply, from the state read just before the request.
	if applied {
		run.Logf("%s runs with the new values now; its ID, state and logs are unchanged.", st.Name)
	} else {
		run.Logf("%s's new values are stored and apply at its next start; it was not started.", st.Name)
	}
	return nil
}

// unapplied names every requested value the daemon reports otherwise
// after the update.
func unapplied(req engine.UpdateSpec, after Limits) []string {
	var out []string
	say := func(name, asked, has string) {
		if asked != has {
			out = append(out, fmt.Sprintf("the daemon reports %s as %s, not the %s asked for", name, has, asked))
		}
	}
	if req.Memory != 0 {
		say("memory", MemoryText(req.Memory), MemoryText(after.Memory))
	}
	if req.MemorySwap != 0 {
		say("memory plus swap", SwapText(req.MemorySwap), SwapText(after.MemorySwap))
	}
	if req.MemoryReservation != 0 {
		say("the memory reservation", ReservationText(req.MemoryReservation), ReservationText(after.MemoryReservation))
	}
	if req.NanoCPUs != 0 {
		say("CPUs", CPUsText(req.NanoCPUs), CPUsText(after.NanoCPUs))
	}
	if req.CPUQuota != 0 {
		say("the CPU quota", MicrosText(req.CPUQuota), MicrosText(after.CPUQuota))
	}
	if req.CPUPeriod != 0 {
		say("the CPU period", MicrosText(req.CPUPeriod), MicrosText(after.CPUPeriod))
	}
	if req.CPUShares != 0 {
		say("CPU shares", SharesText(req.CPUShares), SharesText(after.CPUShares))
	}
	if req.CpusetCpus != "" {
		say("the cpuset", CpusetText(req.CpusetCpus), CpusetText(after.CpusetCpus))
	}
	if req.PidsLimit != nil {
		say("the process limit", PidsText(*req.PidsLimit), PidsText(after.PidsLimit))
	}
	if req.Restart.Name != "" {
		say("the restart policy", RestartText(RestartSpec{Name: req.Restart.Name, MaximumRetryCount: req.Restart.MaximumRetryCount}), RestartText(after.Restart))
	}
	return out
}
