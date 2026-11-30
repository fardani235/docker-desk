package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fardani235/docker-desk/internal/fakeengine"
	"github.com/fardani235/docker-desk/internal/ptyscreen"
)

// TestZstdImageInTheSandbox is `make sandbox` itself, on the image whose
// layers are all zstd-compressed: Layers, Findings, Packages and Files each
// show what the decoder read, and none says a layer was not read. The image
// beside it, with a layer that does not decompress, still says so.
func TestZstdImageInTheSandbox(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make is not installed")
	}
	const rows, cols = 42, 150
	sock := filepath.Join(t.TempDir(), "sb.sock")
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	term, err := ptyscreen.Start(rows, cols, []string{"GOFLAGS=", "GOPATH=" + os.Getenv("GOPATH"), "GOCACHE=" + os.Getenv("GOCACHE")},
		"make", "-C", root, "--no-print-directory", "sandbox", "SANDBOX_SOCKET="+sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(term.Close)
	d := &desk{t: t, term: term}
	if err := term.WaitFor(60*time.Second, "on sandbox", "shop-web-1"); err != nil {
		t.Fatal(err)
	}
	onImages := false
	open := func(ref string) {
		t.Helper()
		if !onImages {
			d.keys("1", ptyscreen.Down, "2") // Kinds: Containers, then Images; then the List
			onImages = true
		} else {
			// Clear the earlier filter, and wait: an Esc with a key right
			// behind it reads as Alt and that key.
			d.keys("2", ptyscreen.Esc)
			d.see("2 Images (27")
		}
		d.keys("/")
		// The repository's name alone: the tag is a column of its own.
		for _, r := range strings.TrimSuffix(strings.TrimPrefix(ref, "acme/"), ":1") {
			d.keys(string(r))
		}
		d.keys(ptyscreen.Enter)
		d.see("3 Details: " + ref)
	}
	unread := []string{"could not be read", "could not be walked", "was not read", "does not decompress", "not known yet", "unknown: layer", "may miss"}
	clean := func(name string, fullScreen bool) string {
		t.Helper()
		screen := d.shot(name)
		for _, no := range unread {
			if strings.Contains(screen, no) {
				t.Errorf("%s: the screen says %q of a zstd image:\n%s", name, no, screen)
			}
		}
		if fullScreen {
			packagesFrame(t, screen, cols)
		} else {
			checkFrame(t, screen, rows, cols)
		}
		return screen
	}

	// Layers: each step's files and both byte figures, stored as zstd.
	open(fakeengine.CompressedZstd)
	d.keys("3", "[") // from Info, back round to the last tab
	d.see("[Layers]", "4 steps · 4 layers", "its files hold 16.2kB", "(zstd)", "wrote    2 files", "matches the config's diff_id")
	clean("95-zstd-layers", false)

	// Findings: the rules ran on what the layers hold.
	d.keys("]", "]", "]") // Info, Inspect, Findings
	d.see("[Findings]", "findings · by layer", "supply.undeclared")
	clean("96-zstd-findings", false)

	// Packages: dpkg's database, read from a zstd layer, joined with the SBOM.
	d.keys("i")
	d.see("Packages — ", "SPDX-2.3 · 70 packages", "dpkg · /var/lib/dpkg/status (layer 4) · 66 packages", "3 undeclared")
	clean("97-zstd-packages", true)
	d.keys(ptyscreen.Esc)
	d.gone("Packages — ")

	// Files: the merged tree of four zstd layers.
	d.keys("2", "F")
	d.see("Files", fakeengine.CompressedZstd+" ·", "Nothing has been read")
	d.keys(ptyscreen.Enter)
	d.see("entries indexed", "4 layers")
	clean("98-zstd-files", true)
	d.keys(ptyscreen.Esc)
	d.gone("Files — ")

	// The damaged image beside it: its last layer is named as not read.
	open(fakeengine.CompressedDamaged)
	d.keys("F")
	d.see("Files", "Nothing has been read")
	d.keys(ptyscreen.Enter)
	d.see("layer 4: the layer is marked gzip but does not decompress", "no path is shown, or said to be")
	packagesFrame(t, d.shot("99-damaged-files"), cols)
	d.keys(ptyscreen.Esc)
	d.gone("Files — ")
	d.keys("q")
	if code, err := term.Wait(wait); err != nil || code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}
}
