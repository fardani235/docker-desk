package repository

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/registry"
)

// The cross-repository search and the deletion of one remote tag
// (docs/DECISIONS.md, round thirty-three, RD5–RD16). A tag name is not an
// identity: latest exists in many repositories at once, so everything here
// carries the repository with the tag, from the search set to the DELETE.

const (
	// SearchBudget is how many repositories one search asks. A larger set
	// is cut there, and the job says how many were not asked.
	SearchBudget = 200
	// SiblingBudget is how many manifest HEAD requests the sibling check
	// sends before it says the rest were not checked.
	SiblingBudget = 25
	// CatalogPages is how many catalogue pages one discovery may read.
	CatalogPages = 3
)

// siblingFresh is how old a kept description may be and still be compared
// at no cost by the sibling check. A tag can move after it was described;
// an older answer is asked again, within the budget, rather than trusted to
// say that a tag does not share the digest about to be deleted.
var siblingFresh = 10 * time.Minute

// Set is the repositories a search asks, each named once.
type Set struct {
	// Repos are in the order asked: the browsed repository, the
	// repositories of local images by name, then the operator's own.
	Repos []registry.Ref
	// Browsed, Local and Added count where each came from.
	Browsed, Local, Added int
	// Invalid are the operator's names that are not repositories. They
	// are the operator's own text, and are not asked.
	Invalid []string
}

// BuildSet builds the search set: browsed (the repository the browser
// shows, or ""), the repositories of the local images, and the names the
// operator added. Every name goes through registry.ParseRepository and is
// kept once, by its canonical name: acme/api and docker.io/acme/api:1 are
// one repository.
func BuildSet(browsed string, images []engine.Image, added []string) Set {
	var s Set
	seen := map[string]bool{}
	add := func(name string) (bool, error) {
		r, err := registry.ParseRepository(name)
		if err != nil {
			return false, err
		}
		if seen[r.Name] {
			return false, nil
		}
		seen[r.Name] = true
		s.Repos = append(s.Repos, r)
		return true, nil
	}
	if browsed != "" {
		if ok, _ := add(browsed); ok {
			s.Browsed++
		}
	}
	var local []string
	for _, img := range images {
		for _, ref := range append(append([]string(nil), img.RepoTags...), img.RepoDigests...) {
			// A daemon's own name: one that is not a repository
			// (<none>:<none>) is not the operator's mistake.
			if r, err := registry.ParseRepository(ref); err == nil {
				local = append(local, r.Name)
			}
		}
	}
	sort.Strings(local)
	for _, name := range local {
		if ok, _ := add(name); ok {
			s.Local++
		}
	}
	for _, name := range added {
		ok, err := add(name)
		switch {
		case err != nil:
			s.Invalid = append(s.Invalid, name)
		case ok:
			s.Added++
		}
	}
	return s
}

// Answer is what one repository said to a search.
type Answer struct {
	Repo registry.Ref
	// Found: the repository's first page of tags lists the tag.
	Found bool
	// More: the tag is not on the page that was read, and the repository
	// lists more tags than that page. Whether it has the tag is not known:
	// a search sends one request a repository.
	More bool
	// Err is why the repository gave no list: its 401, a 404, a failure.
	// It is that repository's answer, not the search's.
	Err error
}

// SearchResult is how a search ended. What was read is kept in every case.
type SearchResult struct {
	// Answers are in the order asked.
	Answers []Answer
	// Asked repositories got a request; NotAsked did not — past the
	// budget, after a quota refusal, or after a cancel.
	Asked, NotAsked int
	// OverBudget is how many of NotAsked lie past SearchBudget.
	OverBudget int
	// Quota: the registry refused for quota and the search stopped there.
	Quota bool
	Reset time.Time
	// Cancelled: the operator stopped it.
	Cancelled bool
}

// Hits are the answers that found the tag.
func (r SearchResult) Hits() []Answer {
	var out []Answer
	for _, a := range r.Answers {
		if a.Found {
			out = append(out, a)
		}
	}
	return out
}

// ErrInvalidTag refuses a search for something that is not a tag.
var ErrInvalidTag = errors.New("not a tag: a tag is letters, digits, _ . and -, at most 128, and does not start with . or -")

// ErrDisabled refuses a registry request under --no-registry.
var ErrDisabled = errors.New("registry access is switched off (--no-registry)")

// Search asks each repository of repos, one after another, whether it
// lists tag — exactly, never as a pattern: one tags/list request a
// repository, and no manifest. It is shaped like BuildTimes: one credential
// resolution a repository, each called after every answer, a quota refusal
// stops it, cancellation stops it before the next request, and what was
// read is kept either way. A 401, or any other failure, is that
// repository's answer and the search goes on. It sends reads only.
//
// A tag outside the grammar, and --no-registry, are refused before any
// request.
func (b *Browser) Search(ctx context.Context, repos []registry.Ref, tag string, each func(done, total int, a Answer)) (SearchResult, error) {
	var res SearchResult
	if b.Disabled() {
		return res, ErrDisabled
	}
	if !registry.ValidTag(tag) {
		return res, ErrInvalidTag
	}
	total := len(repos)
	if total > SearchBudget {
		res.OverBudget = total - SearchBudget
		total = SearchBudget
	}
	stop := func(i int) SearchResult {
		res.NotAsked = len(repos) - i
		return res
	}
	for i := 0; i < total; i++ {
		if ctx.Err() != nil {
			res.Cancelled = true
			return stop(i), nil
		}
		repo := repos[i]
		a := Answer{Repo: repo}
		cred, err := b.Credential(ctx, repo)
		var page registry.TagPage
		if err == nil {
			page, err = b.o.Client.ListTags(ctx, repo, cred, "")
			res.Asked++
		}
		if ctx.Err() != nil {
			// The answer in flight is not one: the operator stopped it.
			res.Cancelled = true
			return stop(i + 1), nil
		}
		switch {
		case err != nil:
			a.Err = err
		case contains(page.Tags, tag):
			a.Found = true
		default:
			a.More = page.Next != "" || page.LinkRefused
		}
		res.Answers = append(res.Answers, a)
		if each != nil {
			each(i+1, total, a)
		}
		var re *registry.Error
		if errors.As(err, &re) && re.Kind == registry.KindQuota {
			res.Quota, res.Reset = true, re.Reset
			return stop(i + 1), nil
		}
	}
	return stop(total), nil
}

// Catalog asks a registry for one page of its catalogue, as discovery.
func (b *Browser) Catalog(ctx context.Context, reg registry.Ref, cursor string) (registry.CatalogPage, error) {
	if why := registry.CatalogRefusal(reg); why != "" {
		// Before the credential is even read: nothing is asked of a helper
		// for a request that is not sent.
		return registry.CatalogPage{}, &registry.Error{Kind: registry.KindRefused, Host: reg.Host, Reason: why}
	}
	if b.Disabled() {
		return registry.CatalogPage{}, ErrDisabled
	}
	cred, err := b.Credential(ctx, reg)
	if err != nil {
		return registry.CatalogPage{}, err
	}
	return b.o.Client.ListCatalog(ctx, reg, cred, cursor)
}

// Siblings is what the sibling check found: the other tags of one
// repository that name the same digest, and how much of the repository it
// looked at.
type Siblings struct {
	// Tags name the same digest, in text order.
	Tags []string
	// Listed is how many other tags the page that was read holds.
	Listed int
	// Kept were compared from descriptions this session already held, at
	// no request; Asked is how many manifest HEAD requests were sent.
	Kept, Asked int
	// NotChecked tags of the page were not compared: the budget was
	// spent, or the registry gave no digest for them.
	NotChecked int
	// More: the registry lists more tags than the one page read.
	More bool
	// Err is why nothing was checked at all: the tag list was not read.
	Err error
}

// Complete reports whether every other tag of the repository was compared.
func (s Siblings) Complete() bool { return s.Err == nil && s.NotChecked == 0 && !s.More }

// Siblings names every other tag of repo that names digest, within a bound:
// one tags/list page; tags whose description this session already holds,
// and read no longer ago than siblingFresh, are compared at no cost; then
// one manifest HEAD a remaining tag, in text order, until SiblingBudget
// requests are spent. What it could not compare
// it counts: it never says that no other tag shares the digest when it did
// not look at all of them.
func (b *Browser) Siblings(ctx context.Context, repo registry.Ref, tag, digest string) Siblings {
	var s Siblings
	cred, err := b.Credential(ctx, repo)
	if err != nil {
		s.Err = err
		return s
	}
	page, err := b.o.Client.ListTags(ctx, repo, cred, "")
	if err != nil {
		s.Err = err
		return s
	}
	s.More = page.Next != "" || page.LinkRefused
	others := make([]string, 0, len(page.Tags))
	for _, t := range page.Tags {
		if t != tag {
			others = append(others, t)
		}
	}
	Sort(others)
	s.Listed = len(others)
	stopped := false
	for _, t := range others {
		if d, kept := b.Described(repo, t); kept && time.Since(d.At) <= siblingFresh {
			s.Kept++
			if d.Digest == digest {
				s.Tags = append(s.Tags, t)
			}
			continue
		}
		if stopped || s.Asked >= SiblingBudget || ctx.Err() != nil {
			s.NotChecked++
			continue
		}
		s.Asked++
		dg, err := b.o.Client.HeadDigest(ctx, repo, cred, t)
		switch {
		case err == nil && dg == digest:
			s.Tags = append(s.Tags, t)
		case err == nil:
		default:
			// No digest for this name: it was not compared.
			s.NotChecked++
			if registry.KindOf(err) == registry.KindQuota {
				stopped = true
			}
		}
	}
	return s
}

// Drop forgets what is kept about one tag.
func (b *Browser) Drop(repo registry.Ref, tag string) {
	b.mu.Lock()
	delete(b.descs, Key(repo, tag))
	delete(b.times, Key(repo, tag))
	b.mu.Unlock()
}

// SourceOf is where a resolved credential came from, or "" when there is
// none to send.
func SourceOf(c registry.Credential) string {
	if !c.Present() {
		return ""
	}
	return c.Source
}

// DeleteStage is how far a delete got.
type DeleteStage int

const (
	// StageBefore: refused or failed before the DELETE; nothing was sent
	// that changes the registry.
	StageBefore DeleteStage = iota
	// StageSent: a DELETE left for the registry and was not answered 202.
	StageSent
)

// DeleteError is why a tag was not deleted.
type DeleteError struct {
	Stage DeleteStage
	// Moved: the tag names another digest (Now) than the one confirmed.
	Moved bool
	Now   string
	// Gone: the registry no longer has the tag.
	Gone bool
	// SourceChanged: the credential now comes from another place (NowSource)
	// than the one the confirmation named.
	SourceChanged bool
	NowSource     string
	// Err is the registry's or the resolver's own failure.
	Err error
}

func (e *DeleteError) Error() string {
	switch {
	case e.Moved:
		return "the tag moved: it now names " + e.Now
	case e.Gone:
		return "the registry no longer has the tag"
	case e.SourceChanged:
		return "the credential source changed since the confirmation"
	case e.Err != nil:
		return e.Err.Error()
	}
	return "the tag was not deleted"
}

func (e *DeleteError) Unwrap() error { return e.Err }

// DeleteTag deletes the manifest that repo:tag names, when it is still
// digest — the one the confirmation showed.
//
// In order, and stopping at the first that fails with nothing sent: the
// refusals (--no-registry, Docker Hub, GHCR); the credential, resolved
// afresh, which must come from the source that was confirmed; the tag,
// resolved again with one manifest request, which must still name digest;
// then the one DELETE /v2/<path>/manifests/<digest>. On 202 everything
// kept about the tags of repo that named digest is dropped. stage, when
// set, is told what is about to happen.
func (b *Browser) DeleteTag(ctx context.Context, repo registry.Ref, tag, digest, source string, stage func(string)) error {
	say := func(s string) {
		if stage != nil {
			stage(s)
		}
	}
	before := func(err error) error { return &DeleteError{Stage: StageBefore, Err: err} }
	if b.Disabled() {
		return before(ErrDisabled)
	}
	if why := registry.DeleteRefusal(repo); why != "" {
		return before(&registry.Error{Kind: registry.KindRefused, Host: repo.Host, Reason: why})
	}
	if !registry.ValidTag(tag) || !registry.ValidDigest(digest) {
		return before(errors.New("internal error: a delete without a tag and the digest it was confirmed for"))
	}
	say("credential")
	cred, err := b.Credential(ctx, repo)
	if err != nil {
		return before(err)
	}
	if now := SourceOf(cred); now != source {
		return &DeleteError{Stage: StageBefore, SourceChanged: true, NowSource: now}
	}
	say("resolve")
	d, err := b.o.Client.Describe(ctx, repo.WithTag(tag), cred)
	switch {
	case err != nil && registry.KindOf(err) == registry.KindNotFound:
		return &DeleteError{Stage: StageBefore, Gone: true, Err: err}
	case err != nil:
		return before(err)
	case d.Digest != digest:
		return &DeleteError{Stage: StageBefore, Moved: true, Now: d.Digest}
	}
	if err := ctx.Err(); err != nil {
		return before(err)
	}
	say("delete")
	if err := b.o.Client.DeleteManifest(ctx, repo, cred, digest); err != nil {
		// The request left (the refusals that send nothing were made
		// above): the registry's answer, or the lack of one, says what
		// happened, and the error's own words say what is not known.
		return &DeleteError{Stage: StageSent, Err: err}
	}
	prefix := repo.Host + "/" + repo.Path + ":"
	b.mu.Lock()
	for k, kept := range b.descs {
		if len(k) > len(prefix) && k[:len(prefix)] == prefix && (kept.Digest == digest || k == Key(repo, tag)) {
			delete(b.descs, k)
			delete(b.times, k)
		}
	}
	delete(b.times, Key(repo, tag))
	b.mu.Unlock()
	return nil
}

// Hit is one search result: a tag in a repository. The repository is part
// of what it is — the same tag in another repository is another Hit.
type Hit struct {
	Repo registry.Ref
	Tag  string
}

// Reference is the result as it is shown: repository:tag.
func (h Hit) Reference() string { return h.Repo.Repository() + ":" + h.Tag }

// Join joins the result with the local images, through JoinLocal, for its
// own repository: an image of another repository that happens to record
// the same digest is not "here" for this one.
func (h Hit) Join(digest string, images []engine.Image) Join {
	return JoinLocal(h.Repo, h.Tag, digest, images)
}
