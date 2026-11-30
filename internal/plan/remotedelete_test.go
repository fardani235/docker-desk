package plan

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fardani235/docker-desk/internal/fakeregistry"
	"github.com/fardani235/docker-desk/internal/jobs"
	"github.com/fardani235/docker-desk/internal/registry"
	"github.com/fardani235/docker-desk/internal/repository"
)

const rdDigest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func rdSpec(t *testing.T, name, tag string) RemoteDeleteSpec {
	t.Helper()
	repo, err := registry.ParseRepository(name)
	if err != nil {
		t.Fatal(err)
	}
	return RemoteDeleteSpec{Repo: repo, Tag: tag, Digest: rdDigest}
}

func rdAll(p Plan) string {
	return strings.Join(append(append([]string{}, p.Effects...), p.Warnings...), "\n")
}

// spaceClaims are words a remote delete never uses: the registry accepted
// a removal, and nothing is known to have been released.
var spaceClaims = []string{"freed", "frees", "reclaim", "released", "space", "bytes", " MB", " GB", "disk"}

func noSpaceClaim(t *testing.T, what, s string) {
	t.Helper()
	low := strings.ToLower(s)
	for _, w := range spaceClaims {
		if strings.Contains(low, strings.ToLower(w)) {
			t.Errorf("%s claims space (%q):\n%s", what, w, s)
		}
	}
}

// The tier, the word and the exact DELETE path.
func TestRemoteDeletePlan(t *testing.T) {
	spec := rdSpec(t, "host.test:5000/acme/api", "3.28.3")
	spec.CredSource = "auths"
	p, err := RemoteDelete(spec)
	if err != nil {
		t.Fatal(err)
	}
	if p.Tier != TierTyped || p.Word != "host.test:5000/acme/api:3.28.3" || !p.Runnable() {
		t.Fatalf("tier %v word %q runnable %v", p.Tier, p.Word, p.Runnable())
	}
	if len(p.Steps) != 1 {
		t.Fatalf("steps %+v", p.Steps)
	}
	st := p.Steps[0]
	if st.Op != OpDeleteRemoteTag || st.ID != "/v2/acme/api/manifests/"+rdDigest || st.Pin != rdDigest || st.Kind != "tag" {
		t.Fatalf("step %+v", st)
	}
	if p.Registry != "host.test:5000" || p.CredSource != "auths" || p.RemoteDelete == nil || p.RemoteDelete.Digest != rdDigest {
		t.Fatalf("identity: %q %q %+v", p.Registry, p.CredSource, p.RemoteDelete)
	}
	if p.Target.Name != p.Word || p.JobTitle != "delete remote tag" {
		t.Errorf("target %+v, job %q", p.Target, p.JobTitle)
	}
	// The word is the whole reference: latest in three repositories is
	// three different words.
	words := map[string]bool{}
	for _, name := range []string{"host.test:5000/acme/api", "host.test:5000/acme/web", "other.test/acme/api"} {
		q, err := RemoteDelete(rdSpec(t, name, "latest"))
		if err != nil {
			t.Fatal(err)
		}
		if q.Word == "latest" || !strings.HasSuffix(q.Word, ":latest") {
			t.Errorf("word %q", q.Word)
		}
		words[q.Word] = true
	}
	if len(words) != 3 {
		t.Fatalf("words collide: %v", words)
	}
}

// The delete's verb is in the plan's operation table.
func TestRemoteDeleteVerb(t *testing.T) {
	if OpDeleteRemoteTag.String() != "delete" {
		t.Fatalf("verb %q", OpDeleteRemoteTag.String())
	}
	if v, ok := opVerbs[OpDeleteRemoteTag]; !ok || v != "delete" {
		t.Fatal("the operation table lacks the remote delete")
	}
	for op := OpStart; op <= OpDeleteRemoteTag; op++ {
		if op.String() == "" {
			t.Errorf("operation %d has no verb", op)
		}
	}
}

// Every element of the confirmation, and no claim of space.
func TestRemoteDeleteConfirmationText(t *testing.T) {
	spec := rdSpec(t, "host.test:5000/acme/api", "3.28.3")
	spec.CredSource = "credHelpers ecr-login"
	spec.Siblings = repository.Siblings{Tags: []string{"stable"}, Listed: 30, Kept: 2, Asked: 25, NotChecked: 3}
	p, err := RemoteDelete(spec)
	if err != nil {
		t.Fatal(err)
	}
	all := rdAll(p)
	for _, want := range []string{
		rdDigest, // the digest, in full
		"DELETE /v2/acme/api/manifests/" + rdDigest,
		"repository:acme/api:pull,delete",
		"host.test:5000", // the registry host
		"Deleting 3.28.3 also removes stable from the registry",
		"3 other tags of this repository were not checked",
		"Every tag of host.test:5000/acme/api that names that digest stops resolving",
		"Layers remain until the registry collects garbage",
		"cannot be undone from this desk",
		"resolved again",
		"202 Accepted",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("the confirmation lacks %q:\n%s", want, all)
		}
	}
	if p.CredSource != "credHelpers ecr-login" || CredLabel(p.CredSource) != "credHelpers ecr-login" {
		t.Errorf("credential source %q", p.CredSource)
	}
	noSpaceClaim(t, "the confirmation", all)
	if strings.Contains(all, "only tag") {
		t.Errorf("claims one tag when a sibling was found:\n%s", all)
	}

	// No sibling, everything checked: the only one — within what was checked.
	spec.Siblings = repository.Siblings{Listed: 4, Kept: 1, Asked: 3}
	p, _ = RemoteDelete(spec)
	if all = rdAll(p); !strings.Contains(all, "3.28.3 is the only tag on that digest, within the 4 other tags that were checked") {
		t.Errorf("no sibling:\n%s", all)
	}
	// The check stopped at its bound: never "none".
	spec.Siblings = repository.Siblings{Listed: 99, Asked: 25, NotChecked: 74, More: true}
	p, _ = RemoteDelete(spec)
	all = rdAll(p)
	if !strings.Contains(all, "74 other tags of this repository were not checked") || !strings.Contains(all, "more tags than the one page") || strings.Contains(all, "is the only tag") {
		t.Errorf("the bound:\n%s", all)
	}
	// The list could not be read at all.
	spec.Siblings = repository.Siblings{Err: &registry.Error{Kind: registry.KindUnauthorized, Host: "host.test:5000", Reason: registry.Unauthorized401}}
	p, _ = RemoteDelete(spec)
	if all = rdAll(p); !strings.Contains(all, "other tags could not be checked") || strings.Contains(all, "is the only tag") {
		t.Errorf("an unread list:\n%s", all)
	}
	// Anonymous: said.
	spec.CredSource = ""
	p, _ = RemoteDelete(spec)
	if !strings.Contains(rdAll(p), "No credential for host.test:5000") {
		t.Errorf("anonymous:\n%s", rdAll(p))
	}
}

// What is refused before a plan exists.
func TestRemoteDeleteRefusedPlans(t *testing.T) {
	for name, want := range map[string]string{
		"alpine":                   registry.DeleteRefusedDockerHub,
		"docker.io/acme/api":       registry.DeleteRefusedDockerHub,
		"index.docker.io/acme/api": registry.DeleteRefusedDockerHub,
		"ghcr.io/acme/api":         registry.DeleteRefusedGHCR,
	} {
		_, err := RemoteDelete(rdSpec(t, name, "latest"))
		var na *NotApplicable
		if !asNA(err, &na) || !strings.Contains(na.Reason, want) || !strings.Contains(na.Reason, "Nothing was sent") {
			t.Errorf("%s: %v", name, err)
		}
	}
	ok := rdSpec(t, "host.test:5000/acme/api", "latest")
	for what, mut := range map[string]func(*RemoteDeleteSpec){
		"a tag as the digest":   func(s *RemoteDeleteSpec) { s.Digest = "latest" },
		"no digest":             func(s *RemoteDeleteSpec) { s.Digest = "" },
		"a short digest":        func(s *RemoteDeleteSpec) { s.Digest = "sha256:abc" },
		"an invalid tag":        func(s *RemoteDeleteSpec) { s.Tag = "../x" },
		"no tag":                func(s *RemoteDeleteSpec) { s.Tag = "" },
		"another host":          func(s *RemoteDeleteSpec) { s.Repo.Host = "evil.test" },
		"another key":           func(s *RemoteDeleteSpec) { s.Repo.Key = "ghcr.io" },
		"a path with traversal": func(s *RemoteDeleteSpec) { s.Repo.Path = "acme/../api" },
		"a tag on the ref":      func(s *RemoteDeleteSpec) { s.Repo.Tag = "latest" },
		"no name":               func(s *RemoteDeleteSpec) { s.Repo.Name = "" },
	} {
		s := ok
		mut(&s)
		if p, err := RemoteDelete(s); err == nil {
			t.Errorf("%s: planned %+v", what, p.Steps)
		}
	}
}

func asNA(err error, into **NotApplicable) bool {
	na, ok := err.(*NotApplicable)
	*into = na
	return ok
}

type rdRig struct {
	t   *testing.T
	reg *fakeregistry.Registry
	b   *repository.Browser
	jm  *jobs.Manager
}

func newRDRig(t *testing.T, cfgDir string) *rdRig {
	t.Helper()
	reg := fakeregistry.New()
	jm := jobs.NewManager()
	t.Cleanup(func() { jm.Close(); reg.Close() })
	return &rdRig{t: t, reg: reg, jm: jm, b: repository.New(repository.Options{ConfigDir: cfgDir})}
}

func (r *rdRig) spec(path, tag, digest string) RemoteDeleteSpec {
	r.t.Helper()
	s := rdSpec(r.t, r.reg.Host()+"/"+path, tag)
	s.Digest = digest
	return s
}

func (r *rdRig) run(env RemoteDeleteEnv, p Plan) jobs.Job {
	r.t.Helper()
	id := r.jm.Start(p.JobTitle, p.JobTarget, func(ctx context.Context, run *jobs.Run) error {
		return ExecuteRemoteDelete(ctx, env, p, run)
	})
	r.jm.Wait()
	j, _ := r.jm.Get(id)
	return j
}

func (r *rdRig) deletes() []string {
	var out []string
	for _, q := range r.reg.Requests() {
		if q.Method == "DELETE" {
			out = append(out, q.Path)
		}
	}
	return out
}

// 202: one DELETE of the confirmed digest; the report is acceptance, names
// the sibling, and claims no space.
func TestExecuteRemoteDeleteAccepted(t *testing.T) {
	r := newRDRig(t, "")
	r.reg.SetDeleteAllowed(true)
	p0 := r.reg.Push("acme/api", "3.28.3", false, fakeregistry.Image{OS: "linux", Arch: "amd64"})
	r.reg.AliasTags("acme/api", "3.28.3", "stable")
	r.reg.Push("acme/web", "3.28.3", false, fakeregistry.Image{OS: "linux", Arch: "amd64"})
	spec := r.spec("acme/api", "3.28.3", p0.Digest)
	spec.Siblings = repository.Siblings{Tags: []string{"stable"}, Listed: 1, Asked: 1}
	p, err := RemoteDelete(spec)
	if err != nil {
		t.Fatal(err)
	}
	j := r.run(RemoteDeleteEnv{Registry: r.b}, p)
	log := logText(j)
	if j.State != jobs.Succeeded {
		t.Fatalf("state %v: %s\n%s", j.State, j.Err, log)
	}
	if got := r.deletes(); len(got) != 1 || got[0] != "/v2/acme/api/manifests/"+p0.Digest {
		t.Fatalf("deletes %v", got)
	}
	for _, want := range []string{"accepted the removal of manifest " + p0.Digest, "202 Accepted", "3.28.3, stable", "layers remain in the registry until it collects garbage", "nothing on this daemon was changed"} {
		if !strings.Contains(log, want) {
			t.Errorf("the log lacks %q:\n%s", want, log)
		}
	}
	noSpaceClaim(t, "the job", log+"\n"+j.Status)
	if tags := r.reg.Tags("acme/api"); len(tags) != 0 {
		t.Errorf("tags left: %v", tags)
	}
	if dg, ok := r.reg.TagDigest("acme/web", "3.28.3"); !ok || dg != p0.Digest {
		t.Errorf("the other repository: %q %v", dg, ok)
	}
}

// The tag moved between the confirmation and the job: nothing is sent.
func TestExecuteRemoteDeleteTagMoved(t *testing.T) {
	r := newRDRig(t, "")
	r.reg.SetDeleteAllowed(true)
	old := r.reg.Push("acme/api", "latest", false, fakeregistry.Image{OS: "linux", Arch: "amd64"})
	p, err := RemoteDelete(r.spec("acme/api", "latest", old.Digest))
	if err != nil {
		t.Fatal(err)
	}
	now := r.reg.Push("acme/api", "latest", false, fakeregistry.Image{OS: "linux", Arch: "arm64"})
	j := r.run(RemoteDeleteEnv{Registry: r.b}, p)
	if j.State != jobs.Failed || !strings.Contains(j.Err, "the tag moved") || !strings.Contains(j.Err, "nothing was deleted") || len(r.deletes()) != 0 {
		t.Fatalf("state %v err %q deletes %v", j.State, j.Err, r.deletes())
	}
	if dg, _ := r.reg.TagDigest("acme/api", "latest"); dg != now.Digest {
		t.Fatal("the tag changed")
	}
	// Gone altogether.
	r.reg.Delete("acme/api", "latest")
	if j = r.run(RemoteDeleteEnv{Registry: r.b}, p); j.State != jobs.Failed || !strings.Contains(j.Err, "no longer in the registry") || len(r.deletes()) != 0 {
		t.Fatalf("gone: %v %q", j.State, j.Err)
	}
}

// 405 and a 401 for the delete scope, each with its sentence; the tag is
// not described as absent, and stays.
func TestExecuteRemoteDeleteRegistryRefusals(t *testing.T) {
	r := newRDRig(t, "")
	p0 := r.reg.Push("acme/api", "1", false, fakeregistry.Image{OS: "linux", Arch: "amd64"})
	p, _ := RemoteDelete(r.spec("acme/api", "1", p0.Digest))
	j := r.run(RemoteDeleteEnv{Registry: r.b}, p)
	if j.State != jobs.Failed || !strings.Contains(j.Err, registry.DeleteUnsupported) || !strings.Contains(j.Status, "does not allow manifest deletion") {
		t.Fatalf("405: %v %q / %q", j.State, j.Err, j.Status)
	}
	for _, never := range []string{"no such", "absent", "not found", "gone"} {
		if strings.Contains(strings.ToLower(j.Err+logText(j)), never) {
			t.Errorf("a 405 described the tag as absent (%q): %s", never, logText(j))
		}
	}
	if len(r.deletes()) != 1 {
		t.Errorf("deletes %v", r.deletes())
	}

	dir := t.TempDir()
	cfg := fmt.Sprintf(`{"auths":{%q:{"auth":%q}}}`, r.reg.Host(), base64.StdEncoding.EncodeToString([]byte("op:hunter2-pw")))
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	r.reg.SetAuth(fakeregistry.Bearer, "op", "hunter2-pw")
	r.reg.SetRealmOnRegistryHost(true)
	r.reg.SetDeleteAllowed(true)
	r.reg.SetDeleteGranted(false)
	b := repository.New(repository.Options{ConfigDir: dir})
	spec := r.spec("acme/api", "1", p0.Digest)
	spec.CredSource = "auths"
	p, _ = RemoteDelete(spec)
	j = r.run(RemoteDeleteEnv{Registry: b}, p)
	if j.State != jobs.Failed || !strings.Contains(j.Err, registry.DeleteCredentialLimit) || !strings.Contains(j.Status, "credential cannot delete") {
		t.Fatalf("401: %v %q / %q", j.State, j.Err, j.Status)
	}
	if strings.Contains(j.Err+logText(j)+j.Status, "hunter2-pw") {
		t.Fatal("the password is in the job")
	}
	if _, ok := r.reg.TagDigest("acme/api", "1"); !ok {
		t.Fatal("the tag is gone")
	}
	// The source named in the confirmation is no longer where the
	// credential comes from: nothing is sent.
	spec.CredSource = "credHelpers other"
	p, _ = RemoteDelete(spec)
	before := len(r.deletes())
	j = r.run(RemoteDeleteEnv{Registry: b}, p)
	if j.State != jobs.Failed || !strings.Contains(j.Err, "credential source changed") || len(r.deletes()) != before {
		t.Fatalf("source: %v %q", j.State, j.Err)
	}
}

// --read-only and --no-registry: nothing reaches the registry.
func TestExecuteRemoteDeleteModes(t *testing.T) {
	r := newRDRig(t, "")
	r.reg.SetDeleteAllowed(true)
	p0 := r.reg.Push("acme/api", "1", false, fakeregistry.Image{OS: "linux", Arch: "amd64"})
	p, _ := RemoteDelete(r.spec("acme/api", "1", p0.Digest))
	r.reg.Reset()

	j := r.run(RemoteDeleteEnv{ReadOnly: true, Registry: r.b}, p)
	if j.State != jobs.Failed || !strings.Contains(j.Err, "read-only mode") || r.reg.Count() != 0 {
		t.Fatalf("read-only: %v %q, %d requests", j.State, j.Err, r.reg.Count())
	}
	off := repository.New(repository.Options{Client: registry.New(registry.Options{Disabled: true})})
	j = r.run(RemoteDeleteEnv{Registry: off}, p)
	if j.State != jobs.Failed || !strings.Contains(j.Err, "--no-registry") || r.reg.Count() != 0 {
		t.Fatalf("--no-registry: %v %q, %d requests", j.State, j.Err, r.reg.Count())
	}
	if j = r.run(RemoteDeleteEnv{}, p); j.State != jobs.Failed || r.reg.Count() != 0 {
		t.Fatalf("no client: %v", j.State)
	}
	if _, ok := r.reg.TagDigest("acme/api", "1"); !ok {
		t.Fatal("the tag is gone")
	}
}

// A plan that is not exactly what RemoteDelete builds is not executed, and
// a remote delete never goes to a daemon.
func TestExecuteRemoteDeleteRefusesTamperedPlans(t *testing.T) {
	r := newRDRig(t, "")
	r.reg.SetDeleteAllowed(true)
	p0 := r.reg.Push("acme/api", "1", false, fakeregistry.Image{OS: "linux", Arch: "amd64"})
	r.reg.Push("acme/web", "1", false, fakeregistry.Image{OS: "linux", Arch: "arm64"})
	good, _ := RemoteDelete(r.spec("acme/api", "1", p0.Digest))
	r.reg.Reset()
	clone := func() Plan {
		p := good
		sp := *good.RemoteDelete
		p.RemoteDelete = &sp
		p.Steps = append([]Step(nil), good.Steps...)
		return p
	}
	other := "sha256:" + strings.Repeat("f", 64)
	for what, mut := range map[string]func(*Plan){
		"another digest in the spec": func(p *Plan) { p.RemoteDelete.Digest = other },
		"another path in the step":   func(p *Plan) { p.Steps[0].ID = "/v2/acme/web/manifests/" + p0.Digest },
		"another pin":                func(p *Plan) { p.Steps[0].Pin = other },
		"another repository":         func(p *Plan) { p.RemoteDelete.Repo.Path = "acme/web" },
		"another host":               func(p *Plan) { p.RemoteDelete.Repo.Host = "evil.test:1" },
		"another credential key":     func(p *Plan) { p.RemoteDelete.Repo.Key = "other.test" },
		"a short word":               func(p *Plan) { p.Word = "1" },
		"a y/n tier":                 func(p *Plan) { p.Tier = TierConfirm },
		"a second step":              func(p *Plan) { p.Steps = append(p.Steps, p.Steps[0]) },
		"another kind of step":       func(p *Plan) { p.Steps[0].Op = OpRemoveImage },
		"no spec":                    func(p *Plan) { p.RemoteDelete = nil },
		"a blocker":                  func(p *Plan) { p.Blockers = []string{"no"} },
		"a tag as the digest": func(p *Plan) {
			p.RemoteDelete.Digest = "1"
			p.Steps[0].Pin = "1"
			p.Steps[0].ID = "/v2/acme/api/manifests/1"
		},
		"another credential source": func(p *Plan) { p.CredSource = "auths" },
		"a copy as well":            func(p *Plan) { p.ImageCopy = &ImageCopySpec{} },
	} {
		p := clone()
		mut(&p)
		j := r.run(RemoteDeleteEnv{Registry: r.b}, p)
		if j.State != jobs.Failed {
			t.Errorf("%s: %v", what, j.State)
		}
	}
	if r.reg.Count() != 0 {
		t.Fatalf("a tampered plan sent %d requests: %+v", r.reg.Count(), r.reg.Requests())
	}

	// Execute — the daemon's executor — refuses it before anything.
	rg := newRig(t, nil)
	j := rg.run(good)
	if j.State != jobs.Failed || !strings.Contains(j.Err, "registry request") {
		t.Fatalf("Execute ran a remote delete: %v %q", j.State, j.Err)
	}
	if len(rg.srv.Mutations()) != 0 || r.reg.Count() != 0 {
		t.Fatal("something was sent")
	}
	// And a delete step smuggled into a daemon plan is not runnable.
	smuggled := Plan{Steps: []Step{{Op: OpRemoveImage, ID: "x"}, good.Steps[0]}}
	if smuggled.Runnable() {
		t.Fatal("a plan with a stray remote delete step is runnable")
	}
}

// Cancelled before it starts: no DELETE leaves.
func TestExecuteRemoteDeleteCancelled(t *testing.T) {
	r := newRDRig(t, "")
	r.reg.SetDeleteAllowed(true)
	p0 := r.reg.Push("acme/api", "1", false, fakeregistry.Image{OS: "linux", Arch: "amd64"})
	p, _ := RemoteDelete(r.spec("acme/api", "1", p0.Digest))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	id := r.jm.Start(p.JobTitle, p.JobTarget, func(_ context.Context, run *jobs.Run) error {
		return ExecuteRemoteDelete(ctx, RemoteDeleteEnv{Registry: r.b}, p, run)
	})
	r.jm.Wait()
	j, _ := r.jm.Get(id)
	if len(r.deletes()) != 0 {
		t.Fatalf("a cancelled delete was sent: %v (%v)", r.deletes(), j.State)
	}
	if _, ok := r.reg.TagDigest("acme/api", "1"); !ok {
		t.Fatal("the tag is gone")
	}
}
