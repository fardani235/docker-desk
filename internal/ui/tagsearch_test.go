package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/fardani235/docker-desk/internal/fakeengine"
	"github.com/fardani235/docker-desk/internal/fakeregistry"
	"github.com/fardani235/docker-desk/internal/jobs"
	"github.com/fardani235/docker-desk/internal/plan"
	"github.com/fardani235/docker-desk/internal/registry"
	"github.com/fardani235/docker-desk/internal/repository"
)

// tsBench is a desk on the search fixtures: latest in acme/api, acme/web
// and acme/base; latest and stable on one digest in acme/web; that digest
// also in acme/base; acme/web:latest pulled on the daemon.
type tsBench struct {
	*bench
	reg            *fakeregistry.Registry
	api, web, base string
}

func newTSBench(t *testing.T, o benchOpts) *tsBench {
	t.Helper()
	reg := fakeregistry.New()
	t.Cleanup(reg.Close)
	tb := &tsBench{reg: reg}
	o.seed = func(s *fakeengine.Server) { tb.api, tb.web, tb.base = s.SeedSearch(reg) }
	if o.width == 0 {
		o.width, o.height = 160, 44
	}
	tb.bench = newBench(t, o)
	tb.m.info.Architecture, tb.m.info.OSType = "x86_64", "linux"
	return tb
}

func regMethod(reg *fakeregistry.Registry, method string) []string {
	var out []string
	for _, r := range reg.Requests() {
		if !r.Realm && r.Method == method {
			out = append(out, r.Path)
		}
	}
	return out
}

// search opens the view (when it is closed), adds repos, and searches tag.
func (b *tsBench) search(tag string, add ...string) {
	b.t.Helper()
	if !b.m.ts.open {
		b.keys("L")
	}
	if b.m.ts.editing != tsLineNone {
		b.keys("esc")
	}
	for _, name := range add {
		b.keys("a")
		b.typeText(name)
		b.keys("enter")
	}
	b.keys("e")
	for range b.m.ts.line.Value() {
		b.keys("backspace")
	}
	b.typeText(tag)
	b.keys("enter")
	b.until("the search to end", func() bool { return b.m.ts.sum.have && !b.m.ts.sum.running && b.m.ts.job == nil })
}

func (b *tsBench) refs() []string {
	var out []string
	for _, r := range b.m.tsRows() {
		out = append(out, r.reference())
	}
	return out
}

func (b *tsBench) moveTo(ref string) tsRow {
	b.t.Helper()
	rows := b.m.tsRows()
	for i, r := range rows {
		if r.reference() == ref {
			b.m.ts.quiet = false
			b.m.tsMove(rows, i)
			b.m.ts.settledAt = time.Now()
			b.dirty()
			return r
		}
	}
	b.t.Fatalf("no row %s in %v", ref, b.refs())
	return tsRow{}
}

func (b *tsBench) describedRow(ref string) tsRow {
	b.t.Helper()
	r := b.moveTo(ref)
	b.until("a description of "+ref, func() bool {
		_, kept := b.m.ts.browser.Described(r.repo, r.tag)
		return kept && b.m.ts.descKey == ""
	})
	return r
}

// deleteDialog presses d on ref and returns the confirmation.
func (b *tsBench) deleteDialog(ref string) *dialog {
	b.t.Helper()
	b.moveTo(ref)
	b.keys("d")
	d := b.m.dlg
	if d == nil || d.kind != dlgPlan || d.plan.RemoteDelete == nil {
		b.t.Fatalf("d on %s opened no delete confirmation (status %q):\n%s", ref, b.m.status.text, b.screen())
	}
	return d
}

// L is free: no action of any kind uses it, it opens the search from every
// pane and kind, it works read-only, sends nothing, and is in the help.
func TestTagSearchKeyIsFreeAndReadOnly(t *testing.T) {
	for k := range kindActions {
		for _, a := range kindActions[k] {
			if a.key == keyTagSearch {
				t.Fatalf("%s: %q is %s", kindNames[k], keyTagSearch, a.label)
			}
		}
	}
	b := newTSBench(t, benchOpts{readOnly: true})
	for k := Kind(0); k < kindCount; k++ {
		for p := Pane(0); p < paneCount; p++ {
			b.kind(k)
			b.m.focus = p
			b.keys("L")
			if !b.m.ts.open || b.m.ts.editing != tsLineTag || b.m.dlg != nil {
				t.Fatalf("%s, pane %d: L opened=%v editing=%v", kindNames[k], p, b.m.ts.open, b.m.ts.editing)
			}
			b.keys("esc", "esc")
			if b.m.ts.open || b.m.focus != p || b.m.kind != k {
				t.Fatalf("%s, pane %d: not put back (open=%v focus=%d kind=%s)", kindNames[k], p, b.m.ts.open, b.m.focus, kindNames[b.m.kind])
			}
		}
	}
	if b.reg.Count() != 0 || len(b.srv.Mutations()) != 0 {
		t.Fatalf("opening sent %d registry requests, %d mutations", b.reg.Count(), len(b.srv.Mutations()))
	}
	// Read-only searches: the search sends reads only.
	b.search("latest")
	if got := b.refs(); len(got) != 2 {
		t.Fatalf("read-only search found %v", got)
	}
	text := strings.Join(strings.Fields(ansi.Strip(strings.Join(b.m.helpLines(200), "\n"))), " ")
	for _, want := range []string{"Tag search", "one tag across repositories", "DELETE /v2/<path>/manifests/<digest>"} {
		if !strings.Contains(text, want) {
			t.Errorf("the help lacks %q", want)
		}
	}
	if strings.Contains(text, "delete the highlighted tag from its registry") {
		t.Error("the read-only help offers the delete")
	}
}

// Under --no-registry the search does not open and nothing is sent; the
// delete is refused too, however it is reached.
func TestTagSearchNoRegistry(t *testing.T) {
	b := newTSBench(t, benchOpts{noRegistry: true})
	b.keys("L")
	if b.m.ts.open || !strings.Contains(b.m.status.text, "--no-registry") {
		t.Fatalf("open=%v status %q", b.m.ts.open, b.m.status.text)
	}
	repo, _ := registry.ParseRepository(b.web)
	row := tsRow{key: repository.Key(repo, "latest"), repo: repo, tag: "latest"}
	if cmd := b.m.prepareRemoteDelete(row); cmd != nil || b.m.preparing || b.m.dlg != nil {
		t.Fatal("a delete was prepared under --no-registry")
	}
	if !strings.Contains(b.m.status.text, "--no-registry") || !strings.Contains(b.m.status.text, "Nothing was sent") {
		t.Errorf("status %q", b.m.status.text)
	}
	// A plan built elsewhere is not runnable here either.
	p, err := plan.RemoteDelete(plan.RemoteDeleteSpec{Repo: repo, Tag: "latest", Digest: "sha256:" + strings.Repeat("a", 64)})
	if err != nil {
		t.Fatal(err)
	}
	if id := b.m.runPlan(p); id != 0 || len(b.m.livePlan(p).Blockers) == 0 {
		t.Fatalf("a remote delete started under --no-registry (job %d)", id)
	}
	if b.reg.Count() != 0 {
		t.Fatalf("%d registry requests under --no-registry", b.reg.Count())
	}
}

// While a line is typed every key is text: a name made of action keys
// triggers none of them. Esc steps out of the line, then clears the
// filter, then closes.
func TestTagSearchTypedLinesTakeEveryKey(t *testing.T) {
	b := newTSBench(t, benchOpts{})
	b.reg.SetDeleteAllowed(true)
	b.keys("L")
	for range b.m.ts.line.Value() {
		b.keys("backspace")
	}
	b.typeText("qdLea?/DxrTc")
	if b.m.quitting || !b.m.ts.open || b.m.dlg != nil || b.m.ts.line.Value() != "qdLea?/DxrTc" || b.m.ts.editing != tsLineTag {
		t.Fatalf("a key in the tag line acted: quitting=%v open=%v dlg=%v line=%q", b.m.quitting, b.m.ts.open, b.m.dlg != nil, b.m.ts.line.Value())
	}
	b.keys("enter") // not a tag: refused, nothing asked
	if b.m.ts.lineErr == "" || b.m.ts.job != nil || b.reg.Count() != 0 {
		t.Fatalf("an invalid tag: err %q, job %v, %d requests", b.m.ts.lineErr, b.m.ts.job != nil, b.reg.Count())
	}
	b.keys("esc")
	if !b.m.ts.open || b.m.ts.editing != tsLineNone {
		t.Fatal("Esc did not step out of the line")
	}
	// The add line: a repository whose name is made of action keys.
	name := b.reg.Host() + "/dlq/e-a.x_r"
	b.keys("a")
	b.typeText(name)
	if b.m.dlg != nil || b.m.quitting || b.m.ts.line.Value() != name {
		t.Fatalf("a key in the add line acted: line=%q", b.m.ts.line.Value())
	}
	b.keys("enter")
	if len(b.m.ts.added) != 1 || b.m.ts.added[0] != name || b.reg.Count() != 0 {
		t.Fatalf("added %v, %d requests", b.m.ts.added, b.reg.Count())
	}
	// Not a name: refused, the line stays.
	b.keys("a")
	b.typeText("Not A Name")
	b.keys("enter")
	if b.m.ts.editing != tsLineAdd || b.m.ts.lineErr == "" || len(b.m.ts.added) != 1 {
		t.Fatalf("an invalid name: editing=%v err=%q added=%v", b.m.ts.editing, b.m.ts.lineErr, b.m.ts.added)
	}
	b.keys("esc")

	b.search("latest", b.base)
	before := b.reg.Count()
	b.keys("/")
	b.typeText("dqLweb")
	if b.m.dlg != nil || b.m.quitting || !b.m.ts.open || b.m.ts.query != "dqLweb" || len(regMethod(b.reg, "DELETE")) != 0 {
		t.Fatalf("a key in the filter acted: query %q", b.m.ts.query)
	}
	b.keys("esc") // undoes the filter being typed
	b.keys("/")
	b.typeText("web")
	b.keys("enter")
	if got := b.refs(); len(got) != 1 || got[0] != b.web+":latest" {
		t.Fatalf("filtered rows %v", got)
	}
	b.keys("esc") // the filter first
	if !b.m.ts.open || b.m.ts.query != "" || len(b.refs()) < 3 {
		t.Fatalf("Esc: open=%v query=%q rows=%v", b.m.ts.open, b.m.ts.query, b.refs())
	}
	b.keys("esc") // then the view
	if b.m.ts.open {
		t.Fatal("Esc did not close")
	}
	if b.reg.Count() != before {
		t.Errorf("filtering sent %d requests", b.reg.Count()-before)
	}
	// The operator's list is the session's: it is still there.
	b.keys("L")
	if len(b.m.ts.added) != 2 {
		t.Fatalf("the list was dropped: %v", b.m.ts.added)
	}
}

// latest in three repositories is three rows, each naming its repository;
// one tags/list request a repository and no manifest until a key rests the
// highlight on a row; "here" only on the repository whose image records the
// digest — though another repository holds the very same digest.
func TestTagSearchThreeRepositoriesThreeRows(t *testing.T) {
	b := newTSBench(t, benchOpts{})
	b.search("latest", b.base)
	want := []string{b.api + ":latest", b.web + ":latest", b.base + ":latest"}
	if got := b.refs(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("rows %v\nwant %v", got, want)
	}
	for _, path := range []string{"acme/api", "acme/web", "acme/base"} {
		if n := registryCalls(b.reg, "/v2/"+path+"/tags/list"); n != 1 {
			t.Errorf("%s: %d tag list requests", path, n)
		}
	}
	// The search has answered, and nothing has moved the highlight.
	b.run(120 * time.Millisecond)
	if n := registryCalls(b.reg, "/manifests/"); n != 0 || !b.m.ts.quiet {
		t.Fatalf("%d manifest requests before a highlight (quiet=%v)", n, b.m.ts.quiet)
	}
	b.see("not asked: no manifest is read until a key rests the highlight")
	// The pointer places a highlight; that asks nothing either.
	b.m.mouseTagSearch(hit{}, 1)
	b.run(120 * time.Millisecond)
	if n := registryCalls(b.reg, "/manifests/"); n != 0 {
		t.Fatalf("the pointer read %d manifests", n)
	}
	// A key does: one request for the row it rests on.
	b.keys("j")
	b.until("one description", func() bool { return registryCalls(b.reg, "/manifests/") == 1 && b.m.ts.descKey == "" })
	b.run(80 * time.Millisecond)
	if n := registryCalls(b.reg, "/manifests/"); n != 1 {
		t.Fatalf("%d manifest requests for one highlight", n)
	}

	here := map[string]string{}
	for _, ref := range want {
		r := b.describedRow(ref)
		cells, _ := b.m.tsCells(r)
		here[ref] = cells[2]
	}
	if here[b.web+":latest"] != "here" || here[b.base+":latest"] != "-" || here[b.api+":latest"] != "-" {
		t.Fatalf("HERE: %v", here)
	}
	// web and base name one digest: the join is by repository all the same.
	dw, _ := b.m.ts.browser.Described(b.m.tsRows()[1].repo, "latest")
	db, _ := b.m.ts.browser.Described(b.m.tsRows()[2].repo, "latest")
	if dw.Digest != db.Digest {
		t.Fatal("the fixture wants one digest in two repositories")
	}
	for _, r := range b.reg.Requests() {
		if r.Method != "GET" {
			t.Errorf("the search sent %s %s", r.Method, r.Path)
		}
	}
	b.assertFrameGeometry()
}

// A 401 is that repository's answer, said as the 401 it is, and the others
// are still searched.
func TestTagSearch401IsNotAbsence(t *testing.T) {
	b := newTSBench(t, benchOpts{})
	b.reg.Conceal("acme/api")
	b.search("latest", b.base)
	got := b.refs()
	if len(got) != 3 || got[0] != b.web+":latest" || got[1] != b.base+":latest" || got[2] != b.api {
		t.Fatalf("rows %v", got)
	}
	row := b.m.tsRows()[2]
	if row.hit() || !strings.Contains(row.note, "answered 401") || strings.Contains(row.note, "does not list") {
		t.Fatalf("the 401 row: %+v", row)
	}
	if s := b.m.ts.sum; s.found != 2 || s.noList != 1 || s.absent != 0 {
		t.Fatalf("summary %+v", s)
	}
	// d on a row that is not a result sends nothing.
	b.moveTo(b.api)
	b.keys("d")
	if b.m.dlg != nil || !strings.Contains(b.m.status.text, "no result to delete") {
		t.Fatalf("d on a 401 row: dlg=%v status %q", b.m.dlg != nil, b.m.status.text)
	}
}

// d opens a typed confirmation and sends nothing; no single key deletes;
// only the full repository:tag, typed, sends exactly one DELETE — of that
// repository's digest.
func TestTagSearchDeleteNeedsTheFullReference(t *testing.T) {
	b := newTSBench(t, benchOpts{})
	b.reg.SetDeleteAllowed(true)
	b.search("latest", b.base)
	ref := b.web + ":latest"
	webDigest, _ := b.reg.TagDigest("acme/web", "latest")

	// No single key, on a result, deletes anything.
	b.moveTo(ref)
	for _, k := range strings.Split("a b c d e f g h i j k l m n o p r s t u v w x y z A B C D E F G H I J K M N O P Q R S U V W X Y Z 0 1 2 3 4 5 6 7 8 9 enter tab space delete backspace ctrl+d ctrl+x up down", " ") {
		b.keys(k)
		if n := len(regMethod(b.reg, "DELETE")); n != 0 {
			t.Fatalf("the key %q sent a DELETE", k)
		}
		for i := 0; i < 3 && (b.m.dlg != nil || b.m.ts.editing != tsLineNone || b.m.ts.filtering); i++ {
			b.keys("esc")
		}
		if b.m.rb.open {
			b.keys("B")
		}
		if !b.m.ts.open {
			b.keys("L", "esc")
		}
		// r searches again: its rows come back before the next key.
		b.until("the search to end", func() bool { return b.m.ts.job == nil && len(b.m.ts.rows) > 0 })
		b.moveTo(ref)
	}

	b.reg.Reset() // from here on: only what the delete itself sends
	d := b.deleteDialog(ref)
	p := d.plan
	if p.Tier != plan.TierTyped || p.Word != ref || !d.hasInput || len(regMethod(b.reg, "DELETE")) != 0 {
		t.Fatalf("tier %v word %q input %v deletes %v", p.Tier, p.Word, d.hasInput, regMethod(b.reg, "DELETE"))
	}
	if p.Steps[0].ID != "/v2/acme/web/manifests/"+webDigest || p.Steps[0].Pin != webDigest {
		t.Fatalf("step %+v", p.Steps[0])
	}
	text := b.dialogText()
	for _, want := range []string{
		"Delete remote tag", ref, "manifest " + webDigest, "registry " + b.reg.Host(), "login none found",
		"Deleting latest also removes stable from the registry",
		"Layers remain until the registry collects garbage",
		"cannot be undone from this desk",
		"Type " + ref + " and press Enter",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the dialog lacks %q:\n%s", want, text)
		}
	}
	for _, never := range []string{"frees", "freed", "reclaim"} {
		if strings.Contains(strings.ToLower(text), never) {
			t.Errorf("the dialog claims space (%q)", never)
		}
	}
	if strings.Contains(text, "daemon sandbox") {
		t.Error("the dialog names a daemon for a registry request")
	}
	b.assertFrameGeometry()

	// y is not consent; Enter alone is not; the tag alone is not; the
	// repository's last part with the tag is not.
	b.keys("y")
	b.keys("enter")
	if b.m.dlg == nil || len(regMethod(b.reg, "DELETE")) != 0 {
		t.Fatal("y or Enter confirmed")
	}
	for _, wrong := range []string{"latest", "web:latest", "acme/web:latest", ref + " ", b.base + ":latest"} {
		for range b.m.dlg.input.Value() {
			b.keys("backspace")
		}
		b.typeText(wrong)
		b.keys("enter")
		if b.m.dlg == nil || !b.m.dlg.mismatch || len(regMethod(b.reg, "DELETE")) != 0 {
			t.Fatalf("%q confirmed", wrong)
		}
		if !strings.Contains(b.dialogText(), "does not match the full reference") {
			t.Errorf("%q: the dialog does not say the text does not match:\n%s", wrong, b.dialogText())
		}
	}
	for range b.m.dlg.input.Value() {
		b.keys("backspace")
	}
	b.typeText(ref)
	b.keys("enter")
	if b.m.dlg != nil {
		t.Fatal("the full reference did not confirm")
	}
	j := b.waitJob(b.lastJob().ID)
	log := strings.Join(j.Log, "\n")
	if j.State != jobs.Succeeded {
		t.Fatalf("job %v: %s\n%s", j.State, j.Err, log)
	}
	if got := regMethod(b.reg, "DELETE"); len(got) != 1 || got[0] != "/v2/acme/web/manifests/"+webDigest {
		t.Fatalf("deletes %v", got)
	}
	for _, want := range []string{"202 Accepted", "latest, stable", "layers remain in the registry until it collects garbage"} {
		if !strings.Contains(log, want) {
			t.Errorf("the job lacks %q:\n%s", want, log)
		}
	}
	for _, never := range []string{"freed", "reclaim", "space"} {
		if strings.Contains(strings.ToLower(log+j.Status), never) {
			t.Errorf("the job claims space (%q):\n%s", never, log)
		}
	}
	// Only acme/web lost that digest: acme/base holds the same one, still.
	if tags := b.reg.Tags("acme/web"); len(tags) != 1 || tags[0] != "1.9.0" {
		t.Errorf("acme/web: %v", tags)
	}
	if dg, ok := b.reg.TagDigest("acme/base", "latest"); !ok || dg != webDigest {
		t.Errorf("acme/base:latest: %q %v", dg, ok)
	}
	if _, ok := b.reg.TagDigest("acme/api", "latest"); !ok {
		t.Error("acme/api:latest is gone")
	}
	// The row left the results; nothing was listed again; the daemon was
	// sent nothing.
	b.until("the row to leave", func() bool { return len(b.refs()) == 2 })
	if got := b.refs(); got[0] != b.api+":latest" || got[1] != b.base+":latest" {
		t.Fatalf("rows after the delete: %v", got)
	}
	if n := registryCalls(b.reg, "/v2/acme/web/tags/list"); n != 1 { // the sibling check, and no listing after
		t.Errorf("%d tag list requests for acme/web", n)
	}
	if m := b.srv.Mutations(); len(m) != 0 {
		t.Errorf("the daemon was sent %v", m)
	}
}

// The tag moved between the confirmation and Enter: nothing is deleted.
func TestTagSearchDeleteIsBoundToTheDigestShown(t *testing.T) {
	b := newTSBench(t, benchOpts{})
	b.reg.SetDeleteAllowed(true)
	b.search("latest", b.base)
	ref := b.base + ":latest"
	b.deleteDialog(ref)
	now := b.reg.Push("acme/base", "latest", false, fakeregistry.Image{OS: "linux", Arch: "arm64"})
	b.typeText(ref)
	b.keys("enter")
	j := b.waitJob(b.lastJob().ID)
	if j.State != jobs.Failed || !strings.Contains(j.Err, "the tag moved") || len(regMethod(b.reg, "DELETE")) != 0 {
		t.Fatalf("job %v %q, deletes %v", j.State, j.Err, regMethod(b.reg, "DELETE"))
	}
	if dg, _ := b.reg.TagDigest("acme/base", "latest"); dg != now.Digest {
		t.Fatal("the tag changed")
	}
	if len(b.refs()) != 3 {
		t.Fatalf("a failed delete removed a row: %v", b.refs())
	}
}

// A registry that does not allow deletion: said as that, and the row stays.
func TestTagSearchDeleteUnsupported(t *testing.T) {
	b := newTSBench(t, benchOpts{})
	b.search("latest", b.base)
	ref := b.base + ":latest"
	b.deleteDialog(ref)
	b.typeText(ref)
	b.keys("enter")
	j := b.waitJob(b.lastJob().ID)
	if j.State != jobs.Failed || !strings.Contains(j.Err, registry.DeleteUnsupported) {
		t.Fatalf("job %v %q", j.State, j.Err)
	}
	if _, ok := b.reg.TagDigest("acme/base", "latest"); !ok || len(b.refs()) != 3 {
		t.Fatal("a refused delete changed something")
	}
}

// docker.io and ghcr.io: the view says the vendor sentence before any
// confirmation, d opens none, and no request is sent.
func TestTagSearchVendorRefusals(t *testing.T) {
	b := newTSBench(t, benchOpts{})
	b.keys("L", "esc")
	for name, want := range map[string]string{
		"ghcr.io/acme/api": registry.DeleteRefusedGHCR,
		"alpine":           registry.DeleteRefusedDockerHub,
		"docker.io/acme/x": registry.DeleteRefusedDockerHub,
	} {
		repo, err := registry.ParseRepository(name)
		if err != nil {
			t.Fatal(err)
		}
		row := tsRow{key: repository.Key(repo, "latest"), repo: repo, tag: "latest"}
		b.m.ts.rows, b.m.ts.cursorKey, b.m.ts.quiet = []tsRow{row}, row.key, true
		b.m.ts.sum = tsSummary{have: true, tag: "latest", found: 1, asked: 1}
		b.dirty()
		// Said in the view, before d is pressed.
		if flat := b.flat(); !strings.Contains(flat, want) || !strings.Contains(flat, "d sends nothing here") {
			t.Errorf("%s: the view does not say %q:\n%s", name, want, b.screen())
		}
		sent := b.m.ts.browser.Requests()
		b.keys("d")
		if b.m.dlg != nil || b.m.preparing {
			t.Fatalf("%s: a confirmation opened", name)
		}
		if !strings.Contains(b.m.status.text, want) || !strings.Contains(b.m.status.text, "Nothing was sent") {
			t.Errorf("%s: status %q", name, b.m.status.text)
		}
		if b.m.ts.browser.Requests() != sent || b.reg.Count() != 0 {
			t.Fatalf("%s: a request was sent", name)
		}
	}
}

// Read-only refuses the delete and still searches; a selection refuses it
// as one at a time. Nothing is sent in either case.
func TestTagSearchDeleteFollowsTheMutationRules(t *testing.T) {
	ro := newTSBench(t, benchOpts{readOnly: true})
	ro.reg.SetDeleteAllowed(true)
	ro.search("latest", ro.base)
	if len(ro.refs()) != 3 {
		t.Fatalf("read-only search: %v", ro.refs())
	}
	before := ro.reg.Count()
	ro.moveTo(ro.web + ":latest")
	ro.keys("d")
	if ro.m.dlg != nil || !strings.Contains(ro.m.status.text, "Read-only mode") || len(regMethod(ro.reg, "DELETE")) != 0 {
		t.Fatalf("read-only d: dlg=%v status %q", ro.m.dlg != nil, ro.m.status.text)
	}
	ro.run(60 * time.Millisecond)
	if n := ro.reg.Count() - before; n > 1 { // the highlight's own description, at most
		t.Errorf("read-only d sent %d requests", n)
	}
	if strings.Contains(strings.Join(ro.m.tagSearchHints(), " "), "delete") {
		t.Error("the read-only footer offers the delete")
	}
	ro.see("read-only mode: d is refused")
	// A plan confirmed elsewhere does not run read-only either.
	repo, _ := registry.ParseRepository(ro.web)
	dg, _ := ro.reg.TagDigest("acme/web", "latest")
	p, _ := plan.RemoteDelete(plan.RemoteDeleteSpec{Repo: repo, Tag: "latest", Digest: dg})
	if id := ro.m.runPlan(p); id != 0 || len(regMethod(ro.reg, "DELETE")) != 0 {
		t.Fatal("a remote delete ran read-only")
	}

	b := newTSBench(t, benchOpts{})
	b.reg.SetDeleteAllowed(true)
	b.kind(KindImages)
	b.m.focus = PaneList
	b.selectImage(b.api + ":3.28.2")
	b.keys(" ")
	b.selectImage(b.api + ":stable")
	b.keys(" ")
	if len(b.m.markedRows(KindImages)) != 2 {
		t.Fatalf("selection: %d", len(b.m.markedRows(KindImages)))
	}
	b.search("latest", b.base)
	b.moveTo(b.web + ":latest")
	b.keys("d")
	if b.m.dlg != nil || !strings.Contains(b.m.status.text, "one object at a time") || !strings.Contains(b.m.status.text, "Nothing was sent") {
		t.Fatalf("a selection: dlg=%v status %q", b.m.dlg != nil, b.m.status.text)
	}
	if len(regMethod(b.reg, "DELETE")) != 0 || registryCalls(b.reg, "/manifests/") > 1 {
		t.Fatalf("a selection sent requests: %v", b.reg.Requests())
	}
}

// Discovery: only when asked, one page a request, the next only on Tab;
// docker.io and ghcr.io are never asked; a 401 is "does not allow listing".
func TestTagSearchDiscovery(t *testing.T) {
	b := newTSBench(t, benchOpts{})
	for i := 0; i < 130; i++ {
		b.reg.Push(fmt.Sprintf("bulk/app%03d", i), "1", false, fakeregistry.Image{OS: "linux", Arch: "amd64"})
	}
	b.keys("L", "esc")
	b.run(80 * time.Millisecond)
	if n := registryCalls(b.reg, "/_catalog"); n != 0 {
		t.Fatalf("%d catalogue requests without being asked", n)
	}
	discover := func(host string) {
		b.keys("D")
		b.typeText(host)
		b.keys("enter")
		b.until("discovery to settle", func() bool { return b.m.ts.disc != nil && !b.m.ts.disc.busy })
	}
	for host, want := range map[string]string{"ghcr.io": "not a list of the operator's repositories", "docker.io": "does not list its repositories"} {
		sent := b.m.ts.browser.Requests()
		discover(host)
		if !strings.Contains(b.m.ts.disc.note, want) || b.m.ts.browser.Requests() != sent || len(b.m.ts.added) != 0 {
			t.Fatalf("%s: note %q, added %v", host, b.m.ts.disc.note, b.m.ts.added)
		}
		b.see(want)
	}
	if b.reg.Count() != 0 {
		t.Fatalf("%d requests", b.reg.Count())
	}
	// Not a host.
	b.keys("D")
	b.typeText("acme/api")
	b.keys("enter")
	if b.m.ts.editing != tsLineDiscover || b.m.ts.lineErr == "" || b.reg.Count() != 0 {
		t.Fatalf("a repository as a host: err %q", b.m.ts.lineErr)
	}
	b.keys("esc")

	discover(b.reg.Host())
	if n := registryCalls(b.reg, "/_catalog"); n != 1 || len(b.m.ts.added) != 100 || b.m.ts.disc.next == "" {
		t.Fatalf("first page: %d requests, %d added, next %q", n, len(b.m.ts.added), b.m.ts.disc.next)
	}
	b.run(80 * time.Millisecond)
	if n := registryCalls(b.reg, "/_catalog"); n != 1 {
		t.Fatalf("the next page was read without Tab (%d requests)", n)
	}
	b.keys("tab")
	b.until("the second page", func() bool { return !b.m.ts.disc.busy && b.m.ts.disc.pages == 2 })
	if n := registryCalls(b.reg, "/_catalog"); n != 2 || len(b.m.ts.added) != 133 || b.m.ts.disc.next != "" {
		t.Fatalf("second page: %d requests, %d added", n, len(b.m.ts.added))
	}
	if n := registryCalls(b.reg, "/tags/list") + registryCalls(b.reg, "/manifests/"); n != 0 {
		t.Fatalf("discovery read %d repositories", n)
	}
	b.assertFrameGeometry()

	// A refused catalogue: not allowed to list — never "none".
	b.keys("x")
	b.reg.RefuseCatalog()
	discover(b.reg.Host())
	note := b.m.ts.disc.note
	if !strings.Contains(strings.ToLower(note), registry.CatalogNotAllowed) || len(b.m.ts.added) != 0 {
		t.Fatalf("401: %q", note)
	}
	for _, never := range []string{"none", "no repositories", "empty"} {
		if strings.Contains(strings.ToLower(note), never) {
			t.Errorf("a 401 said as absence (%q): %s", never, note)
		}
	}
}

// From the repository browser: the browsed repository is in the set, the
// highlighted tag is on the line, and closing returns to the browser.
func TestTagSearchFromTheBrowser(t *testing.T) {
	b := newTSBench(t, benchOpts{})
	b.kind(KindImages)
	b.selectImage(b.api + ":3.28.2")
	b.keys("B")
	b.until("the tag list", func() bool { return b.m.rb.listing != nil })
	b.keys("L")
	if !b.m.ts.open || !b.m.rb.open || b.m.ts.line.Value() != "3.28.2" {
		t.Fatalf("open=%v browser=%v line=%q", b.m.ts.open, b.m.rb.open, b.m.ts.line.Value())
	}
	set := b.m.tsSet()
	if set.Browsed != 1 || set.Repos[0].Repository() != b.api {
		t.Fatalf("set %+v", set)
	}
	b.keys("esc", "esc")
	if b.m.ts.open || !b.m.rb.open {
		t.Fatalf("closing: search=%v browser=%v", b.m.ts.open, b.m.rb.open)
	}
	// The browser itself asks no catalogue.
	if n := registryCalls(b.reg, "/_catalog"); n != 0 {
		t.Fatalf("the browser sent %d catalogue requests", n)
	}
}

// Every state of the view fits the terminal, at both sizes.
func TestTagSearchLayouts(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 40}, {200, 50}} {
		for _, ro := range []bool{false, true} {
			b := newTSBench(t, benchOpts{width: size[0], height: size[1], readOnly: ro})
			b.reg.Conceal("acme/api")
			b.keys("L")
			b.assertFrameGeometry()
			b.keys("esc", "a")
			b.assertFrameGeometry()
			b.keys("esc", "D")
			b.assertFrameGeometry()
			b.keys("esc")
			b.search("latest", b.base)
			b.assertFrameGeometry()
			b.describedRow(b.web + ":latest")
			b.assertFrameGeometry()
			b.keys("/")
			b.typeText("zzz")
			b.assertFrameGeometry()
			b.keys("esc")
			b.keys("?")
			b.assertFrameGeometry()
			b.keys("esc")
			if !ro {
				b.reg.SetDeleteAllowed(true)
				b.deleteDialog(b.web + ":latest")
				b.assertFrameGeometry()
				// Whatever the size, the prompt and the word are on screen.
				if s := b.dialogText(); !strings.Contains(s, "press Enter") {
					t.Errorf("%dx%d: the prompt is cut:\n%s", size[0], size[1], b.screen())
				}
			}
		}
	}
}

// A key pressed while the confirmation is being built drops it: no dialog
// appears under keys typed for something else.
func TestTagSearchDroppedPreparation(t *testing.T) {
	b := newTSBench(t, benchOpts{})
	b.reg.SetDeleteAllowed(true)
	b.search("latest", b.base)
	b.moveTo(b.web + ":latest")
	b.step(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d")})
	if !b.m.preparing {
		t.Skip("the confirmation was built before the next key")
	}
	b.step(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	b.run(150 * time.Millisecond)
	if b.m.dlg != nil || len(regMethod(b.reg, "DELETE")) != 0 {
		t.Fatal("a dropped confirmation opened")
	}
}
