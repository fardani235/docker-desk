package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/fardani235/docker-desk/internal/fakeengine"
	"github.com/fardani235/docker-desk/internal/fakeregistry"
	"github.com/fardani235/docker-desk/internal/ptyscreen"
)

// offline keeps the real binary — which runs without the test guard — off
// the network: every HTTPS request it would make (the demo images' Docker
// Hub repositories, the ghcr.io one) is sent to a proxy on a closed
// loopback port and fails at once. The fake registry is plain HTTP on
// loopback and is reached directly.
var offline = []string{"HTTPS_PROXY=http://127.0.0.1:1", "https_proxy=http://127.0.0.1:1", "NO_PROXY=", "no_proxy="}

func deletes(reg *fakeregistry.Registry) []string {
	var out []string
	for _, r := range reg.Requests() {
		if r.Method == "DELETE" {
			out = append(out, r.Path)
		}
	}
	return out
}

// TestTagSearchAndDelete drives the real binary through the tag search and
// the one registry mutation the desk has: latest is found in three
// repositories, as three rows; deleting acme/web:latest names its sibling
// stable and removes that repository's digest only — acme/base holds the
// very same digest and keeps it; and a ghcr.io row is refused with the
// vendor's sentence, nothing sent.
func TestTagSearchAndDelete(t *testing.T) {
	reg := fakeregistry.New()
	defer reg.Close()
	reg.SetDeleteAllowed(true)
	var web, base string
	srv := startFake(t, func(s *fakeengine.Server) {
		_, web, base = s.SeedSearch(reg)
		s.AddImage(12_000_000, 9*24*time.Hour, "ghcr.io/acme/tool:latest")
	})
	webDigest, _ := reg.TagDigest("acme/web", "latest")
	d := launchEnv(t, srv, 46, 160, append([]string{"DOCKER_HOST=" + srv.Host()}, offline...))
	d.see("2 Containers")

	d.keys("L")
	d.see("Tag search", "Type a tag and press Enter")
	if n := reg.Count(); n != 0 {
		t.Fatalf("opening the search sent %d registry requests", n)
	}
	d.keys(ptyscreen.Esc)
	time.Sleep(60 * time.Millisecond) // Esc, then a key, is not Alt+key
	d.keys("a")
	d.typeText(base)
	d.keys(ptyscreen.Enter)
	d.see("1 added")
	d.keys("e")
	d.typeText("latest")
	d.keys(ptyscreen.Enter)
	d.see("latest: 3 found", "acme/api:latest", "acme/web:latest", "acme/base:latest", "ghcr.io/acme/tool")
	for _, path := range []string{"acme/api", "acme/web", "acme/base"} {
		if n := countPath(reg, "/v2/"+path+"/tags/list"); n != 1 {
			t.Fatalf("%s: %d tag list requests", path, n)
		}
	}
	if n := countPath(reg, "/manifests/latest"); n != 0 {
		t.Fatalf("the search read %d manifests", n)
	}

	// A key rests the highlight on acme/web:latest: described, and here.
	d.keys("j")
	d.see("acme/web:latest  · described", "here — local image")
	d.shot("102-tag-search")

	d.keys("d")
	d.see("Delete remote tag", "Deleting latest also removes stable from the registry",
		"the registry collects garbage", "cannot be undone from this desk", "Type "+web+":latest and press Enter")
	if got := deletes(reg); len(got) != 0 {
		t.Fatalf("the confirmation sent %v", got)
	}
	d.shot("103-tag-delete-confirm")

	// The tag alone is not the word.
	d.consent("l", "a", "t", "e", "s", "t", ptyscreen.Enter)
	d.see("does not match the full reference")
	if got := deletes(reg); len(got) != 0 {
		t.Fatalf("the tag alone sent %v", got)
	}
	for i := 0; i < len("latest"); i++ {
		d.keys("\x7f") // backspace
	}
	d.typeText(web + ":latest")
	d.keys(ptyscreen.Enter)
	d.gone("Type " + web + ":latest and press Enter")
	deadline := time.Now().Add(wait)
	for len(deletes(reg)) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := deletes(reg); len(got) != 1 || got[0] != "/v2/acme/web/manifests/"+webDigest {
		t.Fatalf("deletes %v, want one of %s in acme/web", got, webDigest)
	}
	// Only that repository's digest went: its sibling with it, 1.9.0 not;
	// acme/base holds the same digest, and acme/api its own.
	if tags := reg.Tags("acme/web"); len(tags) != 1 || tags[0] != "1.9.0" {
		t.Fatalf("acme/web: %v", tags)
	}
	if dg, ok := reg.TagDigest("acme/base", "latest"); !ok || dg != webDigest {
		t.Fatalf("acme/base:latest: %q %v", dg, ok)
	}
	if _, ok := reg.TagDigest("acme/api", "latest"); !ok {
		t.Fatal("acme/api:latest is gone")
	}
	// The job says acceptance, and the sibling; the row is gone.
	d.see("1 deleted from here since") // the row left the results
	d.shot("104-tag-search-after-delete")
	d.keys(ptyscreen.Esc)
	d.gone("Tag search —")
	d.keys("5")
	d.see("✓ delete remote tag")
	d.keys(ptyscreen.Enter)
	d.see("202 Accepted", "latest, stable", "layers remain in the registry until it collects garbage")
	d.shot("105-tag-delete-accepted")
	screen := d.term.Screen()
	for _, never := range []string{"freed", "reclaimed"} {
		if strings.Contains(screen, never) {
			t.Fatalf("the report claims space (%q):\n%s", never, screen)
		}
	}
	d.keys(ptyscreen.Esc)
	time.Sleep(60 * time.Millisecond)

	// A ghcr.io row: the view says the vendor's sentence, d sends nothing.
	d.keys("L")
	d.see("Tag search")
	d.keys(ptyscreen.Esc)
	time.Sleep(60 * time.Millisecond)
	d.keys("/")
	d.typeText("ghcr")
	d.keys(ptyscreen.Enter)
	d.see("ghcr.io/acme/tool", "GHCR accepts deletion only through GitHub's package API")
	d.keys("d")
	d.see("which the desk does not call. Nothing was sent.")
	d.shot("106-tag-delete-ghcr-refused")
	if got := deletes(reg); len(got) != 1 {
		t.Fatalf("a ghcr.io row sent a delete: %v", got)
	}
	if m := srv.Mutations(); len(m) != 0 {
		t.Fatalf("the daemon was sent %v", m)
	}
	d.keys(ptyscreen.Esc)
	time.Sleep(60 * time.Millisecond)
	d.keys("L", "q")
	d.quit()
}

// At 80×24, read-only: it searches, and the delete is refused.
func TestTagSearchCompactReadOnly(t *testing.T) {
	reg := fakeregistry.New()
	defer reg.Close()
	reg.SetDeleteAllowed(true)
	srv := startFake(t, func(s *fakeengine.Server) { s.SeedSearch(reg) })
	d := launchEnv(t, srv, 24, 80, append([]string{"DOCKER_HOST=" + srv.Host()}, offline...), "--read-only")
	d.see("Containers")
	d.keys("L")
	d.see("Tag search")
	d.typeText("latest")
	d.keys(ptyscreen.Enter)
	d.see("latest: 2 found", "acme/web:latest")
	d.keys("j")
	d.see("described")
	d.keys("d")
	d.see("Read-only mode")
	d.shot("107-tag-search-80x24-read-only")
	if got := deletes(reg); len(got) != 0 {
		t.Fatalf("read-only sent %v", got)
	}
	for _, r := range reg.Requests() {
		if r.Method != "GET" {
			t.Fatalf("read-only sent %s %s", r.Method, r.Path)
		}
	}
	d.keys("L", "q")
	d.quit()
}

// --no-registry: the search does not open, and nothing is sent.
func TestTagSearchNoRegistry(t *testing.T) {
	reg := fakeregistry.New()
	defer reg.Close()
	srv := startFake(t, func(s *fakeengine.Server) { s.SeedSearch(reg) })
	d := launchEnv(t, srv, 30, 120, append([]string{"DOCKER_HOST=" + srv.Host()}, offline...), "--no-registry")
	d.see("Containers")
	d.keys("L")
	d.see("--no-registry")
	if strings.Contains(d.term.Screen(), "Tag search —") || reg.Count() != 0 {
		t.Fatalf("the search opened, or sent %d requests", reg.Count())
	}
	d.keys("q")
	d.quit()
}
