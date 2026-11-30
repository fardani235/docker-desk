package plan

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/fardani235/docker-desk/internal/escape"
	"github.com/fardani235/docker-desk/internal/jobs"
	"github.com/fardani235/docker-desk/internal/registry"
	"github.com/fardani235/docker-desk/internal/repository"
)

// The one plan that changes a registry: deleting the manifest one remote
// tag names (docs/DECISIONS.md, round thirty-three, RD9–RD16). It is not a
// request to a daemon, so Execute refuses it; ExecuteRemoteDelete runs it.

// Lines a remote delete's job ends with: what is and is not known.
const (
	// RemoteDeleteAccepted is said on 202 — acceptance, not collection.
	RemoteDeleteAccepted = "layers remain in the registry until it collects garbage; the desk does not know when, or whether, that happens"
	// RemoteDeleteNothingLocal is said every time.
	RemoteDeleteNothingLocal = "nothing on this daemon was changed: local images and their tags are as they were"
	// RemoteDeleteUndo is the confirmation's sentence on reversal.
	RemoteDeleteUndo = "This cannot be undone from this desk: the registry keeps no tag to restore, and only a push of the same build could bring it back."
)

// RemoteDeleteSpec is what a remote delete was confirmed on.
type RemoteDeleteSpec struct {
	// Repo is the repository, exactly as registry.ParseRepository gives
	// it: the host the request goes to and the key its credential is filed
	// under are derived from the name, never set apart from it.
	Repo registry.Ref
	Tag  string
	// Digest is what Tag named when the confirmation was built. It is what
	// is deleted, and what the tag must still name when the job starts.
	Digest string
	// CredSource names where the credential came from; "" for none.
	CredSource string
	// Siblings is what the bounded sibling check found.
	Siblings repository.Siblings
}

// Reference is the row as it is shown and as it must be typed:
// repository:tag.
func (s RemoteDeleteSpec) Reference() string { return s.Repo.Repository() + ":" + s.Tag }

// Path is the request path: /v2/<path>/manifests/<digest>.
func (s RemoteDeleteSpec) Path() string { return "/v2/" + s.Repo.Path + "/manifests/" + s.Digest }

// checkRemoteRef refuses a reference that is not exactly what its name
// normalises to. A Ref built by hand could pair one registry's host with
// another's credential key; this is where that is impossible.
func checkRemoteRef(r registry.Ref) error {
	if r.Name == "" || r.Tag != "" {
		return errors.New("not a repository")
	}
	want, err := registry.ParseRepository(r.Name)
	if err != nil || want != r {
		return errors.New("the repository is not in its normalised form")
	}
	if !registry.ValidPath(r.Path) {
		return errors.New("not a repository path")
	}
	return nil
}

// RemoteDelete plans deleting the manifest that spec.Repo:spec.Tag names.
// The typed word is the full repository:tag, so latest in three
// repositories is three different words; the digest is the pin. Docker Hub
// and GHCR are refused here, by name, with nothing sent.
func RemoteDelete(spec RemoteDeleteSpec) (Plan, error) {
	if why := registry.DeleteRefusal(spec.Repo); why != "" {
		return Plan{}, na("%s. Nothing was sent.", why)
	}
	if err := checkRemoteRef(spec.Repo); err != nil {
		return Plan{}, na("that row does not name a repository (%v); nothing was sent", err)
	}
	if !registry.ValidTag(spec.Tag) {
		return Plan{}, na("that row does not name a tag; nothing was sent")
	}
	if !registry.ValidDigest(spec.Digest) {
		return Plan{}, na("the digest %s names is not known; nothing was sent", text(spec.Reference()))
	}
	ref := text(spec.Reference())
	repo := text(spec.Repo.Repository())
	tag := text(spec.Tag)
	sp := spec
	p := Plan{
		Title:        "Delete remote tag",
		JobTitle:     "delete remote tag",
		JobTarget:    ref,
		Target:       Target{Kind: "tag", Name: ref},
		Registry:     spec.Repo.Host,
		CredSource:   spec.CredSource,
		Steps:        []Step{{Op: OpDeleteRemoteTag, Kind: "tag", ID: spec.Path(), Name: ref, Detail: shortDigest(spec.Digest), Pin: spec.Digest, IDFrom: -1}},
		Tier:         TierTyped,
		Word:         spec.Reference(),
		RemoteDelete: &sp,
		Effects: []string{
			fmt.Sprintf("Deletes that manifest from the repository %s on %s: one request, DELETE %s, with the scope repository:%s:pull,delete.",
				repo, text(spec.Repo.Host), text(spec.Path()), text(spec.Repo.Path)),
			fmt.Sprintf("Every tag of %s that names that digest stops resolving, not only %s: the registry deletes the manifest, and a tag is a name for it.", repo, tag),
			"The registry answers 202 Accepted when it takes the removal. Layers remain until the registry collects garbage, which the desk cannot ask for or see.",
			RemoteDeleteUndo,
			fmt.Sprintf("Immediately before the request, %s is resolved again and the credential is read again; if the tag names another digest, or the credential comes from another source, nothing is sent.", ref),
			"Only that repository is touched. Nothing on any daemon changes: local images and their tags stay.",
		},
	}
	p.Effects = append(p.Effects, siblingLines(spec)...)
	p.Warnings = append(p.Warnings, siblingWarnings(spec)...)
	if spec.CredSource == "" {
		p.Warnings = append(p.Warnings, fmt.Sprintf("No credential for %s was found in the Docker configuration: the delete is sent without one, and the registry may refuse it.", text(spec.Repo.Domain)))
	}
	return p, nil
}

// siblingLines says, as an effect, what the check found when it found no
// other tag — always within what it looked at.
func siblingLines(spec RemoteDeleteSpec) []string {
	s := spec.Siblings
	if s.Err != nil || len(s.Tags) > 0 {
		return nil
	}
	checked := s.Kept + s.Asked - failedHeads(s)
	if s.Complete() {
		if s.Listed == 0 {
			return []string{fmt.Sprintf("%s is the only tag the repository lists, so the only one on that digest.", text(spec.Tag))}
		}
		return []string{fmt.Sprintf("%s is the only tag on that digest, within the %s that were checked (%d from what this session already read, %d asked now).",
			text(spec.Tag), plural(checked, "other tag", "other tags"), s.Kept, s.Asked)}
	}
	return []string{fmt.Sprintf("No other tag on that digest was found among the %s that were checked — which is not all of them (see below).", plural(checked, "other tag", "other tags"))}
}

// failedHeads is how many of the HEAD requests gave no digest: they are
// counted in NotChecked, and are not "checked".
func failedHeads(s repository.Siblings) int {
	unasked := s.Listed - s.Kept - s.Asked
	if unasked < 0 {
		unasked = 0
	}
	if f := s.NotChecked - unasked; f > 0 {
		return f
	}
	return 0
}

// siblingWarnings says what else goes, and what was not looked at.
func siblingWarnings(spec RemoteDeleteSpec) []string {
	s := spec.Siblings
	tag := text(spec.Tag)
	var out []string
	if s.Err != nil {
		return []string{fmt.Sprintf("The repository's other tags could not be checked (%s): any of them that names this digest stops resolving too.", escape.Name(remoteErrText(s.Err)))}
	}
	switch n := len(s.Tags); {
	case n == 1:
		out = append(out, fmt.Sprintf("Deleting %s also removes %s from the registry: it names the same digest.", tag, text(s.Tags[0])))
	case n > 1:
		out = append(out, fmt.Sprintf("Deleting %s also removes %d other tags from the registry — %s: they name the same digest.", tag, n, textList(s.Tags, ", ")))
	}
	var gaps []string
	if s.NotChecked > 0 {
		gaps = append(gaps, fmt.Sprintf("%s of this repository %s not checked (the check sends at most %d requests)",
			plural(s.NotChecked, "other tag", "other tags"), wasWere(s.NotChecked), repository.SiblingBudget))
	}
	if s.More {
		gaps = append(gaps, "the registry lists more tags than the one page that was read")
	}
	if len(gaps) > 0 {
		out = append(out, upperFirst(strings.Join(gaps, ", and "))+": any of them that names this digest stops resolving too.")
	}
	return out
}

func wasWere(n int) string {
	if n == 1 {
		return "was"
	}
	return "were"
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func shortDigest(d string) string {
	if len(d) > 7+12 {
		return d[:7+12]
	}
	return d
}

// remoteErrText is a registry error in the desk's own words. A
// registry.Error's reason is composed by the client and holds no credential
// and nothing a registry wrote; anything else is escaped by the caller.
func remoteErrText(err error) string {
	var re *registry.Error
	if errors.As(err, &re) {
		if re.Host != "" {
			return re.Host + ": " + re.Reason
		}
		return re.Reason
	}
	return err.Error()
}

// hasRemoteDeleteStep reports whether any step deletes a remote tag.
func hasRemoteDeleteStep(p Plan) bool {
	for _, st := range p.Steps {
		if st.Op == OpDeleteRemoteTag {
			return true
		}
	}
	return false
}

// checkRemoteDeletePlan refuses a plan that is not exactly what
// RemoteDelete builds: everything that will be sent is validated again,
// here, where the request is made.
func checkRemoteDeletePlan(p Plan) (*RemoteDeleteSpec, error) {
	bad := func(what string) (*RemoteDeleteSpec, error) {
		return nil, errors.New("internal error: " + what + "; nothing was sent")
	}
	s := p.RemoteDelete
	switch {
	case s == nil:
		return bad("not a remote delete")
	case !p.Runnable():
		return bad("tried to execute a remote delete that is not runnable")
	case len(p.Steps) != 1 || p.Steps[0].Op != OpDeleteRemoteTag:
		return bad("a remote delete has exactly one step")
	case checkRemoteRef(s.Repo) != nil:
		return bad("a remote delete whose repository is not normalised")
	case registry.DeleteRefusal(s.Repo) != "":
		return bad("a remote delete on a registry the desk does not delete from")
	case !registry.ValidTag(s.Tag) || !registry.ValidDigest(s.Digest):
		return bad("a remote delete without the tag and the digest it was confirmed for")
	case p.Steps[0].Pin != s.Digest || p.Steps[0].ID != s.Path():
		return bad("a remote delete whose step does not name what was confirmed")
	case p.Tier != TierTyped || p.Word != s.Reference():
		return bad("a remote delete that was not confirmed by its full reference")
	case p.CredSource != s.CredSource || p.Registry != s.Repo.Host:
		return bad("a remote delete whose registry or credential source is not the one shown")
	}
	return s, nil
}

// TagDeleter is the registry side of a remote delete; repository.Browser
// is the one implementation.
type TagDeleter interface {
	Disabled() bool
	DeleteTag(ctx context.Context, repo registry.Ref, tag, digest, source string, stage func(string)) error
}

// RemoteDeleteEnv is where a remote delete runs.
type RemoteDeleteEnv struct {
	// ReadOnly: the desk was started with --read-only. The delete is
	// refused before a credential is read.
	ReadOnly bool
	Registry TagDeleter
}

// ErrRemoteReadOnly refuses a remote delete in read-only mode.
var ErrRemoteReadOnly = errors.New("read-only mode: deleting a remote tag is disabled; nothing was sent to the registry")

// ExecuteRemoteDelete runs a remote delete: the refusals first, then the
// credential and the tag resolved again, then the one DELETE. Only the
// registry's 202 is taken to mean the manifest's removal was accepted, and
// nothing here says that space was released.
func ExecuteRemoteDelete(ctx context.Context, env RemoteDeleteEnv, p Plan, run *jobs.Run) error {
	s, err := checkRemoteDeletePlan(p)
	if err != nil {
		return err
	}
	ref := text(s.Reference())
	notSent := func(status, msg string) error {
		run.Logf("✗ before the delete: %s; nothing was sent that changes the registry", msg)
		run.Logf("%s", RemoteDeleteNothingLocal)
		run.Status("not started: " + status)
		return fmt.Errorf("%s; nothing was deleted", msg)
	}
	switch {
	case env.ReadOnly:
		run.Logf("✗ %s", ErrRemoteReadOnly.Error())
		return ErrRemoteReadOnly
	case env.Registry == nil:
		return notSent("no registry client", "internal error: a remote delete without a registry client")
	case env.Registry.Disabled():
		return notSent("--no-registry", "registry access is switched off (--no-registry)")
	}
	run.Logf("deleting %s: manifest %s on %s, credential: %s", ref, s.Digest, text(s.Repo.Host), credLabel(s.CredSource))
	err = env.Registry.DeleteTag(ctx, s.Repo, s.Tag, s.Digest, s.CredSource, func(stage string) {
		switch stage {
		case "credential":
			run.Status("reading the credential (" + credLabel(s.CredSource) + ")")
		case "resolve":
			run.Status("checking what " + ref + " names now")
		case "delete":
			run.Logf("  %s still names %s", ref, shortDigest(s.Digest))
			run.Logf("  DELETE %s", text(s.Path()))
			run.Status("deleting " + shortDigest(s.Digest))
		}
	})
	if err == nil {
		run.Logf("✓ the registry accepted the removal of manifest %s from %s (202 Accepted)", s.Digest, text(s.Repo.Repository()))
		gone := append([]string{s.Tag}, s.Siblings.Tags...)
		run.Logf("  no longer resolving in %s: %s — and any other tag that named that digest", text(s.Repo.Repository()), textList(gone, ", "))
		run.Logf("  %s", RemoteDeleteAccepted)
		run.Logf("%s", RemoteDeleteNothingLocal)
		run.Status("accepted: " + shortDigest(s.Digest) + " removed from the repository; layers remain")
		run.Fraction(1)
		return nil
	}
	var de *repository.DeleteError
	if !errors.As(err, &de) {
		de = &repository.DeleteError{Stage: repository.StageBefore, Err: err}
	}
	if errors.Is(err, context.Canceled) && de.Stage == repository.StageBefore {
		run.Logf("cancelled before the delete: nothing was sent that changes the registry")
		return context.Canceled
	}
	switch {
	case de.Moved:
		return notSent("the tag moved", fmt.Sprintf("the tag moved: %s now names %s, not the %s that was confirmed", ref, text(shortDigest(de.Now)), shortDigest(s.Digest)))
	case de.Gone:
		return notSent("the tag is gone", ref+" is no longer in the registry")
	case de.SourceChanged:
		return notSent("the credential source changed", fmt.Sprintf("the credential source changed since the confirmation (was %s, now %s); delete again to confirm it", credLabel(s.CredSource), credLabel(de.NowSource)))
	case de.Stage == repository.StageBefore:
		return notSent("not sent", escape.Name(remoteErrText(de.Err)))
	}
	// The DELETE left. The client's reason says what the answer means, and
	// whether anything is left unknown.
	msg := escape.Name(remoteErrText(de.Err))
	if errors.Is(err, context.Canceled) {
		msg = "cancelled while the delete was in flight: whether the registry removed the manifest is not known"
	}
	run.Logf("✗ delete %s — %s", ref, msg)
	switch registry.KindOf(de.Err) {
	case registry.KindTimeout, registry.KindConnection, registry.KindTLS, registry.KindName:
		run.Logf("  no answer arrived: whether the registry removed the manifest is not known; search again to see")
	}
	run.Logf("%s", RemoteDeleteNothingLocal)
	run.Status("failed: " + shortStatus(registry.KindOf(de.Err)))
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	return errors.New(msg)
}

func shortStatus(k registry.Kind) string {
	switch k {
	case registry.KindUnsupported:
		return "the registry does not allow manifest deletion"
	case registry.KindUnauthorized, registry.KindTokenRefused, registry.KindDenied:
		return "the credential cannot delete here"
	case registry.KindNotFound:
		return "the manifest is not there"
	case registry.KindRefused:
		return "refused"
	}
	return "the outcome is not known"
}
