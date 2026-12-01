package plan

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/jobs"
)

// CrossCheckEdit is the form text scripts/cli-crosscheck.sh types into the
// desk's edit form; the script sends the same values with `docker update
// --memory 384m --memory-swap 1g --cpu-shares 512 --cpuset-cpus 0-1
// --pids-limit 200 --restart on-failure:3` and compares the two requests.
var crossCheckEdit = func(in *UpdateInput) {
	in.Memory, in.Swap, in.Shares, in.Cpuset, in.Pids, in.Restart = "384m", "1g", "512", "0-1", "200", "on-failure:3"
}

// TestCrossCheckUpdate is the desk's half of the cross-check's update
// section, and is skipped unless the script runs it: it edits the container
// DOCKER_DESK_CROSSCHECK_CONTAINER on the daemon DOCKER_DESK_CROSSCHECK_HOST
// exactly as the desk does — inspect, the form's pre-fill, the typed text,
// the rules, the plan, the job. The test guard (TestMain) refuses any
// socket outside the temporary directory, and the daemon must identify
// itself as the fake before anything is sent.
func TestCrossCheckUpdate(t *testing.T) {
	host, name := os.Getenv("DOCKER_DESK_CROSSCHECK_HOST"), os.Getenv("DOCKER_DESK_CROSSCHECK_CONTAINER")
	if host == "" || name == "" {
		t.Skip("run by scripts/cli-crosscheck.sh")
	}
	eng, err := engine.New(engine.Options{Host: host})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	ctx := context.Background()
	info, err := eng.Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(info.ServerVersion, "-fake") {
		t.Fatalf("%s answers as %q, not the fake engine: nothing was sent", host, info.ServerVersion)
	}
	snap, err := Take(ctx, eng)
	if err != nil {
		t.Fatal(err)
	}
	id := ""
	for _, c := range snap.Containers {
		if strings.TrimPrefix(c.Name, "/") == name {
			id = c.ID
		}
	}
	if id == "" {
		t.Fatalf("no container %s", name)
	}
	d, err := eng.InspectContainer(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	shown, err := ReadLimits(d)
	if err != nil {
		t.Fatal(err)
	}
	in := Prefill(shown)
	crossCheckEdit(&in)
	spec, err := ParseUpdate(shown, in, info.NCPU)
	if err != nil {
		t.Fatal(err)
	}
	p, err := UpdateContainer(snap, d, spec)
	if err != nil || !p.Runnable() {
		t.Fatalf("%v %q", err, p.Blockers)
	}
	jm := jobs.NewManager()
	defer jm.Close()
	jid := jm.Start(p.JobTitle, p.JobTarget, func(ctx context.Context, run *jobs.Run) error { return Execute(ctx, eng, p, run) })
	jm.Wait()
	if j, _ := jm.Get(jid); j.State != jobs.Succeeded {
		t.Fatalf("%v %q %q", j.State, j.Err, j.Log)
	}
}
