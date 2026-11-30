package repository

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/fakeregistry"
	"github.com/fardani235/docker-desk/internal/registry"
)

var one = fakeregistry.Image{OS: "linux", Arch: "amd64"}

func mustRepo(t *testing.T, reg *fakeregistry.Registry, path string) registry.Ref {
	t.Helper()
	r, err := registry.ParseRepository(reg.Host() + "/" + path)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func paths(reg *fakeregistry.Registry, method, contains string) []string {
	var out []string
	for _, q := range reg.Requests() {
		if !q.Realm && (method == "" || q.Method == method) && strings.Contains(q.Path, contains) {
			out = append(out, q.Path)
		}
	}
	return out
}

func names(repos []registry.Ref) []string {
	var out []string
	for _, r := range repos {
		out = append(out, r.Repository())
	}
	return out
}

// The set: browsed, then local images, then the operator's names — each
// once, after normalisation; an invalid name is reported and not asked.
func TestBuildSetDeduplicatesAndReportsInvalid(t *testing.T) {
	images := []engine.Image{
		{ID: "a", RepoTags: []string{"acme/web:1", "acme/web:2", "<none>:<none>"}, RepoDigests: []string{"acme/web@sha256:" + strings.Repeat("a", 64)}},
		{ID: "b", RepoTags: []string{"h.example:5000/acme/api:1"}},
		{ID: "c", RepoDigests: []string{"ghcr.io/acme/tool@sha256:" + strings.Repeat("b", 64)}},
	}
	s := BuildSet("h.example:5000/acme/api", images, []string{"acme/base", "docker.io/acme/web:latest", "acme/base:3", "Not A Name", " acme/extra ", ""})
	want := []string{"h.example:5000/acme/api", "acme/web", "ghcr.io/acme/tool", "acme/base", "acme/extra"}
	if got := names(s.Repos); !reflect.DeepEqual(got, want) {
		t.Fatalf("set %v\nwant %v", got, want)
	}
	if s.Browsed != 1 || s.Local != 2 || s.Added != 2 {
		t.Errorf("counts: %+v", s)
	}
	if !reflect.DeepEqual(s.Invalid, []string{"Not A Name", ""}) {
		t.Errorf("invalid: %q", s.Invalid)
	}
	for _, r := range s.Repos {
		if r.Tag != "" {
			t.Errorf("%s kept a tag", r.Name)
		}
	}
	// No browsed repository, no images: only what the operator names.
	if s := BuildSet("", nil, []string{"acme/api", "acme/api"}); len(s.Repos) != 1 || s.Added != 1 {
		t.Errorf("a repeated name: %+v", s)
	}
}

// One tags/list request a repository, an exact match, no manifest; a 401 is
// that repository's answer and the others are still asked.
func TestSearchOneRequestARepositoryExactMatch(t *testing.T) {
	reg := fakeregistry.New()
	defer reg.Close()
	reg.Push("acme/api", "latest", false, one)
	reg.Push("acme/web", "latest", false, one)
	reg.Push("acme/base", "latest-2", false, one) // not the tag: no pattern matching
	reg.Push("acme/base", "LATEST", false, one)
	reg.Push("acme/secret", "latest", false, one)
	reg.Conceal("acme/secret")
	b := New(Options{})
	set := BuildSet("", nil, []string{reg.Host() + "/acme/api", reg.Host() + "/acme/secret", reg.Host() + "/acme/web", reg.Host() + "/acme/base", reg.Host() + "/acme/none"})

	var progress []string
	res, err := b.Search(context.Background(), set.Repos, "latest", func(done, total int, a Answer) {
		progress = append(progress, fmt.Sprintf("%d/%d %s %v", done, total, a.Repo.Path, a.Found))
	})
	if err != nil || res.Asked != 5 || res.NotAsked != 0 || res.Quota || res.Cancelled {
		t.Fatalf("result %+v, %v", res, err)
	}
	if hits := res.Hits(); len(hits) != 2 || hits[0].Repo.Path != "acme/api" || hits[1].Repo.Path != "acme/web" {
		t.Fatalf("hits: %+v", hits)
	}
	if len(progress) != 5 || progress[4] != "5/5 acme/none false" {
		t.Errorf("progress: %v", progress)
	}
	// The concealed repository carries the 401 sentence — not absence.
	secret := res.Answers[1]
	if registry.KindOf(secret.Err) != registry.KindUnauthorized || !strings.Contains(secret.Err.Error(), registry.Unauthorized401) || secret.Found {
		t.Errorf("401: %+v", secret)
	}
	if none := res.Answers[4]; registry.KindOf(none.Err) != registry.KindNotFound {
		t.Errorf("404: %+v", none)
	}
	if base := res.Answers[3]; base.Found || base.More || base.Err != nil {
		t.Errorf("a near name matched: %+v", base)
	}
	for _, path := range []string{"acme/api", "acme/web", "acme/base", "acme/none"} {
		if n := len(paths(reg, "GET", "/v2/"+path+"/tags/list")); n != 1 {
			t.Errorf("%s: %d tag list requests", path, n)
		}
	}
	if m := paths(reg, "", "/manifests/"); len(m) != 0 {
		t.Errorf("a search read manifests: %v", m)
	}
	for _, q := range reg.Requests() {
		if q.Method != "GET" {
			t.Errorf("a search sent %s %s", q.Method, q.Path)
		}
	}
}

// A repository with more tags than one page: the tag may be past it, and
// that is said as not known — never as absent.
func TestSearchSaysWhenTheListGoesOn(t *testing.T) {
	reg := fakeregistry.New()
	defer reg.Close()
	reg.Push("acme/big", "a000", false, one)
	var more []string
	for i := 1; i < 150; i++ {
		more = append(more, fmt.Sprintf("a%03d", i))
	}
	reg.AliasTags("acme/big", "a000", append(more, "latest")...)
	b := New(Options{})
	res, err := b.Search(context.Background(), []registry.Ref{mustRepo(t, reg, "acme/big")}, "latest", nil)
	if err != nil || len(res.Answers) != 1 || res.Answers[0].Found || !res.Answers[0].More {
		t.Fatalf("%+v %v", res, err)
	}
	if reg.Count() != 1 {
		t.Errorf("%d requests", reg.Count())
	}
}

// The budget: only the budgeted repositories are asked, and the rest are
// counted.
func TestSearchBudget(t *testing.T) {
	reg := fakeregistry.New()
	defer reg.Close()
	var repos []registry.Ref
	for i := 0; i < SearchBudget+7; i++ {
		path := fmt.Sprintf("team/app%03d", i)
		if i%50 == 0 {
			reg.Push(path, "latest", false, one)
		}
		repos = append(repos, mustRepo(t, reg, path))
	}
	b := New(Options{})
	res, err := b.Search(context.Background(), repos, "latest", nil)
	if err != nil || res.Asked != SearchBudget || res.NotAsked != 7 || res.OverBudget != 7 || len(res.Hits()) != 4 {
		t.Fatalf("asked %d, not asked %d, over %d, hits %d, %v", res.Asked, res.NotAsked, res.OverBudget, len(res.Hits()), err)
	}
	if reg.Count() != SearchBudget {
		t.Errorf("%d requests", reg.Count())
	}
}

// A quota refusal on the fourth repository stops the job and keeps the
// first three answers; cancellation stops it before the next request.
func TestSearchQuotaAndCancel(t *testing.T) {
	reg := fakeregistry.New()
	defer reg.Close()
	var repos []registry.Ref
	for i := 0; i < 8; i++ {
		path := fmt.Sprintf("team/app%d", i)
		reg.Push(path, "latest", false, one)
		repos = append(repos, mustRepo(t, reg, path))
	}
	reg.SetQuota(4)
	res, err := New(Options{}).Search(context.Background(), repos, "latest", nil)
	if err != nil || !res.Quota || res.Reset.IsZero() || len(res.Hits()) != 3 || res.Asked != 4 || res.NotAsked != 4 {
		t.Fatalf("quota: %+v %v", res, err)
	}
	if registry.KindOf(res.Answers[3].Err) != registry.KindQuota || reg.Count() != 4 {
		t.Errorf("the fourth answer %+v, %d requests", res.Answers[3], reg.Count())
	}

	reg.SetQuota(0)
	reg.Reset()
	ctx, cancel := context.WithCancel(context.Background())
	res, err = New(Options{}).Search(ctx, repos, "latest", func(done, _ int, _ Answer) {
		if done == 2 {
			cancel()
		}
	})
	if err != nil || !res.Cancelled || len(res.Hits()) != 2 || res.NotAsked != 6 {
		t.Fatalf("cancel: %+v %v", res, err)
	}
	if reg.Count() != 2 {
		t.Errorf("%d requests after cancelling at 2", reg.Count())
	}
}

// --no-registry and a tag outside the grammar: refused with zero requests.
func TestSearchRefusesBeforeAnyRequest(t *testing.T) {
	reg := fakeregistry.New()
	defer reg.Close()
	reg.Push("acme/api", "latest", false, one)
	repos := []registry.Ref{mustRepo(t, reg, "acme/api")}

	off := New(Options{Client: registry.New(registry.Options{Disabled: true})})
	if _, err := off.Search(context.Background(), repos, "latest", nil); !errors.Is(err, ErrDisabled) {
		t.Errorf("--no-registry: %v", err)
	}
	b := New(Options{})
	for _, bad := range []string{"", "la test", "../x", "-latest", ".x", "a/b", "latest?n=1", "x\x1b[31m", strings.Repeat("a", 129), "*", "la*"} {
		if _, err := b.Search(context.Background(), repos, bad, nil); !errors.Is(err, ErrInvalidTag) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if reg.Count() != 0 || b.Requests() != 0 || off.Requests() != 0 {
		t.Fatalf("%d requests reached the registry", reg.Count())
	}
}

// Discovery refuses the two vendors before a credential is read or a
// request sent.
func TestCatalogRefusedForVendors(t *testing.T) {
	b := New(Options{})
	for _, host := range []string{"docker.io", "ghcr.io"} {
		r, _ := registry.ParseRegistry(host)
		if _, err := b.Catalog(context.Background(), r, ""); registry.KindOf(err) != registry.KindRefused {
			t.Errorf("%s: %v", host, err)
		}
	}
	if b.Requests() != 0 {
		t.Fatalf("%d requests", b.Requests())
	}
}

// A shared digest: the sibling is found. Tags already described cost no
// request; the rest cost one HEAD each, in text order.
func TestSiblingsFindsASharedDigest(t *testing.T) {
	reg := fakeregistry.New()
	defer reg.Close()
	p := reg.Push("acme/api", "3.28.3", false, one)
	reg.AliasTags("acme/api", "3.28.3", "stable", "3")
	reg.Push("acme/api", "3.28.2", false, fakeregistry.Image{OS: "linux", Arch: "arm64"})
	reg.Push("acme/api", "edge", false, fakeregistry.Image{OS: "linux", Arch: "386"})
	repo := mustRepo(t, reg, "acme/api")
	b := New(Options{})
	// edge and 3 are already described this session.
	for _, tag := range []string{"edge", "3"} {
		if _, err := b.Describe(context.Background(), repo, tag); err != nil {
			t.Fatal(err)
		}
	}
	reg.Reset()
	s := b.Siblings(context.Background(), repo, "3.28.3", p.Digest)
	if s.Err != nil || !reflect.DeepEqual(s.Tags, []string{"3", "stable"}) || !s.Complete() {
		t.Fatalf("siblings %+v", s)
	}
	if s.Listed != 4 || s.Kept != 2 || s.Asked != 2 || s.NotChecked != 0 || s.More {
		t.Errorf("account %+v", s)
	}
	if got, want := paths(reg, "HEAD", "/manifests/"), []string{"/v2/acme/api/manifests/3.28.2", "/v2/acme/api/manifests/stable"}; !reflect.DeepEqual(got, want) {
		t.Errorf("HEAD requests %v, want %v", got, want)
	}
	if n := len(paths(reg, "GET", "/tags/list")); n != 1 || reg.Count() != 3 {
		t.Errorf("%d tag lists, %d requests", n, reg.Count())
	}

	// A kept description that is no longer fresh is not trusted: the tag
	// may have moved onto this digest since. It is asked again.
	defer func(d time.Duration) { siblingFresh = d }(siblingFresh)
	siblingFresh = -1
	reg.Reset()
	s = b.Siblings(context.Background(), repo, "3.28.3", p.Digest)
	if s.Kept != 0 || s.Asked != 4 || !reflect.DeepEqual(s.Tags, []string{"3", "stable"}) || len(paths(reg, "HEAD", "/manifests/")) != 4 {
		t.Fatalf("stale descriptions: %+v", s)
	}
	siblingFresh = 10 * time.Minute

	// No sibling: said as none within what was checked.
	s = b.Siblings(context.Background(), repo, "3.28.2", "sha256:"+strings.Repeat("0", 64))
	if len(s.Tags) != 0 || !s.Complete() {
		t.Errorf("no sibling: %+v", s)
	}
}

// More tags than the budget reads: the rest are counted as not checked,
// never taken for "none".
func TestSiblingsStopsAtItsBudget(t *testing.T) {
	reg := fakeregistry.New()
	defer reg.Close()
	p := reg.Push("acme/api", "t000", false, one)
	// 40 other tags; the sibling is the last in text order, past the budget.
	for i := 1; i < 40; i++ {
		reg.Push("acme/api", fmt.Sprintf("t%03d", i), false, fakeregistry.Image{OS: "linux", Arch: fmt.Sprintf("a%d", i)})
	}
	reg.AliasTags("acme/api", "t000", "zz-also")
	repo := mustRepo(t, reg, "acme/api")
	b := New(Options{})
	s := b.Siblings(context.Background(), repo, "t000", p.Digest)
	if s.Err != nil || s.Asked != SiblingBudget || s.NotChecked != 40-SiblingBudget || s.Complete() || len(s.Tags) != 0 {
		t.Fatalf("budget: %+v", s)
	}
	if n := len(paths(reg, "HEAD", "/manifests/")); n != SiblingBudget {
		t.Errorf("%d HEAD requests", n)
	}

	// A repository longer than one page says so.
	var more []string
	for i := 0; i < 120; i++ {
		more = append(more, fmt.Sprintf("u%03d", i))
	}
	reg.AliasTags("acme/api", "t001", more...)
	if s = b.Siblings(context.Background(), repo, "t000", p.Digest); !s.More || s.Complete() {
		t.Errorf("a longer list: %+v", s)
	}

	// The tag list refused: nothing was checked, and that is an error —
	// not an empty list.
	reg.Conceal("acme/api")
	if s = b.Siblings(context.Background(), repo, "t000", p.Digest); s.Err == nil || s.Complete() {
		t.Errorf("a refused list: %+v", s)
	}
}

// The delete is bound to the digest that was confirmed: a moved tag, a
// missing one, or a changed credential source sends no DELETE.
func TestDeleteTagIsBoundToTheConfirmedDigest(t *testing.T) {
	ctx := context.Background()
	reg := fakeregistry.New()
	defer reg.Close()
	reg.SetDeleteAllowed(true)
	p := reg.Push("acme/api", "3.28.3", false, one)
	reg.AliasTags("acme/api", "3.28.3", "stable")
	reg.Push("acme/web", "3.28.3", false, one) // the same digest, another repository
	repo := mustRepo(t, reg, "acme/api")
	b := New(Options{})
	for _, tag := range []string{"3.28.3", "stable"} {
		if _, err := b.Describe(ctx, repo, tag); err != nil {
			t.Fatal(err)
		}
	}
	deletes := func() []string { return paths(reg, "DELETE", "") }

	// The tag moved since the confirmation.
	moved := reg.Push("acme/api", "3.28.3", false, fakeregistry.Image{OS: "linux", Arch: "arm64"})
	err := b.DeleteTag(ctx, repo, "3.28.3", p.Digest, "", nil)
	var de *DeleteError
	if !errors.As(err, &de) || !de.Moved || de.Now != moved.Digest || de.Stage != StageBefore || len(deletes()) != 0 {
		t.Fatalf("moved: %v, deletes %v", err, deletes())
	}
	// Gone.
	reg.Delete("acme/api", "3.28.3")
	if err = b.DeleteTag(ctx, repo, "3.28.3", p.Digest, "", nil); !errors.As(err, &de) || !de.Gone || len(deletes()) != 0 {
		t.Fatalf("gone: %v", err)
	}
	// The credential source is not the one confirmed.
	reg.AliasTags("acme/api", "stable", "3.28.3")
	if err = b.DeleteTag(ctx, repo, "3.28.3", p.Digest, "auths", nil); !errors.As(err, &de) || !de.SourceChanged || len(deletes()) != 0 {
		t.Fatalf("source: %v", err)
	}
	// Not a digest, not a tag.
	for _, bad := range [][2]string{{"3.28.3", "3.28.3"}, {"../x", p.Digest}, {"3.28.3", ""}} {
		if err = b.DeleteTag(ctx, repo, bad[0], bad[1], "", nil); err == nil || len(deletes()) != 0 {
			t.Fatalf("%v: %v", bad, err)
		}
	}

	// Still the digest: exactly one DELETE, of that digest, in that
	// repository; the kept descriptions of its tags are dropped.
	var stages []string
	if err = b.DeleteTag(ctx, repo, "3.28.3", p.Digest, "", func(s string) { stages = append(stages, s) }); err != nil {
		t.Fatal(err)
	}
	if got := deletes(); !reflect.DeepEqual(got, []string{"/v2/acme/api/manifests/" + p.Digest}) {
		t.Fatalf("deletes: %v", got)
	}
	if !reflect.DeepEqual(stages, []string{"credential", "resolve", "delete"}) {
		t.Errorf("stages %v", stages)
	}
	for _, tag := range []string{"3.28.3", "stable"} {
		if _, kept := b.Described(repo, tag); kept {
			t.Errorf("%s is still described", tag)
		}
	}
	if dg, ok := reg.TagDigest("acme/web", "3.28.3"); !ok || dg != p.Digest {
		t.Errorf("the other repository: %q %v", dg, ok)
	}
}

// The vendors and --no-registry: no credential is read, nothing is sent.
func TestDeleteTagRefusals(t *testing.T) {
	ctx := context.Background()
	digest := "sha256:" + strings.Repeat("c", 64)
	b := New(Options{})
	for name, want := range map[string]string{"alpine": registry.DeleteRefusedDockerHub, "ghcr.io/acme/api": registry.DeleteRefusedGHCR} {
		repo, _ := registry.ParseRepository(name)
		err := b.DeleteTag(ctx, repo, "latest", digest, "", func(string) { t.Errorf("%s: a stage ran", name) })
		var de *DeleteError
		if !errors.As(err, &de) || de.Stage != StageBefore || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if b.Requests() != 0 {
		t.Fatalf("%d requests", b.Requests())
	}
	reg := fakeregistry.New()
	defer reg.Close()
	off := New(Options{Client: registry.New(registry.Options{Disabled: true})})
	if err := off.DeleteTag(ctx, mustRepo(t, reg, "acme/api"), "latest", digest, "", nil); !errors.Is(err, ErrDisabled) || reg.Count() != 0 {
		t.Errorf("--no-registry: %v", err)
	}
}

// A 405, and a credential that may not delete: the registry's answer is
// kept, and the tag stays.
func TestDeleteTagRegistryAnswers(t *testing.T) {
	ctx := context.Background()
	reg := fakeregistry.New()
	defer reg.Close()
	p := reg.Push("acme/api", "1", false, one)
	repo := mustRepo(t, reg, "acme/api")
	b := New(Options{})
	err := b.DeleteTag(ctx, repo, "1", p.Digest, "", nil)
	var de *DeleteError
	if !errors.As(err, &de) || de.Stage != StageSent || registry.KindOf(err) != registry.KindUnsupported {
		t.Fatalf("405: %v", err)
	}

	dir := t.TempDir()
	cfg := fmt.Sprintf(`{"auths":{%q:{"auth":%q}}}`, reg.Host(), base64.StdEncoding.EncodeToString([]byte("op:pw")))
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	reg.SetAuth(fakeregistry.Bearer, "op", "pw")
	reg.SetRealmOnRegistryHost(true)
	reg.SetDeleteAllowed(true)
	reg.SetDeleteGranted(false)
	withCred := New(Options{ConfigDir: dir})
	err = withCred.DeleteTag(ctx, repo, "1", p.Digest, "auths", nil)
	if registry.KindOf(err) != registry.KindUnauthorized || !strings.Contains(err.Error(), registry.DeleteCredentialLimit) || strings.Contains(err.Error(), "pw") {
		t.Fatalf("401: %v", err)
	}
	if _, ok := reg.TagDigest("acme/api", "1"); !ok {
		t.Fatal("the tag is gone")
	}
}
