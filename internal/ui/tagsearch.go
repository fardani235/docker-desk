package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/fardani235/docker-desk/internal/freshness"
	"github.com/fardani235/docker-desk/internal/jobs"
	"github.com/fardani235/docker-desk/internal/plan"
	"github.com/fardani235/docker-desk/internal/registry"
	"github.com/fardani235/docker-desk/internal/repository"
)

// The tag search (L): one tag asked across a set of repositories, every
// result named repository:tag, and the deletion of one result from its
// registry (docs/DECISIONS.md, round thirty-three, RD1–RD20).
//
// Opening sends nothing. Enter on the tag line starts one job: one
// tags/list request a repository, no manifest. A result is described — one
// manifest request — only once a key has moved the highlight onto it and it
// has rested there. d is the desk's one request that changes a registry,
// and goes through the guarded action path and a typed confirmation, like
// every mutation.

// tsMaxAdded bounds the operator's list. A search asks at most
// repository.SearchBudget of the set anyway; this bounds what is held.
const tsMaxAdded = 500

// tagSearchRefusedNoRegistry is what --no-registry says to L and to d.
const tagSearchRefusedNoRegistry = "Registry access is switched off (--no-registry): the tag search asks registries for everything it shows, so it does not open. Nothing was sent."

// keyTagSearch opens the tag search from any pane, and closes it.
const keyTagSearch = "L"

type tsLine int

const (
	tsLineNone tsLine = iota
	tsLineTag
	tsLineAdd
	tsLineDiscover
)

type tsState struct {
	open bool
	// What the desk looked like when the view opened; put back on close.
	prevFocus Pane
	prevKind  Kind
	prevKey   string
	// overRepo: the view was opened from the repository browser, which
	// stays open under it.
	overRepo bool

	// browser keeps what the search view learned. It is not the
	// repository browser's: results and browsed rows share the registry
	// client, not the cache.
	browser *repository.Browser

	// The one typed line: the tag, a repository to add, or a registry to
	// discover on. While it is typed, every key is text.
	line    textinput.Model
	editing tsLine
	lineErr string

	// tag is what the tag line holds outside editing.
	tag string
	// added are the operator's repositories, for the session.
	added []string

	query, queryBefore string
	filtering          bool

	job  *tsJob
	rows []tsRow
	sum  tsSummary

	descSeq    uint64
	descKey    string
	descCancel context.CancelFunc
	descErr    map[string]string

	disc *tsDiscovery

	// prepSeq and prepCancel belong to a delete confirmation being built.
	prepSeq    uint64
	prepCancel context.CancelFunc

	watch *tsWatch

	// quiet: the highlight was placed by results arriving or by the
	// pointer, not by a key. Such a highlight is not described: no
	// manifest is read until a key rests the highlight on a row.
	quiet     bool
	cursorKey string
	off       int
	listH     int
	settledAt time.Time
	drawnSec  int64
}

// tsRow is one line of the results: a result (tag set), or a repository
// that gave no result worth saying (tag empty, note set).
type tsRow struct {
	key  string
	repo registry.Ref
	tag  string
	note string
}

func (r tsRow) hit() bool { return r.tag != "" }

// reference is the row as it is shown, and as a delete must be typed.
func (r tsRow) reference() string {
	if !r.hit() {
		return r.repo.Repository()
	}
	return repository.Hit{Repo: r.repo, Tag: r.tag}.Reference()
}

type tsSummary struct {
	have                        bool
	tag                         string
	asked, notAsked, overBudget int
	found, absent, noList, more int
	// deleted counts results this desk has deleted since the search
	// answered: the account is the search's, and says what changed after.
	deleted                   int
	quota, cancelled, running bool
	reset                     time.Time
	at                        time.Time
}

type tsJob struct {
	jobID int
	tag   string
	total int
	done  atomic.Int64
	seen  int64

	mu      sync.Mutex
	answers []repository.Answer
	res     *repository.SearchResult
}

type tsDiscovery struct {
	reg    registry.Ref
	next   string
	pages  int
	busy   bool
	seq    uint64
	cancel context.CancelFunc
	note   string
	tone   tone
}

type tsWatch struct {
	jobID    int
	repo     registry.Ref
	tag      string
	siblings []string
}

type tsDescMsg struct {
	seq uint64
	key string
	err error
}

type tsCatalogMsg struct {
	seq  uint64
	reg  registry.Ref
	page registry.CatalogPage
	err  error
}

func (m *Model) newTagSearch(client *registry.Client) {
	m.ts.browser = repository.New(repository.Options{Client: client, ConfigDir: m.opts.DockerConfigDir})
	in := textinput.New()
	in.Prompt = ""
	in.CharLimit = 255
	m.ts.line = in
	m.ts.descErr = map[string]string{}
}

// ---- opening and closing ------------------------------------------------------

// openTagSearch is L. It sends nothing: the tag line opens with the tag of
// the row the operator was on, and Enter starts the search.
func (m *Model) openTagSearch() tea.Cmd {
	if m.opts.NoRegistry || m.ts.browser == nil || m.ts.browser.Disabled() {
		m.setStatus(toneWarn, tagSearchRefusedNoRegistry)
		return nil
	}
	ts := &m.ts
	ts.open, ts.overRepo = true, m.rb.open
	ts.prevFocus, ts.prevKind = m.focus, m.kind
	ts.prevKey = m.sel[m.kind].key
	ts.filtering, ts.lineErr = false, ""
	tag := ""
	if m.rb.open {
		tag, _ = m.repoHighlighted()
	} else {
		_, tag = m.highlightedRepository()
	}
	if tag != "" && registry.ValidTag(tag) {
		ts.tag = tag
	}
	m.tsEdit(tsLineTag)
	return nil
}

// closeTagSearch puts the desk back as it was. A search job keeps running
// (it is in Jobs, where c cancels it); a description, a catalogue page or a
// confirmation still being asked is dropped. The operator's list stays.
func (m *Model) closeTagSearch() {
	ts := &m.ts
	ts.open, ts.filtering, ts.editing = false, false, tsLineNone
	ts.line.Blur()
	m.dropTagSearchRequests()
	if ts.overRepo {
		return // the repository browser is still open under it
	}
	m.focus = ts.prevFocus
	m.setKind(ts.prevKind)
	for i, r := range m.rows[m.kind] {
		if r.key == ts.prevKey {
			m.selectIndex(i)
			break
		}
	}
}

func (m *Model) dropTagSearchRequests() {
	ts := &m.ts
	if ts.descCancel != nil {
		ts.descCancel()
		ts.descCancel = nil
	}
	ts.descSeq++
	ts.descKey = ""
	if ts.disc != nil && ts.disc.cancel != nil {
		ts.disc.cancel()
		ts.disc.cancel, ts.disc.busy = nil, false
		ts.disc.seq++
	}
	if ts.prepCancel != nil {
		ts.prepCancel()
		ts.prepCancel = nil
	}
}

func (m *Model) tsEdit(line tsLine) {
	ts := &m.ts
	ts.editing, ts.lineErr = line, ""
	switch line {
	case tsLineTag:
		ts.line.Placeholder = "latest, 3.28.3, stable"
		ts.line.SetValue(ts.tag)
	case tsLineAdd:
		ts.line.Placeholder = "ghcr.io/owner/name, host:5000/team/app"
		ts.line.SetValue("")
	case tsLineDiscover:
		ts.line.Placeholder = "host:5000, registry.example.com"
		ts.line.SetValue("")
	}
	ts.line.Focus()
	ts.line.CursorEnd()
}

// ---- the set ------------------------------------------------------------------

// tsSet is the search set as it stands: the repository the browser holds,
// the repositories of the local images, and the operator's own.
func (m *Model) tsSet() repository.Set {
	browsed := ""
	if m.rb.have {
		browsed = m.rb.repo.Name
	}
	return repository.BuildSet(browsed, m.snap.Images, m.ts.added)
}

// tsAdd puts names on the operator's list, once each, up to its bound, and
// returns how many were new and how many did not fit.
func (m *Model) tsAdd(names ...string) (added, cut int) {
	have := map[string]bool{}
	for _, n := range m.ts.added {
		have[n] = true
	}
	for _, n := range names {
		switch {
		case have[n]:
		case len(m.ts.added) >= tsMaxAdded:
			cut++
		default:
			have[n] = true
			m.ts.added = append(m.ts.added, n)
			added++
		}
	}
	return added, cut
}

// ---- the search job -----------------------------------------------------------

// tsSearch starts the search for the tag on the line. A tag outside the
// grammar, or an empty set, sends nothing.
func (m *Model) tsSearch(tag string) {
	ts := &m.ts
	tag = strings.TrimSpace(tag)
	if !registry.ValidTag(tag) {
		ts.lineErr = "Not a tag: letters, digits, _ . and -, at most 128, not starting with . or -. Nothing was asked."
		if ts.editing != tsLineTag {
			m.tsEdit(tsLineTag)
			ts.lineErr = "Not a tag: letters, digits, _ . and -, at most 128, not starting with . or -. Nothing was asked."
		}
		return
	}
	if ts.job != nil {
		m.setStatus(toneDim, "A search is already running; c cancels it.")
		return
	}
	set := m.tsSet()
	if len(set.Repos) == 0 {
		ts.tag, ts.editing = tag, tsLineNone
		ts.line.Blur()
		m.setStatus(toneWarn, "There is no repository to search: no local image names one. a adds a repository; D discovers on a registry. Nothing was asked.")
		return
	}
	ts.tag, ts.editing, ts.lineErr = tag, tsLineNone, ""
	ts.line.Blur()
	if ts.descCancel != nil {
		ts.descCancel()
		ts.descCancel = nil
	}
	ts.descSeq++
	ts.descKey = ""
	ts.rows, ts.cursorKey, ts.off, ts.query = nil, "", 0, ""
	ts.descErr = map[string]string{}
	total := min(len(set.Repos), repository.SearchBudget)
	ts.sum = tsSummary{have: true, tag: tag, running: true, at: time.Now()}
	repos, br := set.Repos, ts.browser
	j := &tsJob{tag: tag, total: total}
	j.jobID = m.startRegistryJob("search tag", fmt.Sprintf("%s · %d repositories", tag, total), func(ctx context.Context, r *jobs.Run) error {
		r.Status("asking " + pluralWord(total, "repository", "repositories"))
		res, err := br.Search(ctx, repos, tag, func(done, total int, a repository.Answer) {
			j.mu.Lock()
			j.answers = append(j.answers, a)
			j.mu.Unlock()
			j.done.Add(1)
			r.Steps(done, total)
			r.Logf("%s  %s", a.Repo.Repository(), answerWords(a))
			r.Status(fmt.Sprintf("%d of %d · %s", done, total, a.Repo.Repository()))
		})
		j.mu.Lock()
		j.res = &res
		j.mu.Unlock()
		if err != nil {
			return err
		}
		found := len(res.Hits())
		if res.OverBudget > 0 {
			r.Logf("%s not asked: a search asks at most %d", pluralWord(res.OverBudget, "repository was", "repositories were"), repository.SearchBudget)
		}
		switch {
		case res.Cancelled:
			r.Logf("cancelled: %d found in the %d asked are kept; %d were not asked", found, res.Asked, res.NotAsked)
			return context.Canceled
		case res.Quota:
			msg := "stopped: the registry refused for quota"
			if !res.Reset.IsZero() {
				msg += "; it resets at " + res.Reset.Local().Format("15:04")
			}
			r.Logf("%s; %d found in the %d asked are kept; %d were not asked", msg, found, res.Asked, res.NotAsked)
			return errors.New(msg)
		}
		r.Status(fmt.Sprintf("%d found · %d asked · %d not asked", found, res.Asked, res.NotAsked))
		return nil
	})
	if j.jobID == 0 {
		ts.sum = tsSummary{}
		return
	}
	ts.job = j
	m.setStatus(toneDim, fmt.Sprintf("Asking %s for the tag %s, one request each (a job; c cancels).", pluralWord(total, "repository", "repositories"), tag))
}

// answerWords is one repository's answer as a line says it.
func answerWords(a repository.Answer) string {
	switch {
	case a.Found:
		return "lists it"
	case a.Err != nil:
		return repoErrText(a.Err)
	case a.More:
		return fmt.Sprintf("not known: it is not among the first %d tags, and the registry lists more (a search sends one request a repository; B browses it).", registry.PageSize)
	}
	return "does not list it"
}

// startRegistryJob starts a job that speaks to a registry and to no
// daemon: it is recorded against none, so its output does not say "on
// daemon", and no daemon is held in the session for it.
func (m *Model) startRegistryJob(title, target string, fn jobs.Func) int {
	id, err := m.jobs.StartOn("", title, target, textJob(fn))
	if err != nil {
		m.setStatus(toneBad, "Not started: "+title+" "+target+" — "+err.Error())
	}
	return id
}

// collectTagSearch is the frame's look at the search job: rows as answers
// arrive, and the account when it ends.
func (m *Model) collectTagSearch() {
	ts := &m.ts
	j := ts.job
	if j == nil {
		return
	}
	n := j.done.Load()
	job, ok := m.jobs.Get(j.jobID)
	finished := !ok || job.State.Finished()
	if n == j.seen && !finished {
		return
	}
	j.seen = n
	j.mu.Lock()
	answers := append([]repository.Answer(nil), j.answers...)
	res := j.res
	j.mu.Unlock()
	first := len(ts.rows) == 0
	ts.rows = ts.rows[:0]
	sum := tsSummary{have: true, tag: j.tag, running: !finished, at: ts.sum.at}
	var rest []tsRow
	for _, a := range answers {
		switch {
		case a.Found:
			sum.found++
			ts.rows = append(ts.rows, tsRow{key: repository.Key(a.Repo, j.tag), repo: a.Repo, tag: j.tag})
		case a.Err != nil:
			sum.noList++
			rest = append(rest, tsRow{key: "!" + a.Repo.Name, repo: a.Repo, note: answerWords(a)})
		case a.More:
			sum.more++
			rest = append(rest, tsRow{key: "!" + a.Repo.Name, repo: a.Repo, note: answerWords(a)})
		default:
			sum.absent++
		}
	}
	ts.rows = append(ts.rows, rest...)
	sum.asked = len(answers)
	if res != nil {
		sum.asked, sum.notAsked, sum.overBudget = res.Asked, res.NotAsked, res.OverBudget
		sum.quota, sum.reset, sum.cancelled = res.Quota, res.Reset, res.Cancelled
	}
	if finished {
		sum.at = time.Now()
		ts.job = nil
	}
	ts.sum = sum
	if first && len(ts.rows) > 0 && ts.cursorKey == "" {
		// Results arriving place the highlight, and ask nothing.
		ts.cursorKey, ts.quiet = ts.rows[0].key, true
	}
	m.dirty = true
}

// ---- rows ---------------------------------------------------------------------

func (m *Model) tsRows() []tsRow {
	q := strings.ToLower(m.ts.query)
	if q == "" {
		return m.ts.rows
	}
	var out []tsRow
	for _, r := range m.ts.rows {
		if strings.Contains(strings.ToLower(r.reference()), q) {
			out = append(out, r)
		}
	}
	return out
}

func (m *Model) tsCursor(rows []tsRow) int {
	for i, r := range rows {
		if r.key == m.ts.cursorKey {
			return i
		}
	}
	if len(rows) == 0 {
		return -1
	}
	return 0
}

func (m *Model) tsMove(rows []tsRow, i int) {
	if len(rows) == 0 {
		return
	}
	i = clamp(i, 0, len(rows)-1)
	if rows[i].key != m.ts.cursorKey {
		m.ts.cursorKey = rows[i].key
		m.ts.settledAt = time.Now()
	}
}

func (m *Model) tsHighlighted() (tsRow, bool) {
	rows := m.tsRows()
	cur := m.tsCursor(rows)
	if cur < 0 {
		return tsRow{}, false
	}
	return rows[cur], true
}

// ---- the frame ----------------------------------------------------------------

// syncTagSearch collects the search job and a finished delete, drops a
// confirmation that is no longer wanted, and — once a key has rested the
// highlight on a result — describes it: one manifest request, never
// repeated for a row that has an answer.
func (m *Model) syncTagSearch(now time.Time) tea.Cmd {
	ts := &m.ts
	m.collectTagSearch()
	m.collectRemoteDelete()
	if ts.prepCancel != nil && (!m.preparing || m.planSeq != ts.prepSeq) {
		// The operator moved on while the confirmation was being built:
		// its requests stop, as its dialog will not appear.
		ts.prepCancel()
		ts.prepCancel = nil
	}
	if !ts.open {
		return nil
	}
	if sec := now.Unix(); sec != ts.drawnSec {
		ts.drawnSec = sec
		m.dirty = true
	}
	if ts.editing != tsLineNone || ts.quiet || m.dlg != nil || now.Sub(ts.settledAt) < m.opts.SelectDelay {
		return nil
	}
	r, ok := m.tsHighlighted()
	if !ok || !r.hit() {
		return nil
	}
	if _, kept := ts.browser.Described(r.repo, r.tag); kept || ts.descErr[r.key] != "" || ts.descKey == r.key {
		return nil
	}
	if ts.descCancel != nil {
		ts.descCancel()
	}
	ts.descSeq++
	seq, b := ts.descSeq, ts.browser
	ctx, cancel := context.WithCancel(context.Background())
	ts.descCancel, ts.descKey = cancel, r.key
	return func() tea.Msg {
		defer cancel()
		_, err := b.Describe(ctx, r.repo, r.tag)
		return tsDescMsg{seq: seq, key: r.key, err: err}
	}
}

func (m *Model) onTagSearchDesc(msg tsDescMsg) {
	ts := &m.ts
	if msg.seq != ts.descSeq {
		return
	}
	ts.descKey, ts.descCancel = "", nil
	if msg.err != nil && !errors.Is(msg.err, context.Canceled) {
		ts.descErr[msg.key] = repoErrText(msg.err)
	}
}

func (m *Model) tagSearchBusy() bool {
	ts := &m.ts
	return ts.open && (ts.job != nil || ts.descKey != "" || (ts.disc != nil && ts.disc.busy))
}

// ---- discovery ----------------------------------------------------------------

// tsDiscover asks a registry for one page of its catalogue, because the
// operator asked. Docker Hub and GHCR are refused by name, and nothing is
// sent to them.
func (m *Model) tsDiscover(host string) tea.Cmd {
	ts := &m.ts
	reg, err := registry.ParseRegistry(host)
	if err != nil {
		ts.lineErr = "Not a registry: " + freshness.Sanitize(err.Error()) + ". Nothing was asked."
		return nil
	}
	ts.editing, ts.lineErr = tsLineNone, ""
	ts.line.Blur()
	if ts.disc != nil && ts.disc.cancel != nil {
		ts.disc.cancel()
	}
	if why := registry.CatalogRefusal(reg); why != "" {
		ts.disc = &tsDiscovery{reg: reg, note: upperFirst(why) + ".", tone: toneWarn}
		m.setStatus(toneWarn, upperFirst(why)+". a adds a repository by name.")
		return nil
	}
	ts.disc = &tsDiscovery{reg: reg}
	return m.tsCatalogCmd("")
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func (m *Model) tsCatalogCmd(cursor string) tea.Cmd {
	d := m.ts.disc
	d.seq++
	seq, reg, b := d.seq, d.reg, m.ts.browser
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel, d.busy = cancel, true
	return func() tea.Msg {
		defer cancel()
		p, err := b.Catalog(ctx, reg, cursor)
		return tsCatalogMsg{seq: seq, reg: reg, page: p, err: err}
	}
}

func (m *Model) onTagSearchCatalog(msg tsCatalogMsg) {
	d := m.ts.disc
	if d == nil || msg.seq != d.seq {
		return
	}
	d.busy, d.cancel = false, nil
	if msg.err != nil {
		if errors.Is(msg.err, context.Canceled) {
			return
		}
		d.next = ""
		d.note, d.tone = upperFirst(repoErrText(msg.err)), toneWarn
		return
	}
	d.pages++
	names := make([]string, len(msg.page.Repositories))
	for i, p := range msg.page.Repositories {
		names[i] = msg.reg.Host + "/" + p
	}
	added, cut := m.tsAdd(names...)
	note := fmt.Sprintf("Page %d of %s's catalogue: %d names, %d new on the list.", d.pages, msg.reg.Host, len(names), added)
	if n := msg.page.Invalid + msg.page.Over; n > 0 {
		note += fmt.Sprintf(" %d names that are not repositories, or past the page size, were left out.", n)
	}
	if cut > 0 {
		note += fmt.Sprintf(" %d did not fit: the list holds %d.", cut, tsMaxAdded)
	}
	d.next, d.tone = msg.page.Next, toneNormal
	switch {
	case msg.page.LinkRefused:
		d.next = ""
		note += " The registry named its next page on another host or path; it was not followed."
		d.tone = toneWarn
	case d.next != "" && d.pages >= repository.CatalogPages:
		d.next = ""
		note += fmt.Sprintf(" The registry has more; a discovery reads at most %d pages.", repository.CatalogPages)
	case d.next != "":
		note += " Tab reads the next page."
	default:
		note += " That is every name the registry lists."
	}
	d.note = note + " Enter on the tag line (e) searches them."
}

// tsNextCatalog is Tab.
func (m *Model) tsNextCatalog() tea.Cmd {
	d := m.ts.disc
	switch {
	case d == nil:
		m.setStatus(toneDim, "No discovery is active: D asks a registry for its catalogue.")
	case d.busy:
	case d.next == "":
		m.setStatus(toneDim, "There is no next catalogue page to read.")
	default:
		return m.tsCatalogCmd(d.next)
	}
	return nil
}

// ---- d: delete the highlighted result ------------------------------------------

// remoteDeleteAction is the one way a remote delete starts. mutating makes
// read-only refuse it in invokeOn; needsRow without setCapable refuses a
// selection as one at a time.
func remoteDeleteAction(r tsRow) action {
	return action{key: "d", label: "delete remote tag…", desc: "delete this tag's manifest from its registry (asks first)",
		needsRow: true, mutating: true,
		run: func(m *Model, _ row) tea.Cmd { return m.prepareRemoteDelete(r) }}
}

// tsDelete is d: the highlighted result, through the guarded action path.
// The desk's selection, when it has one, refuses it as every one-object
// action is refused: one confirmation deletes one tag.
func (m *Model) tsDelete() tea.Cmd {
	r, ok := m.tsHighlighted()
	if ok && !r.hit() {
		// Not a result. A row that names Docker Hub or GHCR says the
		// vendor's sentence all the same: nothing is deleted there through
		// the registry protocol, whatever the search found.
		if why := registry.DeleteRefusal(r.repo); why != "" {
			m.setStatus(toneWarn, r.repo.Repository()+": "+why+". Nothing was sent.")
			return nil
		}
		m.setStatus(toneWarn, r.repo.Repository()+" gave no result to delete: "+r.note+" Nothing was sent.")
		return nil
	}
	return m.invokeOn(remoteDeleteAction(r), row{}, ok, m.markedRows(m.kind))
}

// remoteDeleteTimeout bounds the reads a confirmation is built from: the
// credential, one manifest, one tag list and the sibling check's HEADs.
const remoteDeleteTimeout = 90 * time.Second

// prepareRemoteDelete makes the reads the confirmation is built from — the
// credential's source, the digest the tag names, the other tags on it — and
// sends nothing that changes a registry. Docker Hub and GHCR are refused
// here, by name, before any request.
func (m *Model) prepareRemoteDelete(r tsRow) tea.Cmd {
	if m.opts.NoRegistry || m.ts.browser.Disabled() {
		m.setStatus(toneWarn, "--no-registry: a delete is a registry request, and none is made. Nothing was sent.")
		return nil
	}
	if why := registry.DeleteRefusal(r.repo); why != "" {
		m.setStatus(toneWarn, r.reference()+": "+why+". Nothing was sent.")
		return nil
	}
	m.preparing = true
	m.planSeq++
	seq := m.planSeq
	ctx, cancel := context.WithTimeout(context.Background(), remoteDeleteTimeout)
	m.ts.prepSeq, m.ts.prepCancel = seq, cancel
	b := m.ts.browser
	m.setStatus(toneDim, fmt.Sprintf("Reading what %s names and which other tags share it (at most %d requests). Nothing is deleted without the confirmation.", r.reference(), repository.SiblingBudget+2))
	return func() tea.Msg {
		defer cancel()
		fail := func(format string, args ...any) tea.Msg {
			if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
				return planMsg{seq: seq, err: &plan.NotApplicable{Reason: "The delete was dropped before its confirmation; nothing was sent."}}
			}
			return planMsg{seq: seq, err: &plan.NotApplicable{Reason: fmt.Sprintf(format, args...)}}
		}
		cred, err := b.Credential(ctx, r.repo)
		if err != nil {
			return fail("The credential for %s could not be read: %s No delete was sent.", r.repo.Host, repoErrText(err))
		}
		d, kept := b.Described(r.repo, r.tag)
		if !kept {
			if d, err = b.Describe(ctx, r.repo, r.tag); err != nil {
				return fail("What %s names could not be read: %s No delete was sent.", r.reference(), repoErrText(err))
			}
		}
		sib := b.Siblings(ctx, r.repo, r.tag, d.Digest)
		if ctx.Err() != nil {
			return fail("The other tags of %s could not be checked in time; no delete was sent.", r.repo.Repository())
		}
		p, err := plan.RemoteDelete(plan.RemoteDeleteSpec{Repo: r.repo, Tag: r.tag, Digest: d.Digest, CredSource: repository.SourceOf(cred), Siblings: sib})
		return planMsg{seq: seq, plan: p, err: err}
	}
}

// remoteDeleteProblem is why a remote delete cannot run now.
func (m *Model) remoteDeleteProblem(p plan.Plan) string {
	switch {
	case p.RemoteDelete == nil:
		return ""
	case m.readOnly:
		return "Read-only mode: deleting a remote tag is disabled. Nothing was sent."
	case m.opts.NoRegistry || m.ts.browser == nil || m.ts.browser.Disabled():
		return "--no-registry: a delete is a registry request, and none is made. Nothing was sent."
	}
	return ""
}

// runRemoteDelete starts a confirmed remote delete as a job. It sends
// nothing to a daemon.
func (m *Model) runRemoteDelete(p plan.Plan) int {
	if why := m.remoteDeleteProblem(p); why != "" {
		m.setStatus(toneBad, "Not started: "+p.JobTitle+" "+p.JobTarget+" — "+why)
		return 0
	}
	env := plan.RemoteDeleteEnv{ReadOnly: m.readOnly, Registry: m.ts.browser}
	id := m.startRegistryJob(p.JobTitle, p.JobTarget, func(ctx context.Context, run *jobs.Run) error {
		return plan.ExecuteRemoteDelete(ctx, env, p, run)
	})
	if id == 0 {
		return 0
	}
	s := p.RemoteDelete
	m.ts.watch = &tsWatch{jobID: id, repo: s.Repo, tag: s.Tag, siblings: append([]string(nil), s.Siblings.Tags...)}
	m.jobSel = id
	m.setStatus(toneAccent, "started: "+p.JobTitle+" "+p.JobTarget)
	return id
}

// collectRemoteDelete is the frame's look at a delete job. Once the
// registry has accepted it, the row leaves the results and what either
// view kept about the tags on that digest is dropped. The repository is
// not listed again: r, in the browser, is the one explicit refresh.
func (m *Model) collectRemoteDelete() {
	ts := &m.ts
	w := ts.watch
	if w == nil {
		return
	}
	j, ok := m.jobs.Get(w.jobID)
	if ok && !j.State.Finished() {
		return
	}
	ts.watch = nil
	if !ok || j.State != jobs.Succeeded {
		return
	}
	key := repository.Key(w.repo, w.tag)
	rows := ts.rows[:0]
	for _, r := range ts.rows {
		if r.key != key {
			rows = append(rows, r)
		}
	}
	if len(rows) < len(ts.rows) {
		ts.sum.deleted++
	}
	ts.rows = rows
	if ts.cursorKey == key {
		ts.cursorKey, ts.quiet = "", true
		if len(rows) > 0 {
			ts.cursorKey = rows[0].key
		}
	}
	delete(ts.descErr, key)
	if m.rb.browser != nil {
		for _, t := range append([]string{w.tag}, w.siblings...) {
			m.rb.browser.Drop(w.repo, t)
		}
	}
	m.dirty = true
}

// ---- keys ---------------------------------------------------------------------

func (m *Model) onTagSearchKey(k tea.KeyMsg) tea.Cmd {
	ts := &m.ts
	key := k.String()
	if ts.editing != tsLineNone {
		switch k.Type {
		case tea.KeyEnter:
			text := ts.line.Value()
			switch ts.editing {
			case tsLineTag:
				m.tsSearch(text)
			case tsLineAdd:
				repo, err := registry.ParseRepository(text)
				if err != nil {
					ts.lineErr = "Not a repository name: " + freshness.Sanitize(err.Error()) + ". Nothing was added."
					return nil
				}
				ts.editing = tsLineNone
				ts.line.Blur()
				switch added, cut := m.tsAdd(repo.Repository()); {
				case cut > 0:
					m.setStatus(toneWarn, fmt.Sprintf("The list holds %d repositories; x clears it. Nothing was added.", tsMaxAdded))
				case added == 0:
					m.setStatus(toneDim, repo.Repository()+" is already on the list.")
				default:
					m.setStatus(toneDim, repo.Repository()+" added for this session. r searches again.")
				}
			case tsLineDiscover:
				return m.tsDiscover(text)
			}
			return nil
		case tea.KeyEsc:
			// Out of the line; nothing is asked, nothing is added.
			ts.editing, ts.lineErr = tsLineNone, ""
			ts.line.Blur()
			return nil
		}
		ts.lineErr = ""
		var cmd tea.Cmd
		ts.line, cmd = ts.line.Update(k)
		return cmd
	}
	if ts.filtering {
		m.onTagSearchFilterKey(k)
		return nil
	}
	rows := m.tsRows()
	cur := m.tsCursor(rows)
	page := max(ts.listH-1, 1)
	move := func(i int) {
		ts.quiet = false // a key: the highlight is the keyboard's
		m.tsMove(rows, i)
		ts.settledAt = time.Now()
	}
	switch key {
	case "esc":
		if ts.query != "" {
			ts.query = "" // the filter first, then the view
			return nil
		}
		m.closeTagSearch()
	case keyTagSearch:
		m.closeTagSearch()
	case "q":
		return m.requestQuit()
	case "?":
		m.dlg = &dialog{kind: dlgHelp}
		m.dlg.text.wrap = true
	case "T":
		m.setTheme(nextTheme(m.st.theme))
	case "e":
		m.tsEdit(tsLineTag)
	case "a":
		m.tsEdit(tsLineAdd)
	case "D":
		m.tsEdit(tsLineDiscover)
	case "x":
		n := len(ts.added)
		ts.added, ts.disc = nil, nil
		m.setStatus(toneDim, fmt.Sprintf("The %d added repositories were taken off the list. Nothing was sent.", n))
	case "/":
		if len(ts.rows) > 0 {
			ts.filtering, ts.queryBefore = true, ts.query
		}
	case "down", "j":
		move(cur + 1)
	case "up", "k":
		move(cur - 1)
	case "pgdown", "ctrl+f", " ":
		move(cur + page)
	case "pgup", "ctrl+b":
		move(cur - page)
	case "g", "home":
		move(0)
	case "G", "end":
		move(len(rows) - 1)
	case "tab":
		return m.tsNextCatalog()
	case "enter":
		// Ask what the highlighted result names, now.
		if r, ok := m.tsHighlighted(); ok && r.hit() {
			ts.quiet = false
			delete(ts.descErr, r.key)
			ts.settledAt = time.Time{}
		}
	case "r":
		if ts.tag == "" {
			m.tsEdit(tsLineTag)
			return nil
		}
		m.tsSearch(ts.tag)
	case "c":
		if ts.job != nil {
			m.jobs.Cancel(ts.job.jobID)
			m.setStatus(toneWarn, "Cancelling the search; what was found is kept.")
		} else {
			m.setStatus(toneDim, "No search is running.")
		}
	case "d":
		return m.tsDelete()
	}
	return nil
}

func (m *Model) onTagSearchFilterKey(k tea.KeyMsg) {
	ts := &m.ts
	switch k.Type {
	case tea.KeyEnter:
		ts.filtering = false
	case tea.KeyEsc:
		ts.filtering, ts.query = false, ts.queryBefore
	case tea.KeyBackspace:
		if r := []rune(ts.query); len(r) > 0 {
			ts.query = string(r[:len(r)-1])
		}
	case tea.KeyCtrlU:
		ts.query = ""
	case tea.KeyRunes, tea.KeySpace:
		if len(ts.query) < 80 {
			ts.query += string(k.Runes)
		}
	}
	ts.off = 0
}

func (m *Model) tagSearchHints() []string {
	ts := &m.ts
	switch {
	case ts.editing == tsLineTag:
		return []string{"type", "a tag", "Enter", "search", "Esc", "step out"}
	case ts.editing == tsLineAdd:
		return []string{"type", "a repository", "Enter", "add", "Esc", "step out"}
	case ts.editing == tsLineDiscover:
		return []string{"type", "a registry host", "Enter", "ask its catalogue", "Esc", "step out"}
	case ts.filtering:
		return []string{"type", "to filter", "Enter", "keep", "Esc", "undo"}
	}
	pairs := []string{"↑↓", "move", "e", "tag", "a", "add repo", "D", "discover"}
	if len(ts.rows) > 0 {
		pairs = append(pairs, "/", "filter")
	}
	if ts.disc != nil && ts.disc.next != "" {
		pairs = append(pairs, "Tab", "next catalogue page")
	}
	if ts.job != nil {
		pairs = append(pairs, "c", "cancel")
	}
	if !m.readOnly {
		pairs = append(pairs, "d", "delete…")
	}
	return append(pairs, "r", "search again")
}

// ---- the pointer --------------------------------------------------------------

// mouseTagSearch moves the highlight, and nothing else: a highlight the
// pointer placed is not described, and no click deletes.
func (m *Model) mouseTagSearch(h hit, delta int) {
	ts := &m.ts
	if ts.editing != tsLineNone || ts.filtering {
		return
	}
	rows := m.tsRows()
	before := ts.cursorKey
	switch {
	case delta != 0:
		m.tsMove(rows, m.tsCursor(rows)+mouseWheelRows*delta)
	case h.kind == hitTagSearchRow:
		for i, r := range rows {
			if r.key == h.key {
				m.tsMove(rows, i)
			}
		}
	}
	if ts.cursorKey != before {
		ts.quiet = true
	}
}

// ---- drawing ------------------------------------------------------------------

var tsColumns = []column{
	{title: "REFERENCE", min: 24, grow: 4},
	{title: "DIGEST", min: 19},
	{title: "HERE", min: 10, grow: 2, prio: 1},
	{title: "ANSWER", min: 16, grow: 3, prio: 2},
}

func (m *Model) tagSearchBox(w, h int) []string {
	st := m.st
	ts := &m.ts
	inner := w - 4
	bodyH := h - 2
	now := time.Now()

	head := m.tsHeader(inner, now)
	detail := m.tsDetail(inner, now)
	var body []string
	body = append(body, head...)

	rows := m.tsRows()
	listH := max(bodyH-len(head)-len(detail)-2, 3)
	ts.listH = listH
	switch {
	case len(ts.rows) == 0:
		var msg []string
		switch {
		case ts.job != nil:
			msg = append(msg, st.tone(toneAccent, fmt.Sprintf("%s Asking %d of %d repositories for %s… c cancels.", spinnerFrames[m.spinner], ts.job.done.Load(), ts.job.total, ts.job.tag)))
		case ts.sum.have:
			msg = append(msg, wrapWords(st.tone(toneDim, "No repository that was asked lists "+ts.sum.tag+". That is said of the repositories asked, and of nothing else."), inner)...)
		default:
			msg = append(msg, wrapWords(st.tone(toneDim, "Type a tag and press Enter: every repository of the set is asked for its tag list, one request each, as one job. A result is repository:tag — the same tag in three repositories is three rows. Nothing is asked until Enter."), inner)...)
		}
		for len(msg) < listH+1 {
			msg = append(msg, "")
		}
		body = append(body, msg[:listH+1]...)
	default:
		idx, widths := layoutColumns(tsColumns, inner-2)
		title := make([]string, len(idx))
		for i, ci := range idx {
			title[i] = fit(tsColumns[ci].title, widths[i])
		}
		body = append(body, st.tone(toneDim, "  "+strings.Join(title, "  ")))
		cur := m.tsCursor(rows)
		if cur >= 0 {
			ts.off = clamp(ts.off, cur-listH+1, cur)
		}
		ts.off = clamp(ts.off, 0, max(len(rows)-listH, 0))
		n := 0
		for i := ts.off; i < len(rows) && n < listH; i++ {
			cells, tn := m.tsCells(rows[i])
			parts := make([]string, len(idx))
			for j, ci := range idx {
				parts[j] = fit(cells[ci], widths[j])
			}
			line := strings.Join(parts, "  ")
			m.recordRow(len(body), hitTagSearchRow, paneNone, i, 0, rows[i].key)
			if i == cur {
				body = append(body, st.selected.Render("▸ "+fit(line, inner-2)))
			} else {
				body = append(body, "  "+st.tone(tn, line))
			}
			n++
		}
		if len(rows) == 0 {
			body = append(body, st.tone(toneDim, "  No result matches the filter."))
			n++
		}
		for ; n < listH; n++ {
			body = append(body, "")
		}
	}
	pos := ""
	if len(rows) > 0 {
		pos = fmt.Sprintf(" rows %d–%d of %d ", ts.off+1, min(ts.off+listH, len(rows)), len(rows))
	}
	body = append(body, st.tone(toneDim, strings.Repeat("─", max(inner-ansi.StringWidth(pos)-1, 0))+pos+"─"))
	body = append(body, detail...)

	padded := make([]string, 0, bodyH)
	for _, l := range body {
		if len(padded) == bodyH {
			break
		}
		padded = append(padded, " "+fit(l, inner)+" ")
	}
	for len(padded) < bodyH {
		padded = append(padded, strings.Repeat(" ", inner+2))
	}
	right := ""
	switch {
	case ts.job != nil:
		right = fmt.Sprintf("%s searching %d of %d", spinnerFrames[m.spinner], ts.job.done.Load(), ts.job.total)
	case ts.disc != nil && ts.disc.busy:
		right = spinnerFrames[m.spinner] + " reading the catalogue"
	case m.preparing && ts.prepCancel != nil:
		right = spinnerFrames[m.spinner] + " reading the tag and its siblings"
	case ts.descKey != "":
		right = spinnerFrames[m.spinner] + " asking what the row names"
	}
	title := "Tag search — one tag across repositories; every result is repository:tag"
	if w < wideMinWidth {
		title = "Tag search"
	}
	return st.box(title, right, padded, w, h, true)
}

// tsHeader names the tag, the set, the discovery and the account of the
// last search.
func (m *Model) tsHeader(w int, now time.Time) []string {
	st := m.st
	ts := &m.ts
	label := func(s string) string { return st.tone(toneDim, fit(s, 11)) }
	var out []string
	kv := func(k, v string, t tone) {
		for i, part := range wrapWords(v, max(w-11, 10)) {
			l := label("")
			if i == 0 {
				l = label(k)
			}
			out = append(out, l+st.tone(t, part))
		}
	}
	line := func(k string, which tsLine, idle string) {
		if ts.editing == which {
			ts.line.Width = max(w-12, 10)
			out = append(out, label(k)+escInput(ts.line.View()))
			if ts.lineErr != "" {
				kv("", ts.lineErr, toneWarn)
			}
			return
		}
		if idle != "" {
			out = append(out, label(k)+idle)
		}
	}
	tag := st.tone(toneDim, "(none — e to type one)")
	if ts.tag != "" {
		tag = st.dialogTitle.Render(ts.tag) + st.tone(toneDim, "  exactly: never a pattern")
	}
	line("tag", tsLineTag, tag)

	set := m.tsSet()
	var from []string
	if set.Browsed > 0 {
		from = append(from, "the browsed one")
	}
	if set.Local > 0 {
		from = append(from, fmt.Sprintf("%d of local images", set.Local))
	}
	if set.Added > 0 {
		from = append(from, fmt.Sprintf("%d added", set.Added))
	}
	words := "no repository yet: a adds one, D discovers on a registry"
	if len(set.Repos) > 0 {
		words = pluralWord(len(set.Repos), "repository", "repositories") + ": " + strings.Join(from, ", ")
		if over := len(set.Repos) - repository.SearchBudget; over > 0 {
			words += fmt.Sprintf(" — a search asks the first %d; %d would not be asked", repository.SearchBudget, over)
		}
	}
	kv("searches", words, toneNormal)
	line("add", tsLineAdd, "")
	line("discover", tsLineDiscover, "")
	if d := ts.disc; d != nil && ts.editing != tsLineDiscover {
		switch {
		case d.busy:
			kv("discover", spinnerFrames[m.spinner]+" asking "+d.reg.Host+" for a page of its catalogue (one request)", toneAccent)
		case d.note != "":
			kv("discover", d.note, d.tone)
		}
	}
	if s := ts.sum; s.have {
		var parts []string
		if s.running {
			parts = append(parts, fmt.Sprintf("searching %s: %d asked so far", s.tag, s.asked))
		} else {
			parts = append(parts, fmt.Sprintf("%s: %d found in %s asked", s.tag, s.found, pluralWord(s.asked, "repository", "repositories")))
		}
		if s.deleted > 0 {
			parts = append(parts, fmt.Sprintf("%d deleted from here since", s.deleted))
		}
		if s.absent > 0 {
			parts = append(parts, fmt.Sprintf("%d do not list it", s.absent))
		}
		if s.noList > 0 {
			parts = append(parts, fmt.Sprintf("%d gave no list", s.noList))
		}
		if s.more > 0 {
			parts = append(parts, fmt.Sprintf("%d not known (longer than one page)", s.more))
		}
		t := toneNormal
		switch {
		case s.cancelled:
			parts = append(parts, fmt.Sprintf("cancelled: %d not asked", s.notAsked))
			t = toneWarn
		case s.quota:
			q := fmt.Sprintf("stopped by a quota refusal: %d not asked", s.notAsked)
			if !s.reset.IsZero() {
				q += ", it resets at " + s.reset.Local().Format("15:04")
			}
			parts = append(parts, q)
			t = toneWarn
		case s.notAsked > 0:
			parts = append(parts, fmt.Sprintf("%d not asked: a search asks at most %d", s.notAsked, repository.SearchBudget))
			t = toneWarn
		}
		if !s.running {
			parts = append(parts, "answered "+humanAge(s.at, now)+" ago")
		}
		kv("result", strings.Join(parts, " · "), t)
	}
	if ts.filtering || ts.query != "" {
		q := "/" + ts.query
		if ts.filtering {
			q += "▏"
		}
		out = append(out, label("filter")+q+st.tone(toneDim, fmt.Sprintf("  %d of %d rows", len(m.tsRows()), len(ts.rows))))
	}
	return out
}

// tsCells are a row's cells and its tone.
func (m *Model) tsCells(r tsRow) ([]string, tone) {
	ts := &m.ts
	cells := []string{r.reference(), "", "", ""}
	if !r.hit() {
		cells[3] = r.note
		return cells, toneWarn
	}
	tn := toneNormal
	cells[3] = "lists it"
	d, kept := ts.browser.Described(r.repo, r.tag)
	switch {
	case kept:
		cells[1] = shortDigest(d.Digest)
		j := repository.Hit{Repo: r.repo, Tag: r.tag}.Join(d.Digest, m.snap.Images)
		cells[2] = j.Words()
		switch j.Here {
		case repository.Present:
			tn = toneGood
		case repository.TagMoved:
			tn = toneAccent
		}
	case ts.descKey == r.key:
		cells[1] = spinnerFrames[m.spinner] + " asking"
	case ts.descErr[r.key] != "":
		cells[1] = "unknown"
		tn = toneWarn
	}
	return cells, tn
}

// tsDetail describes the highlighted row in full, and says what d would do.
func (m *Model) tsDetail(w int, now time.Time) []string {
	const lines = 6
	st := m.st
	ts := &m.ts
	var out []string
	kv := func(k, v string, t tone) {
		for i, part := range wrapWords(v, max(w-11, 10)) {
			label := strings.Repeat(" ", 11)
			if i == 0 {
				label = st.tone(toneDim, fit(k, 11))
			}
			out = append(out, label+st.tone(t, part))
		}
	}
	pad := func() []string {
		if len(out) > lines {
			out = out[:lines]
		}
		for len(out) < lines {
			out = append(out, "")
		}
		return out
	}
	r, ok := m.tsHighlighted()
	if !ok {
		return pad()
	}
	if !r.hit() {
		out = append(out, st.dialogTitle.Render(r.reference())+st.tone(toneDim, "  · not a result"))
		kv("answer", r.note, toneWarn)
		if why := registry.DeleteRefusal(r.repo); why != "" {
			kv("delete", upperFirst(why)+": d sends nothing here.", toneWarn)
		}
		return pad()
	}
	d, kept := ts.browser.Described(r.repo, r.tag)
	who := "anonymously"
	if src := ts.browser.CredentialSource(r.repo); src != "" {
		who = "with the credential from " + src
	}
	switch {
	case kept:
		out = append(out, st.dialogTitle.Render(r.reference())+st.tone(toneDim, "  · described "+humanAge(d.At, now)+" ago · on "+r.repo.Host+" "+who))
		kv("digest", d.Digest, toneNormal)
		j := repository.Hit{Repo: r.repo, Tag: r.tag}.Join(d.Digest, m.snap.Images)
		here := j.Words() + " — " + joinSentence(j, r.repo)
		if j.Here == repository.Absent {
			here = joinSentence(j, r.repo)
		}
		kv("here", here, joinTone(j))
	case ts.descKey == r.key:
		out = append(out, st.dialogTitle.Render(r.reference()))
		kv("digest", spinnerFrames[m.spinner]+" asking "+r.repo.Host+" what the tag names (one request)", toneAccent)
	case ts.descErr[r.key] != "":
		out = append(out, st.dialogTitle.Render(r.reference()))
		kv("digest", "unknown: "+ts.descErr[r.key]+" Enter asks again.", toneWarn)
	default:
		out = append(out, st.dialogTitle.Render(r.reference())+st.tone(toneDim, "  · on "+r.repo.Host+" "+who))
		if ts.quiet {
			kv("digest", "not asked: no manifest is read until a key rests the highlight on a row (↑ ↓, or Enter)", toneDim)
		} else {
			kv("digest", "asked when the highlight rests on the row", toneDim)
		}
	}
	switch why := registry.DeleteRefusal(r.repo); {
	case why != "":
		kv("delete", upperFirst(why)+": d sends nothing here.", toneWarn)
	case m.readOnly:
		kv("delete", "read-only mode: d is refused; the search itself only reads", toneDim)
	default:
		kv("delete", "d deletes the manifest this tag names from "+r.repo.Host+" — after naming the other tags on it, and only when "+r.reference()+" is typed in full", toneDim)
	}
	return pad()
}
