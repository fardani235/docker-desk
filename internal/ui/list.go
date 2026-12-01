package ui

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/fardani235/docker-desk/internal/attention"
	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/escape"
	"github.com/fardani235/docker-desk/internal/live"
	"github.com/fardani235/docker-desk/internal/plan"
)

// row is one line of the List pane. Its key is the object's identity, so the
// highlight follows the object — not the position — across refreshes.
type row struct {
	key   string
	cells []string
	tone  tone
	// name is how messages, titles and dialogs call the row: drawn text,
	// escaped once here (ensureRows) and never again. What is sent or
	// compared is in the fields below, as the daemon gave it.
	name   string
	search string // lower-cased text the filter matches

	containerID string
	state       string
	health      string // as the daemon reports it; "" for none
	imageID     string
	imageRef    string // empty for an untagged image
	volume      string
	networkID   string
	project     string
}

type column struct {
	title string
	min   int  // narrowest useful width
	grow  int  // share of spare width; 0 = fixed
	right bool // right-aligned
	prio  int  // columns with the highest prio are dropped first when narrow
}

// The Containers CPU cell: the percentage, a space, and the shape of the
// recent CPU use. The number keeps the cpuNumW cells it always had and the
// shape takes the rest of the cell: five cells of a cpuCellW cell, three of a
// cpuCellNarrowW one, none of a cpuNumW one (see containerColumns). The
// column does not grow.
const (
	cpuCellW       = 12
	cpuCellNarrowW = 10
	cpuNumW        = 6   // "100.0%"
	cpuShapeLo     = 3   // fewer cells than this draw no shape at all
	cpuAxis        = 100 // the shape's ceiling in percent: 100% = one core
)

var columns = [kindCount][]column{
	KindContainers: {
		{title: "NAME", min: 12, grow: 3},
		{title: "IMAGE", min: 10, grow: 3, prio: 2},
		{title: "STATE", min: 10},
		{title: "CPU", min: cpuCellW, right: true, prio: 1},
		{title: "MEM", min: 8, right: true, prio: 1},
		{title: "STATUS", min: 12, grow: 2, prio: 3},
		{title: "PORTS", min: 10, grow: 2, prio: 4},
	},
	KindImages: {
		{title: "REPOSITORY", min: 14, grow: 4},
		{title: "TAG", min: 8, grow: 2},
		{title: "IMAGE ID", min: 12, prio: 2},
		{title: "SIZE", min: 8, right: true},
		{title: "AGE", min: 5, right: true, prio: 1},
		{title: "USED BY", min: 8, right: true, prio: 3},
		// UPSTREAM is filled only by a check, and is the first to go.
		{title: "UPSTREAM", min: 9, prio: 9},
	},
	KindVolumes: {
		{title: "NAME", min: 16, grow: 4},
		{title: "DRIVER", min: 7, prio: 2},
		{title: "IN USE", min: 14, grow: 1},
		{title: "CREATED", min: 8, right: true, prio: 1},
	},
	KindNetworks: {
		{title: "NAME", min: 14, grow: 3},
		{title: "DRIVER", min: 7},
		{title: "SCOPE", min: 6, prio: 3},
		{title: "CONTAINERS", min: 10, right: true},
		{title: "SUBNET", min: 15, grow: 1, prio: 1},
		{title: "ID", min: 12, prio: 2},
	},
	KindCompose: {
		{title: "PROJECT", min: 14, grow: 3},
		{title: "CONTAINERS", min: 10, right: true},
		{title: "RUNNING", min: 8, right: true},
		{title: "WORKING DIR", min: 12, grow: 3, prio: 1},
	},
}

// Indices of the live cells of a container row, filled at draw time.
const (
	colContainerState = 2
	colContainerCPU   = 3
	colContainerMem   = 4
	colContainerPorts = 6
	// colImageUpstream is the image row's UPSTREAM cell.
	colImageUpstream = 6
)

func stateTone(state string) tone {
	switch state {
	case engine.StateRunning:
		return toneGood
	case engine.StatePaused, engine.StateRestarting, engine.StateRemoving:
		return toneWarn
	case engine.StateDead:
		return toneBad
	case engine.StateCreated, engine.StateExited:
		return toneDim
	}
	return toneNormal
}

// stateCell is the Containers STATE cell: the state and, when the daemon
// reports one, the health beside it — `● running · unhealthy`. A health the
// daemon did not report is never written: a container without a healthcheck
// reads `● running`, not healthy. The short form, for a list too narrow for
// both words, keeps the glyph and says the health instead of the state.
func stateCell(state, health string, short bool) string {
	switch {
	case health == "":
		return stateGlyph(state) + " " + daemonWord(state)
	case short:
		return stateGlyph(state) + " " + healthWord(health)
	}
	return stateGlyph(state) + " " + daemonWord(state) + " · " + healthWord(health)
}

// rowTone is a container row's colour: its state's, or the warning colour
// when the daemon reports a health that is not healthy.
func rowTone(state, health string) tone {
	t := stateTone(state)
	if health != "" && health != attention.HealthHealthy && t != toneBad {
		return toneWarn
	}
	return t
}

func stateGlyph(state string) string {
	switch state {
	case engine.StateRunning:
		return "●"
	case engine.StatePaused:
		return "‖"
	case engine.StateRestarting:
		return "↻"
	case engine.StateExited, engine.StateCreated:
		return "○"
	case engine.StateDead:
		return "✗"
	}
	return "·"
}

func formatPorts(ports []engine.Port) string {
	var parts []string
	seen := map[string]bool{}
	for _, p := range ports {
		var s string
		if p.HostPort != 0 {
			s = fmt.Sprintf("%d→%d/%s", p.HostPort, p.PrivatePort, p.Proto)
		} else {
			s = fmt.Sprintf("%d/%s", p.PrivatePort, p.Proto)
		}
		if !seen[s] {
			seen[s] = true
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " ")
}

// shortImage trims what makes image names long without adding information.
func shortImage(ref string) string {
	if at := strings.Index(ref, "@sha256:"); at >= 0 {
		ref = ref[:at]
	}
	ref = strings.TrimPrefix(ref, "docker.io/library/")
	ref = strings.TrimPrefix(ref, "docker.io/")
	if strings.HasPrefix(ref, "sha256:") {
		return engine.ShortID(ref)
	}
	return ref
}

// ensureRows rebuilds the rows of a kind when the data or the filter changed.
func (m *Model) ensureRows(k Kind) {
	if m.rowsFor[k] == m.dataVersion+1 {
		return
	}
	m.rowsFor[k] = m.dataVersion + 1
	var rows []row
	now := time.Now()
	switch k {
	case KindContainers:
		cs := append([]engine.Container(nil), m.snap.Containers...)
		sort.SliceStable(cs, func(i, j int) bool {
			if cs[i].IsActive() != cs[j].IsActive() {
				return cs[i].IsActive()
			}
			return cs[i].Name < cs[j].Name
		})
		for _, c := range cs {
			// The daemon's strings are drawn as text: a name, an image and
			// a status are its to choose (docs/DECISIONS.md, AT16). A name
			// the daemon itself would accept is unchanged by this.
			name := escape.Name(c.Name)
			rows = append(rows, row{
				key: c.ID, name: name, containerID: c.ID, state: c.State, health: c.Health,
				tone:  rowTone(c.State, c.Health),
				cells: []string{name, escape.Name(shortImage(c.Image)), stateCell(c.State, c.Health, false), "", "", escape.Name(c.Status), escape.Name(formatPorts(c.Ports))},
			})
		}
	case KindImages:
		type irow struct {
			img       engine.Image
			ref       string
			repo, tag string
		}
		var irs []irow
		for _, img := range m.snap.Images {
			refs := img.Refs()
			if len(refs) == 0 {
				irs = append(irs, irow{img: img, repo: "<none>", tag: "<none>"})
				continue
			}
			for _, ref := range refs {
				repo, tag := engine.SplitRef(ref)
				irs = append(irs, irow{img: img, ref: ref, repo: repo, tag: tag})
			}
		}
		sort.SliceStable(irs, func(i, j int) bool {
			if (irs[i].ref == "") != (irs[j].ref == "") {
				return irs[j].ref == ""
			}
			if irs[i].repo != irs[j].repo {
				return irs[i].repo < irs[j].repo
			}
			if irs[i].tag != irs[j].tag {
				return irs[i].tag < irs[j].tag
			}
			return irs[i].img.ID < irs[j].img.ID
		})
		for _, ir := range irs {
			users := len(m.snap.ImageUsers(ir.img))
			used := "-"
			t := toneNormal
			if users > 0 {
				used = fmt.Sprintf("%d ctr", users)
			} else {
				t = toneDim
			}
			if ir.img.Dangling {
				used = "dangling"
			}
			name := escape.Name(ir.ref)
			if name == "" {
				name = "<untagged> " + escID(ir.img.ID)
			}
			rows = append(rows, row{
				key: ir.img.ID + "|" + ir.ref, name: name, imageID: ir.img.ID, imageRef: ir.ref, tone: t,
				cells: []string{escape.Name(ir.repo), escape.Name(ir.tag), escID(ir.img.ID), humanBytes(ir.img.Size), humanAge(ir.img.Created, now), used, ""},
			})
		}
	case KindVolumes:
		vs := append([]engine.Volume(nil), m.snap.Volumes...)
		sort.SliceStable(vs, func(i, j int) bool {
			if vs[i].Anonymous() != vs[j].Anonymous() {
				return vs[j].Anonymous()
			}
			return vs[i].Name < vs[j].Name
		})
		for _, v := range vs {
			users := m.snap.VolumeUsers(v.Name)
			use, t := "unused", toneDim
			if len(users) > 0 {
				use, t = fmt.Sprintf("%d ctr", len(users)), toneNormal
				if len(users) == 1 {
					use = escape.Name(users[0].Name)
				}
			}
			name := v.Name
			if len(name) == 64 {
				name = name[:12] + "…"
			}
			name = escape.Name(name)
			if v.Anonymous() {
				name += " (anonymous)"
			}
			created := "-"
			if ts, err := time.Parse(time.RFC3339, v.CreatedAt); err == nil {
				created = humanAge(ts, now)
			}
			rows = append(rows, row{
				key: v.Name, name: escape.Name(v.Name), volume: v.Name, tone: t,
				cells: []string{name, escape.Name(v.Driver), use, created},
			})
		}
	case KindNetworks:
		ns := append([]engine.Network(nil), m.snap.Networks...)
		sort.SliceStable(ns, func(i, j int) bool { return ns[i].Name < ns[j].Name })
		for _, n := range ns {
			users := len(m.snap.NetworkUsers(n))
			t := toneNormal
			if users == 0 && !n.Predefined() {
				t = toneDim
			}
			rows = append(rows, row{
				key: n.ID, name: escape.Name(n.Name), networkID: n.ID, tone: t,
				cells: []string{escape.Name(n.Name), escape.Name(n.Driver), escape.Name(n.Scope), fmt.Sprintf("%d", users), escJoin(n.Subnets, ","), escID(n.ID)},
			})
		}
	case KindCompose:
		for _, p := range m.projects {
			t := toneGood
			if p.Running == 0 {
				t = toneDim
			} else if p.Running < len(p.Containers) {
				t = toneWarn
			}
			rows = append(rows, row{
				key: p.Name, name: escape.Name(p.Name), project: p.Name, tone: t,
				cells: []string{escape.Name(p.Name), fmt.Sprintf("%d", len(p.Containers)), fmt.Sprintf("%d", p.Running), escape.Name(p.WorkingDir)},
			})
		}
	}

	// The selection follows its objects: each mark is refreshed from the
	// new data, and the marks of objects that are gone go with them. Only a
	// list that loaded can say what is gone.
	marks := m.marks[k]
	reconcile := len(marks) > 0 && m.loaded[listOf(k)]
	present := map[string]bool{}

	needle := strings.ToLower(strings.TrimSpace(m.filter[k]))
	out := rows[:0]
	for i, r := range rows {
		r.search = strings.ToLower(strings.Join(r.cells, " "))
		if _, marked := marks[r.key]; reconcile && marked {
			marks[r.key] = mark{r: r, pos: i}
			present[r.key] = true
		}
		if needle == "" || strings.Contains(r.search, needle) {
			out = append(out, r)
		}
	}
	if reconcile {
		for key := range marks {
			if !present[key] {
				delete(marks, key)
			}
		}
	}
	m.rows[k] = out

	// Keep the highlight on the same object; if it is gone, on the nearest row.
	s := &m.sel[k]
	found := false
	if s.key != "" {
		for i, r := range out {
			if r.key == s.key {
				s.idx, found = i, true
				break
			}
		}
	}
	if !found {
		s.idx = clamp(s.idx, 0, len(out)-1)
		if len(out) > 0 {
			s.key = out[s.idx].key
		} else {
			s.key = ""
		}
	}
}

// invalidateRows forces a rebuild (after a filter change).
func (m *Model) invalidateRows(k Kind) { m.rowsFor[k] = 0 }

func (m *Model) currentRow() (row, bool) {
	rows := m.rows[m.kind]
	s := m.sel[m.kind]
	if s.idx < 0 || s.idx >= len(rows) {
		return row{}, false
	}
	return rows[s.idx], true
}

func (m *Model) moveSelection(delta int) {
	rows := m.rows[m.kind]
	if len(rows) == 0 {
		return
	}
	s := &m.sel[m.kind]
	s.idx = clamp(s.idx+delta, 0, len(rows)-1)
	s.key = rows[s.idx].key
}

func (m *Model) selectIndex(i int) {
	rows := m.rows[m.kind]
	if len(rows) == 0 {
		return
	}
	s := &m.sel[m.kind]
	s.idx = clamp(i, 0, len(rows)-1)
	s.key = rows[s.idx].key
}

// selectable reports whether the rows of a kind can be selected as a set.
// A compose project is already a set of containers; its actions are not
// applied to several projects at once.
func selectable(k Kind) bool { return k != KindCompose }

// toggleMark adds the highlighted row to its kind's selection, or takes it
// out again.
func (m *Model) toggleMark() {
	k := m.kind
	if !selectable(k) {
		m.setStatus(toneWarn, kindNames[k]+" cannot be selected as a set: each project is acted on as a whole.")
		return
	}
	r, ok := m.currentRow()
	if !ok {
		return
	}
	if m.marks[k] == nil {
		m.marks[k] = map[string]mark{}
	}
	if _, marked := m.marks[k][r.key]; marked {
		delete(m.marks[k], r.key)
		return
	}
	m.marks[k][r.key] = mark{r: r, pos: m.sel[k].idx}
	m.invalidateRows(k) // positions are reconciled against the whole list
}

// markAll selects every row the filter lets through.
func (m *Model) markAll() {
	k := m.kind
	if !selectable(k) {
		m.setStatus(toneWarn, kindNames[k]+" cannot be selected as a set: each project is acted on as a whole.")
		return
	}
	if len(m.rows[k]) == 0 {
		return
	}
	if m.marks[k] == nil {
		m.marks[k] = map[string]mark{}
	}
	for i, r := range m.rows[k] {
		if _, marked := m.marks[k][r.key]; !marked {
			m.marks[k][r.key] = mark{r: r, pos: i}
		}
	}
	m.invalidateRows(k)
}

// clearMarks empties a kind's selection and reports whether there was one.
func (m *Model) clearMarks(k Kind) bool {
	n := len(m.marks[k])
	m.marks[k] = nil
	return n > 0
}

// markedRows returns a kind's selection in list order — including marked
// rows the filter currently hides: the selection is what was marked, and the
// confirmation lists every one of them.
func (m *Model) markedRows(k Kind) []row {
	if len(m.marks[k]) == 0 {
		return nil
	}
	ms := make([]mark, 0, len(m.marks[k]))
	for _, mk := range m.marks[k] {
		ms = append(ms, mk)
	}
	sort.Slice(ms, func(i, j int) bool {
		if ms[i].pos != ms[j].pos {
			return ms[i].pos < ms[j].pos
		}
		return ms[i].r.key < ms[j].r.key
	})
	out := make([]row, len(ms))
	for i, mk := range ms {
		out[i] = mk.r
	}
	return out
}

// member is how the planner finds a row's object.
func (r row) member() plan.Member {
	switch {
	case r.containerID != "":
		return plan.Member{ID: r.containerID, Name: r.name}
	case r.imageID != "":
		return plan.Member{ID: r.imageID, Ref: r.imageRef, Name: r.name}
	case r.volume != "":
		return plan.Member{ID: r.volume, Name: r.name}
	case r.networkID != "":
		return plan.Member{ID: r.networkID, Name: r.name}
	}
	return plan.Member{ID: r.key, Name: r.name}
}

// kindCount returns how many objects of a kind exist (unfiltered).
func (m *Model) countOf(k Kind) (n int, known bool) {
	switch k {
	case KindContainers:
		return len(m.snap.Containers), m.loaded[listContainers]
	case KindImages:
		return len(m.snap.Images), m.loaded[listImages]
	case KindVolumes:
		return len(m.snap.Volumes), m.loaded[listVolumes]
	case KindNetworks:
		return len(m.snap.Networks), m.loaded[listNetworks]
	case KindCompose:
		return len(m.projects), m.loaded[listContainers]
	}
	return 0, false
}

func listOf(k Kind) int {
	switch k {
	case KindImages:
		return listImages
	case KindVolumes:
		return listVolumes
	case KindNetworks:
		return listNetworks
	}
	return listContainers
}

var emptyText = [kindCount]string{
	KindContainers: "No containers on this daemon.",
	KindImages:     "No images on this daemon.",
	KindVolumes:    "No volumes on this daemon.",
	KindNetworks:   "No networks on this daemon.",
	KindCompose:    "No compose projects found: no container carries the com.docker.compose.project label.",
}

// layoutColumns decides which columns fit in w cells and how wide each is.
func layoutColumns(cols []column, w int) (idx []int, widths []int) {
	const gap = 2
	keep := make([]bool, len(cols))
	for i := range keep {
		keep[i] = true
	}
	need := func() int {
		n, total := 0, 0
		for i, c := range cols {
			if keep[i] {
				total += c.min
				n++
			}
		}
		return total + gap*(n-1)
	}
	for need() > w {
		drop, worst := -1, 0
		for i, c := range cols {
			if keep[i] && c.prio > worst {
				drop, worst = i, c.prio
			}
		}
		if drop < 0 {
			break
		}
		keep[drop] = false
	}
	spare := w - need()
	grow := 0
	for i, c := range cols {
		if keep[i] {
			grow += c.grow
		}
	}
	for i, c := range cols {
		if !keep[i] {
			continue
		}
		cw := c.min
		if spare > 0 && grow > 0 && c.grow > 0 {
			cw += spare * c.grow / grow
		}
		idx = append(idx, i)
		widths = append(widths, cw)
	}
	return idx, widths
}

// renderList draws the List pane's content: w×h cells.
func (m *Model) renderList(w, h int, focused bool) []string {
	k := m.kind
	li := listOf(k)
	lines := make([]string, 0, h)

	if !m.loaded[li] {
		if m.listErr[li] != "" {
			lines = append(lines, m.st.tone(toneBad, "Could not load "+strings.ToLower(kindNames[k])+":"))
			lines = append(lines, wrapLine(m.st.tone(toneBad, m.listErr[li]), w)...)
			lines = append(lines, m.st.tone(toneDim, "Retrying automatically. Press r to retry now."))
			return lines
		}
		return append(lines, m.st.tone(toneDim, "Loading…"))
	}

	rows := m.rows[k]
	if m.listErr[li] != "" {
		lines = append(lines, m.st.tone(toneBad, fit("▲ stale list — refresh failed: "+m.listErr[li], w)))
		h--
	}
	if len(rows) == 0 {
		if m.filter[k] != "" {
			return append(lines, m.st.tone(toneDim, fmt.Sprintf("Nothing matches the filter %q. Esc clears it.", m.filter[k])))
		}
		return append(lines, wrapLine(m.st.tone(toneDim, emptyText[k]), w)...)
	}

	const cursorW = 2
	cols := columns[k]
	if k == KindImages && !m.up.checker.Any() {
		// UPSTREAM appears once a check has answered: until then the list
		// is the CLI's, column for column, and no width goes to blanks.
		cols = cols[:colImageUpstream]
	}
	shortState := false
	if k == KindContainers {
		// The STATE column is as wide as its widest cell — a health word
		// makes it longer. When that width would cost the list a column it
		// otherwise has room for, the short form is drawn instead. The CPU
		// cell is as wide as the list can afford: see containerColumns.
		cols, shortState = containerColumns(cols, rows, w-cursorW)
	}
	idx, widths := layoutColumns(cols, w-cursorW)
	cpuW := 0
	for ci := range idx {
		if k == KindContainers && idx[ci] == colContainerCPU {
			cpuW = widths[ci]
		}
	}
	cell := func(text string, ci int) string {
		if cols[idx[ci]].right {
			return fitRight(text, widths[ci])
		}
		return fit(text, widths[ci])
	}
	var hdr strings.Builder
	hdr.WriteString(strings.Repeat(" ", cursorW))
	for ci := range idx {
		if ci > 0 {
			hdr.WriteString("  ")
		}
		hdr.WriteString(cell(cols[idx[ci]].title, ci))
	}
	lines = append(lines, m.st.colHeader.Render(hdr.String()))

	visible := h - 1
	if visible < 1 {
		visible = 1
	}
	m.listHeight = visible
	s := &m.sel[k]
	if s.idx < s.off {
		s.off = s.idx
	}
	if s.idx >= s.off+visible {
		s.off = s.idx - visible + 1
	}
	s.off = clamp(s.off, 0, max(len(rows)-visible, 0))

	for i := s.off; i < len(rows) && i < s.off+visible; i++ {
		r := rows[i]
		cells := r.cells
		if k == KindContainers {
			cells = append([]string(nil), r.cells...)
			cells[colContainerCPU], cells[colContainerMem] = m.liveCells(r, cpuW)
			if shortState {
				cells[colContainerState] = stateCell(r.state, r.health, true)
			}
		}
		if k == KindImages && len(cells) > colImageUpstream {
			cells = append([]string(nil), r.cells...)
			cells[colImageUpstream] = m.upstreamCell(r)
		}
		var sb strings.Builder
		for ci := range idx {
			if ci > 0 {
				sb.WriteString("  ")
			}
			sb.WriteString(cell(cells[idx[ci]], ci))
		}
		text := sb.String()
		m.recordRow(len(lines), hitListRow, PaneList, i, int(k), r.key)
		// The gutter: the highlight's cursor, then the selection's marker.
		_, marked := m.marks[k][r.key]
		gutter := "  "
		switch {
		case i == s.idx && marked:
			gutter = "▸✓"
		case i == s.idx:
			gutter = "▸ "
		case marked:
			gutter = " ✓"
		}
		switch {
		case i == s.idx && focused:
			lines = append(lines, m.st.selected.Render(gutter+text))
		case i == s.idx:
			lines = append(lines, m.st.selectedDim.Render(gutter+text))
		case marked:
			lines = append(lines, m.st.tone(toneAccent, gutter+text))
		default:
			lines = append(lines, gutter+m.st.tone(r.tone, text))
		}
	}
	return lines
}

// stateNameRoom is the NAME width the full STATE cell must leave: below it,
// the health takes the state's place instead of the name's room.
const stateNameRoom = 16

// stateColumns returns the Containers columns with STATE sized for the rows'
// cells, and whether the short form of the cell is to be drawn. The full
// form — `● running · unhealthy` — is drawn only where it costs the list
// nothing it had: no column, and a NAME column still stateNameRoom wide.
// Everywhere else the short form keeps the layout the list always had.
func stateColumns(cols []column, rows []row, w int) ([]column, bool) {
	return stateWidthsOf(cols, rows).columns(cols, w)
}

// stateWidths is what the rows ask of the STATE column: the width of its
// widest cell in the full and in the short form, and whether any row has a
// health at all.
type stateWidths struct {
	full, short int
	health      bool
}

func stateWidthsOf(cols []column, rows []row) stateWidths {
	sw := stateWidths{full: cols[colContainerState].min, short: cols[colContainerState].min}
	for _, r := range rows {
		sw.health = sw.health || r.health != ""
		sw.full = max(sw.full, ansi.StringWidth(stateCell(r.state, r.health, false)))
		sw.short = max(sw.short, ansi.StringWidth(stateCell(r.state, r.health, true)))
	}
	return sw
}

func (sw stateWidths) columns(cols []column, w int) ([]column, bool) {
	if !sw.health {
		// No health anywhere: the list is laid out as it always was.
		return cols, false
	}
	with := func(min int) []column {
		out := append([]column(nil), cols...)
		out[colContainerState].min = min
		return out
	}
	wide, narrow := with(sw.full), with(sw.short)
	iw, ww := layoutColumns(wide, w)
	in, _ := layoutColumns(narrow, w)
	if len(iw) == len(in) && len(iw) > 0 && iw[0] == 0 && ww[0] >= stateNameRoom {
		return wide, false
	}
	return narrow, true
}

// containerColumns decides the Containers columns for w cells: how wide the
// CPU cell is, and (stateColumns) whether the STATE cell is the short form.
//
// The shape of the CPU use is drawn where it costs the list nothing it had
// with the bare number, the full health word included. One column may give
// way to it: PORTS, the first the layout drops anyway and the one Info
// repeats. So, in order: the wide cell, then the narrow one, at no cost;
// then each of them at the cost of PORTS; and failing all four the number
// alone, in the six cells it always had.
func containerColumns(cols []column, rows []row, w int) ([]column, bool) {
	sw := stateWidthsOf(cols, rows)
	try := func(cpu int) (out []column, short bool, kept uint) {
		c := append([]column(nil), cols...)
		c[colContainerCPU].min = cpu
		out, short = sw.columns(c, w)
		idx, _ := layoutColumns(out, w)
		for _, i := range idx {
			kept |= 1 << uint(i)
		}
		return out, short, kept
	}
	base, baseShort, had := try(cpuNumW)
	if had&(1<<colContainerCPU) == 0 {
		return base, baseShort // no CPU column at all
	}
	for _, spare := range []uint{0, 1 << colContainerPorts} {
		for _, cpu := range []int{cpuCellW, cpuCellNarrowW} {
			if out, short, kept := try(cpu); short == baseShort && kept|spare == had|spare {
				return out, short
			}
		}
	}
	return base, baseShort
}

// liveCells returns the CPU and memory cells of a container row, for a CPU
// cell cpuW wide.
func (m *Model) liveCells(r row, cpuW int) (cpu, mem string) {
	if r.state != engine.StateRunning {
		return "", ""
	}
	st := m.hub.Stats(r.containerID)
	switch {
	case !st.Collected:
		return "n/c", "n/c" // beyond the statistics stream cap
	case !st.HasSample:
		return "…", "…"
	case st.Stale || st.Ended:
		return "?", "?"
	}
	return cpuCell(st.Latest.CPUPercent, m.hub.StatsHistory(r.containerID, live.StatsHistory), cpuW), humanIEC(st.Latest.MemUsed)
}

// cpuCell is the percentage and, beside it, the shape of the CPU use over
// the statistics window (hist, oldest first) in a cell w wide: the window
// bucketed by maximum, on the 0 to 100% axis every row shares, so that the
// busier row draws higher. The number wins the width: a number wider than
// cpuNumW takes its cells from the shape, and below cpuShapeLo cells no
// shape is drawn at all.
func cpuCell(percent float64, hist []live.Sample, w int) string {
	text := cpuPercent(percent)
	room := min(w-cpuNumW-1, w-ansi.StringWidth(text)-1)
	if room < cpuShapeLo || len(hist) == 0 || text == "?" {
		return text
	}
	cpu := make([]float64, len(hist))
	for i, x := range hist {
		cpu[i] = x.CPUPercent
	}
	return text + " " + sparkline(buckets(cpu, room), room, cpuAxis)
}

// cpuPercent prints a CPU percentage; see percentText.
func cpuPercent(v float64) string { return percentText(v) }

// percentMax is the largest percentage printed as a number. No container
// reaches it; a daemon that reports more is not telling a figure, and the
// digits of one would push everything else off the line.
const percentMax = 99999.9

// percentText prints a percentage with its unit. What is not a number a
// container can use — a NaN, an infinity, a negative value — is not printed
// as one, and a value beyond percentMax is said to be beyond it.
func percentText(v float64) string {
	switch {
	case math.IsNaN(v) || math.IsInf(v, 0) || v < 0:
		return "?"
	case v > percentMax:
		return ">99999%"
	}
	return fmt.Sprintf("%.1f%%", v)
}

func (m *Model) listTitle() (title, right string) {
	k := m.kind
	n, known := m.countOf(k)
	title = fmt.Sprintf("2 %s", kindNames[k])
	if known {
		shown := len(m.rows[k])
		if m.filter[k] != "" {
			title += fmt.Sprintf(" (%d of %d)", shown, n)
		} else if k == KindImages && shown != n {
			title += fmt.Sprintf(" (%d, %d refs)", n, shown)
		} else {
			title += fmt.Sprintf(" (%d)", n)
		}
	}
	if n := len(m.marks[k]); n > 0 {
		title += fmt.Sprintf(" - %d selected", n)
	}
	switch {
	case m.filtering:
		right = escInput(m.filterIn.View())
	case m.filter[k] != "":
		right = "filter: " + m.filter[k]
	}
	if k == KindContainers {
		// The ambient count, in the longest form the border has room for
		// beside the title and the filter.
		room := computeLayout(m.width, m.height).list.w - 7 - ansi.StringWidth(title)
		if right != "" {
			room -= ansi.StringWidth(right) + 4
		}
		title += cueTitle(m.attentionCue(), room)
	}
	return title, right
}

// renderKinds draws the Kinds pane.
func (m *Model) renderKinds(w, h int, focused bool) []string {
	lines := make([]string, 0, h)
	for k := Kind(0); k < kindCount; k++ {
		count := "…"
		if n, known := m.countOf(k); known {
			count = fmt.Sprintf("%d", n)
		}
		nameW := w - 2 - len(count) - 1
		text := fit(kindNames[k], nameW) + " " + count
		m.recordRow(len(lines), hitKindRow, PaneKinds, int(k), 0, "")
		switch {
		case k == m.kind && focused:
			lines = append(lines, m.st.selected.Render("▸ "+text))
		case k == m.kind:
			lines = append(lines, m.st.selectedDim.Render("▸ "+text))
		default:
			lines = append(lines, "  "+text)
		}
	}
	if h >= int(kindCount)+5 && m.loaded[listContainers] {
		var running, paused, stopped int
		for _, c := range m.snap.Containers {
			switch c.State {
			case engine.StateRunning, engine.StateRestarting:
				running++
			case engine.StatePaused:
				paused++
			default:
				stopped++
			}
		}
		lines = append(lines, "")
		lines = append(lines, m.st.tone(toneGood, fit(fmt.Sprintf("  ● %d running", running), w)))
		if paused > 0 {
			lines = append(lines, m.st.tone(toneWarn, fit(fmt.Sprintf("  ‖ %d paused", paused), w)))
		}
		lines = append(lines, m.st.tone(toneDim, fit(fmt.Sprintf("  ○ %d stopped", stopped), w)))
		if n := m.attentionCue(); n > 0 {
			// Dead, restarting and unhealthy: what the list alone is sure
			// of. The view reads exit codes and restarts too, and says so.
			verb := "need"
			if n == 1 {
				verb = "needs"
			}
			lines = append(lines, m.st.tone(toneWarn, fit(fmt.Sprintf("  ▲ %d %s you", n, verb), w)))
			lines = append(lines, m.st.tone(toneDim, fit("    "+keyAttention+" reads more", w)))
		}
	}
	return lines
}

// projectByName returns a compose project from the current data.
func (m *Model) projectByName(name string) (plan.Project, bool) {
	for _, p := range m.projects {
		if p.Name == name {
			return p, true
		}
	}
	return plan.Project{}, false
}
