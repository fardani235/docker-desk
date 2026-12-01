package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"

	"github.com/fardani235/docker-desk/internal/fakeengine"
	"github.com/fardani235/docker-desk/internal/ptyscreen"
)

// limitsSeed is the demo and one container with a memory limit, its swap
// and a log of its own.
func limitsSeed(s *fakeengine.Server) {
	s.SeedDemo()
	s.AddContainer(fakeengine.ContainerSpec{Name: "meter", Image: "acme/meter:2", Cmd: []string{"meter", "--serve"},
		Logs:      []string{"meter: listening on :9100", "meter: first scrape ok"},
		Resources: container.Resources{Memory: 256 << 20, MemorySwap: 512 << 20, CPUShares: 512}})
}

// TestEditContainerLimits walks the whole path on the real binary: E opens
// the form with the daemon's values, memory is raised, the confirmation is
// read and accepted with y, and the same container — same ID, still
// running, its log intact — has the new value. Exactly one request changes
// anything. The form and the confirmation are captured at 100 columns, the
// confirmation again at 80×24.
func TestEditContainerLimits(t *testing.T) {
	for _, tc := range []struct {
		form, confirm string
		rows, cols    int
	}{
		{"108-edit-limits-form", "109-edit-limits-confirm", 40, 100},
		{"", "110-edit-limits-confirm-80x24", 24, 80},
	} {
		t.Run(tc.confirm, func(t *testing.T) {
			srv := startFake(t, limitsSeed)
			id := srv.ContainerID("meter")
			d := launch(t, srv, tc.rows, tc.cols)
			d.see("2 Containers (14)")
			d.keys("2", "/")
			d.keys("meter", ptyscreen.Enter)
			d.see("3 Details: meter")

			d.keys("E")
			d.see("Edit container limits", "256m", "512m", "An empty field leaves its value")
			if tc.form != "" {
				fits(t, d.shot(tc.form), tc.cols)
			}
			if n := len(srv.Mutations()); n != 0 {
				t.Fatalf("opening the form sent %v", srv.Mutations())
			}
			d.keys(ctrlU, "384m")
			d.consent(ptyscreen.Enter)
			d.see("Memory: 256 MiB -> 384 MiB", "y proceed")
			fits(t, d.shot(tc.confirm), tc.cols)
			if n := len(srv.Mutations()); n != 0 {
				t.Fatalf("the confirmation sent %v", srv.Mutations())
			}
			d.consent("y")
			d.see("edit limits")
			waitFor(t, "the new limit", func() bool {
				r, _, _ := srv.ContainerResources(id)
				return r.Memory == 384<<20
			})
			if log := mutationPaths(srv); !matchInOrder(log, `^POST /containers/[0-9a-f]{64}/update$`) || len(log) != 1 {
				t.Fatalf("requests: %v", log)
			}
			if r, _, _ := srv.ContainerResources(id); r.MemorySwap != 512<<20 || r.CPUShares != 512 {
				t.Fatalf("a value the edit did not name changed: %+v", r)
			}
			if st, _ := srv.ContainerState("meter"); st != "running" || srv.ContainerID("meter") != id {
				t.Fatalf("the container changed: %s %s", st, srv.ContainerID("meter"))
			}
			// The same container, its log intact.
			d.keys(ptyscreen.Esc, "3", "]", "]")
			d.see("[Logs]", "meter: listening on :9100", "meter: first scrape ok")
			time.Sleep(100 * time.Millisecond)
			if !strings.Contains(d.term.Screen(), "meter") {
				t.Fatal("the desk lost the container")
			}
			d.keys("q")
			d.quit()
		})
	}
}
