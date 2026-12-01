package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/live"
	"github.com/fardani235/docker-desk/internal/plan"
	"github.com/fardani235/docker-desk/internal/search"
)

// Details tabs.
const (
	tabInfo    = "Info"
	tabLogs    = "Logs"
	tabStats   = "Stats"
	tabInspect = "Inspect"
)

// Layers is appended to the Images tabs: no existing tab's position changes
// (docs/DECISIONS.md, LY8).
var kindTabs = [kindCount][]string{
	KindContainers: {tabInfo, tabChanges, tabLogs, tabStats, tabProcesses, tabInspect},
	KindImages:     {tabInfo, tabInspect, tabFindings, tabUpstream, tabLayers},
	KindVolumes:    {tabInfo, tabInspect},
	KindNetworks:   {tabInfo, tabInspect},
	KindCompose:    {tabInfo, tabDeclared},
}

func (m *Model) tabName() string {
	tabs := kindTabs[m.kind]
	return tabs[clamp(m.tab[m.kind], 0, len(tabs)-1)]
}

func (m *Model) cycleTab(delta int) {
	n := len(kindTabs[m.kind])
	m.tab[m.kind] = ((m.tab[m.kind]+delta)%n + n) % n
}

// textView is a scrollable block of static text (info, inspect, job output,
// help). Lines are wrapped lazily for the width it is drawn at.
//
// A view in the Details pane can also hold a find (search.go): its matches
// are kept for the lines they were found in, and a jump to one is a pending
// seek that render resolves once the rows exist for the width it draws at.
type textView struct {
	lines   []string
	wrapped []string
	wrapW   int
	wrap    bool
	off     int

	ver      uint64 // changes whenever set is given different lines
	rowLine  []int  // per wrapped row: the source line it belongs to
	rowStart []int  // per wrapped row: where it starts in its stripped source line
	lineRow  []int  // per source line: its first wrapped row
	find     textFind
}

// set replaces the text. Views redrawn every frame (Info, Processes,
// Changes) pass the same lines again and again; those change nothing, so
// that neither the wrapping nor a find is redone for them.
func (v *textView) set(lines []string) {
	if slices.Equal(lines, v.lines) && (lines == nil) == (v.lines == nil) {
		return
	}
	v.lines = lines
	v.wrapW = -1
	v.ver++
}

func (v *textView) layout(w int) {
	if v.wrapW == w {
		return
	}
	v.wrapW = w
	v.wrapped = v.wrapped[:0]
	v.rowLine, v.rowStart, v.lineRow = v.rowLine[:0], v.rowStart[:0], v.lineRow[:0]
	for i, l := range v.lines {
		v.lineRow = append(v.lineRow, len(v.wrapped))
		parts := []string{l}
		if v.wrap {
			parts = wrapLine(l, w)
		}
		at := 0
		for _, p := range parts {
			v.wrapped = append(v.wrapped, p)
			v.rowLine = append(v.rowLine, i)
			v.rowStart = append(v.rowStart, at)
			at += len(search.Strip(p))
		}
	}
}

func (v *textView) toggleWrap() {
	v.wrap = !v.wrap
	v.wrapW = -1
}

func (v *textView) render(w, h int) []string {
	v.layout(w)
	v.resolveFind(h)
	v.off = clamp(v.off, 0, max(len(v.wrapped)-h, 0))
	end := min(v.off+h, len(v.wrapped))
	return v.markRows(v.off, end)
}

func (v *textView) scroll(delta int) { v.off = max(v.off+delta, 0) }

// position describes where the view is, for a pane title.
func (v *textView) position(h int) string {
	if len(v.wrapped) <= h {
		return ""
	}
	return fmt.Sprintf("%d–%d of %d", v.off+1, min(v.off+h, len(v.wrapped)), len(v.wrapped))
}

// detailState is the inspect result for the highlighted object.
type detailState struct {
	key     string // kind:identity the data belongs to
	loading bool
	err     string
	seq     uint64

	container *engine.ContainerDetail
	image     *engine.ImageDetail
	volume    *engine.VolumeDetail
	network   *engine.NetworkDetail
}

type detailMsg struct {
	key string
	seq uint64
	err error

	container *engine.ContainerDetail
	image     *engine.ImageDetail
	volume    *engine.VolumeDetail
	network   *engine.NetworkDetail
}

// currentDetailKey identifies what the Details pane should describe.
func (m *Model) currentDetailKey() string {
	r, ok := m.currentRow()
	if !ok {
		return ""
	}
	return fmt.Sprintf("%d:%s", m.kind, r.key)
}

// loadDetail fetches the inspect document for the highlighted object.
func (m *Model) loadDetail() tea.Cmd {
	key := m.wantDetail
	if key != m.detail.key {
		m.detail = detailState{key: key, seq: m.detail.seq}
		m.inspect.set(nil)
	}
	r, ok := m.currentRow()
	if !ok || key == "" || m.kind == KindCompose {
		m.detail.loading = false
		return nil
	}
	m.detail.loading = true
	m.detail.seq++
	seq := m.detail.seq
	eng, kind := m.eng, m.kind
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		msg := detailMsg{key: key, seq: seq}
		switch kind {
		case KindContainers:
			d, err := eng.InspectContainer(ctx, r.containerID)
			msg.container, msg.err = &d, err
		case KindImages:
			d, err := eng.InspectImage(ctx, r.imageID)
			msg.image, msg.err = &d, err
		case KindVolumes:
			d, err := eng.InspectVolume(ctx, r.volume)
			msg.volume, msg.err = &d, err
		case KindNetworks:
			d, err := eng.InspectNetwork(ctx, r.networkID)
			msg.network, msg.err = &d, err
		}
		return msg
	}
}

func (m *Model) onDetail(msg detailMsg) {
	if msg.key != m.detail.key || msg.seq != m.detail.seq {
		return // for an object that is no longer highlighted
	}
	m.detail.loading = false
	if msg.err != nil {
		if engine.IsNotFound(msg.err) {
			// It was removed while shown. The list refresh that follows the
			// engine's event moves the highlight; no error is raised.
			m.detail.err = "This object no longer exists."
			m.pending |= live.DirtyAll
		} else {
			m.detail.err = escErr(msg.err)
		}
		return
	}
	m.detail.err = ""
	var raw []byte
	switch {
	case msg.container != nil:
		m.detail.container, raw = msg.container, msg.container.Raw
	case msg.image != nil:
		m.detail.image, raw = msg.image, msg.image.Raw
	case msg.volume != nil:
		m.detail.volume, raw = msg.volume, msg.volume.Raw
	case msg.network != nil:
		m.detail.network, raw = msg.network, msg.network.Raw
	}
	var pretty bytes.Buffer
	if json.Indent(&pretty, raw, "", "  ") == nil {
		off := m.inspect.off
		// The daemon's document, line by line, as text (jsonText).
		lines := strings.Split(pretty.String(), "\n")
		for i, l := range lines {
			lines[i] = jsonText(l)
		}
		m.inspect.set(lines)
		m.inspect.off = off
	}
}

// ---- Info ----------------------------------------------------------------------------

type kv struct{ k, v string }

func kvLines(pairs []kv, st styles) []string {
	w := 0
	for _, p := range pairs {
		if p.k != "" && len(p.k) > w {
			w = len(p.k)
		}
	}
	out := make([]string, 0, len(pairs))
	for _, p := range pairs {
		switch {
		case p.k == "" && p.v == "":
			out = append(out, "")
		case p.k == "":
			out = append(out, p.v)
		default:
			out = append(out, st.tone(toneDim, fit(p.k, w))+"  "+p.v)
		}
	}
	return out
}

// labelsSorted is a daemon's labels as drawn lines, `key=value`, in the
// order of their keys as the daemon sent them. A key and a value are each
// the daemon's to choose: each is escaped, and the `=` between them is the
// desk's.
func labelsSorted(m map[string]string, skipPrefix string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		if skipPrefix != "" && strings.HasPrefix(k, skipPrefix) {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if v := m[k]; v == "" {
			out = append(out, esc(k))
		} else {
			out = append(out, esc(k)+"="+esc(v))
		}
	}
	return out
}

func section(st styles, title string) kv {
	return kv{v: st.tone(toneAccent, title)}
}

func (m *Model) infoLines() []string {
	r, ok := m.currentRow()
	if !ok {
		return []string{m.st.tone(toneDim, "Nothing highlighted.")}
	}
	st := m.st
	var p []kv
	now := time.Now()
	switch m.kind {
	case KindContainers:
		var c engine.Container
		for _, x := range m.snap.Containers {
			if x.ID == r.containerID {
				c = x
			}
		}
		d := m.detail.container
		// Every value below is the daemon's: escaped, then given its
		// tone. What a tone or a glyph is chosen by is the raw value.
		p = append(p,
			kv{"Name", esc(c.Name)},
			kv{"ID", escID(c.ID)},
			kv{"Image", esc(c.Image)},
			kv{"State", st.tone(stateTone(c.State), stateGlyph(c.State)+" "+esc(c.State)) + "   " + esc(c.Status)},
		)
		if c.Health != "" {
			t := toneGood
			if c.Health != "healthy" {
				t = toneWarn
			}
			p = append(p, kv{"Health", st.tone(t, esc(c.Health))})
		}
		if proj := c.Project(); proj != "" {
			p = append(p, kv{"Compose", esc(proj) + " / " + esc(c.Service())})
		}
		if d != nil && d.ID == c.ID {
			p = append(p, kv{"Started", timeOrDash(d.StartedAt)})
			if !d.FinishedAt.IsZero() {
				exit := fmt.Sprintf("%s   exit code %d", timeOrDash(d.FinishedAt), d.ExitCode)
				if d.ExitCode != 0 {
					exit = st.tone(toneBad, exit)
				}
				p = append(p, kv{"Finished", exit})
			}
			if d.OOMKilled {
				p = append(p, kv{"", st.tone(toneBad, "Killed by the kernel: out of memory.")})
			}
			if d.Error != "" {
				p = append(p, kv{"Error", st.tone(toneBad, esc(d.Error))})
			}
			cmd := strings.Join(append(append([]string{}, d.Entrypoint...), d.Cmd...), " ")
			if cmd == "" {
				cmd = strings.TrimSpace(d.Path + " " + strings.Join(d.Args, " "))
			}
			p = append(p,
				kv{"Command", esc(cmd)},
				kv{"Restart", fmt.Sprintf("%s (restarted %d×)", esc(d.RestartPolicy), d.RestartCount)},
			)
			if d.WorkingDir != "" {
				p = append(p, kv{"Workdir", esc(d.WorkingDir)})
			}
			if d.User != "" {
				p = append(p, kv{"User", esc(d.User)})
			}
			extra := fmt.Sprintf("tty=%v  privileged=%v  env vars=%d", d.TTY, d.Privileged, d.EnvCount)
			p = append(p, kv{"Runtime", extra}, kv{"Created", timeOrDash(d.Created)})
		} else {
			p = append(p, kv{"Command", esc(c.Command)}, kv{"Created", timeOrDash(c.Created)})
		}
		ports := c.Ports
		if d != nil && d.ID == c.ID && len(d.Ports) > 0 {
			ports = d.Ports
		}
		p = append(p, kv{}, section(st, "Ports"))
		if len(ports) == 0 {
			p = append(p, kv{v: st.tone(toneDim, "  none")})
		}
		for _, port := range ports {
			if port.HostPort != 0 {
				ip := port.HostIP
				if ip == "" {
					ip = "*"
				}
				p = append(p, kv{v: fmt.Sprintf("  %s:%d → %d/%s", esc(ip), port.HostPort, port.PrivatePort, esc(port.Proto))})
			} else {
				p = append(p, kv{v: fmt.Sprintf("  %d/%s  (not published)", port.PrivatePort, esc(port.Proto))})
			}
		}
		nets := c.Networks
		if d != nil && d.ID == c.ID && len(d.Networks) > 0 {
			nets = d.Networks
		}
		p = append(p, kv{}, section(st, "Networks"))
		if len(nets) == 0 {
			p = append(p, kv{v: st.tone(toneDim, "  none")})
		}
		for _, n := range nets {
			line := "  " + esc(n.Network)
			if n.IP != "" {
				line += "  " + esc(n.IP)
				if n.Gateway != "" {
					line += "  gw " + esc(n.Gateway)
				}
			} else {
				line += st.tone(toneDim, "  (no address: not running)")
			}
			p = append(p, kv{v: line})
		}
		mounts := c.Mounts
		p = append(p, kv{}, section(st, "Mounts"))
		if len(mounts) == 0 {
			p = append(p, kv{v: st.tone(toneDim, "  none")})
		}
		for _, mt := range mounts {
			src := mt.Source
			if mt.Type == "volume" {
				src = mt.Name
				if len(src) == 64 {
					src = src[:12] + "…"
				}
			}
			mode := "rw"
			if !mt.RW {
				mode = "ro"
			}
			p = append(p, kv{v: fmt.Sprintf("  %-6s %s → %s (%s)", esc(mt.Type), esc(src), esc(mt.Destination), mode)})
		}
		if ls := labelsSorted(c.Labels, "com.docker.compose."); len(ls) > 0 {
			p = append(p, kv{}, section(st, "Labels"))
			for _, l := range ls {
				p = append(p, kv{v: "  " + l})
			}
		}

	case KindImages:
		var img engine.Image
		for _, x := range m.snap.Images {
			if x.ID == r.imageID {
				img = x
			}
		}
		p = append(p,
			kv{"Reference", r.name},
			kv{"ID", escID(img.ID)},
			kv{"Size", humanBytes(img.Size)},
			kv{"Created", timeOrDash(img.Created) + "  (" + humanAge(img.Created, now) + " ago)"},
		)
		if img.Dangling {
			p = append(p, kv{"", st.tone(toneWarn, "Dangling: untagged and not referenced by another image.")})
		}
		if d := m.detail.image; d != nil && d.ID == img.ID {
			p = append(p, kv{"Platform", esc(d.OS) + "/" + esc(d.Architecture)}, kv{"Layers", fmt.Sprintf("%d", d.Layers)})
			if cmd := strings.Join(append(append([]string{}, d.Entrypoint...), d.Cmd...), " "); cmd != "" {
				p = append(p, kv{"Command", esc(cmd)})
			}
			if d.WorkingDir != "" {
				p = append(p, kv{"Workdir", esc(d.WorkingDir)})
			}
			if d.User != "" {
				p = append(p, kv{"User", esc(d.User)})
			}
			if len(d.ExposedPorts) > 0 {
				p = append(p, kv{"Exposes", escJoin(d.ExposedPorts, " ")})
			}
		}
		p = append(p, kv{}, section(st, "References"))
		refs := img.Refs()
		if len(refs) == 0 {
			p = append(p, kv{v: st.tone(toneDim, "  none (untagged)")})
		}
		for _, ref := range refs {
			p = append(p, kv{v: "  " + esc(ref)})
		}
		p = append(p, kv{}, section(st, "Used by"))
		users := m.snap.ImageUsers(img)
		if len(users) == 0 {
			p = append(p, kv{v: st.tone(toneDim, "  no container")})
		}
		for _, u := range users {
			p = append(p, kv{v: "  " + st.tone(stateTone(u.State), stateGlyph(u.State)) + " " + esc(u.Name) + st.tone(toneDim, "  "+esc(u.State))})
		}

	case KindVolumes:
		var v engine.Volume
		for _, x := range m.snap.Volumes {
			if x.Name == r.volume {
				v = x
			}
		}
		kind := "named"
		if v.Anonymous() {
			kind = "anonymous (created without a name)"
		}
		p = append(p,
			kv{"Name", esc(v.Name)},
			kv{"Kind", kind},
			kv{"Driver", esc(v.Driver)},
			kv{"Scope", esc(v.Scope)},
			kv{"Mountpoint", esc(v.Mountpoint)},
		)
		if ts, err := time.Parse(time.RFC3339, v.CreatedAt); err == nil {
			p = append(p, kv{"Created", timeOrDash(ts) + "  (" + humanAge(ts, now) + " ago)"})
		} else if v.CreatedAt != "" {
			p = append(p, kv{"Created", esc(v.CreatedAt)})
		}
		p = append(p, kv{}, section(st, "Referenced by"))
		users := m.snap.VolumeUsers(v.Name)
		if len(users) == 0 {
			p = append(p, kv{v: st.tone(toneDim, "  no container — unused")})
		}
		for _, u := range users {
			dest := ""
			for _, mt := range u.Mounts {
				if mt.Name == v.Name {
					dest = " at " + esc(mt.Destination)
				}
			}
			p = append(p, kv{v: "  " + st.tone(stateTone(u.State), stateGlyph(u.State)) + " " + esc(u.Name) + st.tone(toneDim, "  "+esc(u.State)+dest)})
		}
		if ls := labelsSorted(v.Labels, ""); len(ls) > 0 {
			p = append(p, kv{}, section(st, "Labels"))
			for _, l := range ls {
				p = append(p, kv{v: "  " + l})
			}
		}

	case KindNetworks:
		var n engine.Network
		for _, x := range m.snap.Networks {
			if x.ID == r.networkID {
				n = x
			}
		}
		p = append(p,
			kv{"Name", esc(n.Name)},
			kv{"ID", escID(n.ID)},
			kv{"Driver", esc(n.Driver)},
			kv{"Scope", esc(n.Scope)},
		)
		if n.Predefined() {
			p = append(p, kv{"", st.tone(toneDim, "Predefined by Docker; cannot be removed.")})
		}
		if len(n.Subnets) > 0 {
			p = append(p, kv{"Subnets", escJoin(n.Subnets, ", ")})
		}
		if len(n.Gateways) > 0 {
			p = append(p, kv{"Gateways", escJoin(n.Gateways, ", ")})
		}
		p = append(p, kv{"Internal", fmt.Sprintf("%v", n.Internal)}, kv{"IPv6", fmt.Sprintf("%v", n.IPv6)}, kv{"Created", timeOrDash(n.Created)})

		addr := map[string]string{}
		if d := m.detail.network; d != nil && d.ID == n.ID {
			for _, ep := range d.Endpoints {
				addr[ep.ContainerID] = ep.IPv4
			}
		}
		p = append(p, kv{}, section(st, "Containers"))
		users := m.snap.NetworkUsers(n)
		if len(users) == 0 {
			p = append(p, kv{v: st.tone(toneDim, "  none — unused")})
		}
		sort.SliceStable(users, func(i, j int) bool { return users[i].Name < users[j].Name })
		for _, u := range users {
			line := "  " + st.tone(stateTone(u.State), stateGlyph(u.State)) + " " + esc(u.Name)
			if ip := addr[u.ID]; ip != "" {
				line += "  " + esc(ip)
			} else if !u.IsActive() {
				line += st.tone(toneDim, "  configured, not running")
			}
			p = append(p, kv{v: line})
		}
		if ls := labelsSorted(n.Labels, ""); len(ls) > 0 {
			p = append(p, kv{}, section(st, "Labels"))
			for _, l := range ls {
				p = append(p, kv{v: "  " + l})
			}
		}

	case KindCompose:
		proj, ok := m.projectByName(r.project)
		if !ok {
			return []string{st.tone(toneDim, "This project no longer has any containers.")}
		}
		p = append(p,
			kv{"Project", esc(proj.Name)},
			kv{"Containers", fmt.Sprintf("%d, %d running", len(proj.Containers), proj.Running)},
			kv{"Working dir", esc(proj.WorkingDir)},
			kv{"Config files", esc(proj.ConfigFiles)},
			kv{"", st.tone(toneDim, "Grouped by the com.docker.compose.project label. The paths above are")},
		)
		for _, l := range m.declaredReadNote(proj) {
			p = append(p, kv{"", st.tone(toneDim, l)})
		}
		p = append(p, kv{}, section(st, "Services"))
		for _, c := range proj.Containers {
			p = append(p, kv{v: fmt.Sprintf("  %s %s  %s", st.tone(stateTone(c.State), stateGlyph(c.State)),
				fit(esc(c.Service()), 14), esc(c.Name)) + st.tone(toneDim, "  "+esc(c.Status))})
		}
		nets, vols := plan.ProjectLeftovers(m.snap, proj.Name)
		p = append(p, kv{}, section(st, "Networks and volumes carrying this project's label"))
		if len(nets)+len(vols) == 0 {
			p = append(p, kv{v: st.tone(toneDim, "  none")})
		}
		for _, n := range nets {
			p = append(p, kv{v: "  network  " + esc(n)})
		}
		for _, v := range vols {
			p = append(p, kv{v: "  volume   " + esc(v)})
		}
		p = append(p, kv{v: st.tone(toneDim, "  (never removed with the project; see their own kinds)")})
	}

	lines := kvLines(p, st)
	if m.detail.loading && m.detail.key == m.wantDetail && m.kind != KindCompose && !m.hasDetail() {
		lines = append(lines, "", st.tone(toneDim, "Loading details…"))
	}
	if m.detail.err != "" && m.detail.key == m.wantDetail {
		lines = append(lines, "", st.tone(toneBad, "Inspect failed: "+m.detail.err))
	}
	return lines
}

func (m *Model) hasDetail() bool {
	d := m.detail
	return d.container != nil || d.image != nil || d.volume != nil || d.network != nil
}

// ---- Logs ----------------------------------------------------------------------------

// renderLogs draws the newest lines that fit, anchored at the bottom. Only
// the lines that will be visible are copied out of the buffer.
func (m *Model) renderLogs(w, h int) []string {
	ring, st := m.hub.Log()
	bodyH := h - 1
	if bodyH < 1 {
		bodyH = 1
	}
	if st.Target == "" || st.Target != m.currentContainerID() {
		// The stream on hand belongs to the previous highlight; never show
		// one container's lines under another's name.
		out := make([]string, bodyH)
		return append(out, m.st.tone(toneDim, fit("opening log stream…", w)))
	}
	first, end := ring.Bounds()
	q := m.ds.logQ
	var idx []uint64
	if q != "" {
		idx = m.logMatches(ring, q)
	}
	viewEnd := end
	if !m.logFollow {
		viewEnd = m.logEnd
		if viewEnd > end {
			viewEnd = end
		}
		if viewEnd < first+1 && end > first {
			viewEnd = first + 1 // the lines we were looking at scrolled out
		}
		if q != "" && len(idx) > 0 && viewEnd <= idx[0] {
			viewEnd = idx[0] + 1 // no matching line left above: show the oldest
		}
		m.logEnd = viewEnd
	}
	var src []string
	if q != "" {
		// Filtered: only the matching lines that can be drawn are copied.
		src = filteredLogLines(ring, idx, viewEnd, bodyH)
	} else {
		from := first
		if viewEnd > uint64(bodyH) && viewEnd-uint64(bodyH) > first {
			from = viewEnd - uint64(bodyH)
		}
		src, _ = ring.Read(from, viewEnd)
	}

	// Wrap from the bottom up until the pane is full.
	rows := make([]string, 0, bodyH)
	for i := len(src) - 1; i >= 0 && len(rows) < bodyH; i-- {
		line := src[i]
		if !m.st.color {
			line = ansi.Strip(line)
		}
		parts := m.logRows(line, w)
		for j := len(parts) - 1; j >= 0 && len(rows) < bodyH; j-- {
			rows = append(rows, parts[j])
		}
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	out := make([]string, 0, h)
	out = append(out, rows...)
	for len(out) < bodyH {
		out = append(out, "")
	}

	// Status row. With a filter, what is counted is said: the lines held
	// here, never the daemon's older output (Q7).
	var status string
	t := toneDim
	held := end - first
	newer := end - viewEnd
	newerWhat := "newer lines"
	if q != "" {
		newer = uint64(len(idx) - sort.Search(len(idx), func(i int) bool { return idx[i] >= viewEnd }))
		newerWhat = "newer matches"
	}
	switch {
	case st.Err != "":
		status, t = "■ log stream failed: "+esc(st.Err), toneBad
	case !m.logFollow:
		status, t = fmt.Sprintf("‖ scrolled back — %d %s · G or f follows again", newer, newerWhat), toneWarn
	case st.Ended:
		status = fmt.Sprintf("■ end of output: the container is not running · %d lines", held)
	case st.Streaming:
		status = "● following"
		if q == "" {
			status += fmt.Sprintf(" · %d lines", held)
		}
		t = toneGood
	default:
		status = "log stream closed"
	}
	if q != "" || m.ds.typing {
		var none bool
		status, none = m.logFilterStatus(status, len(idx), held)
		if none {
			t = toneWarn
		}
	}
	if st.Streaming && st.Err == "" && !st.Ended && m.logFollow && first > 0 {
		status += fmt.Sprintf(" · %d older lines scrolled out", first)
	}
	if !m.logWrap {
		status += " · wrap off"
	}
	if q != "" || m.ds.typing {
		m.recordRow(len(out), hitText, PaneDetails, int(textSearch), 0, "")
	}
	return append(out, m.st.tone(t, fit(status, w)))
}

func (m *Model) currentContainerID() string {
	if m.kind != KindContainers {
		return ""
	}
	r, ok := m.currentRow()
	if !ok {
		return ""
	}
	return r.containerID
}

func (m *Model) scrollLogs(delta int) {
	ring, _ := m.hub.Log()
	if m.ds.logQ != "" {
		m.scrollFilteredLogs(ring, delta)
		return
	}
	first, end := ring.Bounds()
	cur := end
	if !m.logFollow {
		cur = m.logEnd
	}
	next := int64(cur) + int64(delta)
	if next < int64(first)+1 {
		next = int64(first) + 1
	}
	if next >= int64(end) {
		m.logFollow = true
		return
	}
	m.logFollow = false
	m.logEnd = uint64(next)
}

// ---- Stats ---------------------------------------------------------------------------

func (m *Model) renderStats(w, h int) []string {
	r, ok := m.currentRow()
	if !ok {
		return nil
	}
	st := m.st
	if r.state != engine.StateRunning {
		return []string{
			st.tone(toneDim, fmt.Sprintf("%s is not running (%s).", r.name, esc(r.state))),
			st.tone(toneDim, "Statistics are only collected for running containers."),
		}
	}
	state := m.hub.Stats(r.containerID)
	switch {
	case !state.Collected:
		return []string{st.tone(toneDim, "Opening statistics stream…")}
	case !state.HasSample && state.Err != "":
		return []string{st.tone(toneBad, "Statistics stream failed: "+esc(state.Err))}
	case !state.HasSample:
		return []string{st.tone(toneDim, "Waiting for the first samples…")}
	}
	return statsLines(st, state, m.hub.StatsHistory(r.containerID, live.StatsHistory), w, h)
}

// statsLines draws the Stats tab of a container that has samples: state is
// what the stream says of itself and hist its samples, oldest first.
func statsLines(st styles, state live.StatsState, hist []live.Sample, w, h int) []string {
	s := state.Latest
	graphW := clamp(w-2, 10, live.StatsHistory)
	series := func(f func(live.Sample) float64) []float64 {
		out := make([]float64, len(hist))
		for i, x := range hist {
			out[i] = f(x)
		}
		return out
	}
	// Every figure called a peak is the peak of what its shape draws: the
	// newest samples, one per cell.
	cpu := tail(series(func(x live.Sample) float64 { return x.CPUPercent }), graphW)

	label := func(name string) string { return st.tone(toneAccent, fit(name, 6)) }
	lines := []string{}
	if state.Stale || state.Ended {
		msg := "No sample for a while: the statistics stream has stalled."
		if state.Ended {
			msg = "The statistics stream ended; the container is no longer running."
		}
		lines = append(lines, st.tone(toneWarn, msg), "")
	}
	// CPU: a fixed axis, the one the list's rows share. Above one core the
	// shape stays full and the number carries the value.
	lines = append(lines,
		label("CPU")+fmt.Sprintf("%6s", percentText(s.CPUPercent))+st.tone(toneDim, fmt.Sprintf("   peak %s   axis 0-100%% (100%% = one core)", percentText(peakOf(cpu)))),
		"  "+st.tone(toneGood, sparkline(cpu, graphW, cpuAxis)),
	)
	// Memory: against the container's limit, so that a slow climb towards
	// it shows. The limit is the one printed, the newest sample's, for the
	// whole window: a limit that was set or moved a minute ago does not
	// leave half the shape on another scale. Without a limit there is no
	// ceiling to draw against, and the window is its own scale.
	used := tail(series(func(x live.Sample) float64 { return float64(x.MemUsed) }), graphW)
	if s.MemLimit > 0 {
		limit := float64(s.MemLimit)
		mem := make([]float64, len(used))
		for i, v := range used {
			mem[i] = v / limit * 100
		}
		lines = append(lines,
			label("MEM")+fmt.Sprintf("%8s / %s", humanIEC(s.MemUsed), humanIEC(s.MemLimit))+st.tone(toneDim, fmt.Sprintf("   %s of limit   peak %s", percentText(float64(s.MemUsed)/limit*100), percentText(peakOf(mem)))),
			"  "+st.tone(toneAccent, sparkline(mem, graphW, 100)),
		)
	} else {
		// The peak as the integer it is: no float goes back to a uint64.
		top := uint64(0)
		for _, x := range hist[len(hist)-len(used):] {
			top = max(top, x.MemUsed)
		}
		lines = append(lines,
			label("MEM")+fmt.Sprintf("%8s", humanIEC(s.MemUsed))+st.tone(toneDim, fmt.Sprintf("   peak %s   no limit: own scale", humanIEC(top))),
			"  "+st.tone(toneAccent, sparkline(used, graphW, 0)),
		)
	}
	// Network and disk have no ceiling: each series keeps its own scale,
	// and its peak is printed beside it as the anchor.
	const peakW = 17 // "peak " and a rate, and the gap before the shape
	rateW := graphW - 2 - peakW
	rate := func(mark string, f func(live.Sample) float64) string {
		vs := tail(series(f), rateW)
		return "  " + st.tone(toneDim, mark+" "+fit("peak "+humanRate(peakOf(vs)), peakW)) + sparkline(vs, rateW, 0)
	}
	lines = append(lines,
		label("NET")+fmt.Sprintf("↓ %-10s ↑ %-10s", humanRate(s.NetRxRate), humanRate(s.NetTxRate))+st.tone(toneDim, fmt.Sprintf("  total ↓ %s ↑ %s", humanBytes(int64(s.NetRx)), humanBytes(int64(s.NetTx)))),
	)
	if h >= 12 && rateW > 0 {
		lines = append(lines,
			rate("↓", func(x live.Sample) float64 { return x.NetRxRate }),
			rate("↑", func(x live.Sample) float64 { return x.NetTxRate }))
	}
	lines = append(lines,
		label("DISK")+fmt.Sprintf("r %-10s w %-10s", humanRate(s.BlkRdRate), humanRate(s.BlkWrRate))+st.tone(toneDim, fmt.Sprintf("  total r %s w %s", humanBytes(int64(s.BlkRead)), humanBytes(int64(s.BlkWrite)))),
	)
	if h >= 15 && rateW > 0 {
		lines = append(lines,
			rate("r", func(x live.Sample) float64 { return x.BlkRdRate }),
			rate("w", func(x live.Sample) float64 { return x.BlkWrRate }))
	}
	lines = append(lines,
		label("PIDS")+fmt.Sprintf("%d", s.Pids),
		"",
		st.tone(toneDim, fmt.Sprintf("%d samples, about one per second; newest on the right.", len(hist))),
	)
	return lines
}

// ---- Details pane ----------------------------------------------------------------------

// detailsTitle is the Details pane's title and tab strip for a pane w cells
// wide. When the whole strip does not fit beside the title, only the active
// tab and its position are shown, so the tab is never lost from view.
func (m *Model) detailsTitle(w int) (title, right string) {
	tabs := kindTabs[m.kind]
	cur := clamp(m.tab[m.kind], 0, len(tabs)-1)
	var parts []string
	for i, t := range tabs {
		if i == cur {
			parts = append(parts, "["+t+"]")
		} else {
			parts = append(parts, t)
		}
	}
	title = "3 Details"
	if r, ok := m.currentRow(); ok {
		title += ": " + r.name
	}
	right = strings.Join(parts, " ")
	tw := ansi.StringWidth(title)
	if m.focus == PaneDetails {
		tw += 2 // the focus marker box adds
	}
	// What box leaves for right: inner width, less the title and the
	// border cells around both.
	if room := w - 2 - 1 - (tw + 2) - 4; ansi.StringWidth(right) > room && len(tabs) > 1 {
		right = fmt.Sprintf("[%s] %d/%d", tabs[cur], cur+1, len(tabs))
	}
	return title, right
}

func (m *Model) renderDetails(w, h int) []string {
	m.detailHeight = h
	if _, ok := m.currentRow(); !ok {
		return []string{m.st.tone(toneDim, "Highlight an object in the list to see its details here.")}
	}
	if v := m.tabView(); v != nil {
		v.find.mk = m.st.mark
	}
	// The search bar takes the pane's last row while it is open, and no row
	// while it is not. Logs keeps it in its status row.
	if m.tabName() != tabLogs && m.searchOpen() && h >= 2 {
		body := m.renderTab(w, h-1)
		if len(body) > h-1 {
			body = body[:h-1]
		}
		out := make([]string, 0, h)
		out = append(out, body...)
		for len(out) < h-1 {
			out = append(out, "")
		}
		m.recordRow(h-1, hitText, PaneDetails, int(textSearch), 0, "")
		return append(out, m.findBar(w))
	}
	return m.renderTab(w, h)
}

func (m *Model) renderTab(w, h int) []string {
	switch m.tabName() {
	case tabFindings:
		return m.renderFindings(w, h)
	case tabUpstream:
		return m.renderUpstream(w, h)
	case tabLayers:
		return m.renderLayers(w, h)
	case tabLogs:
		return m.renderLogs(w, h)
	case tabStats:
		return m.renderStats(w, h)
	case tabProcesses:
		return m.renderProcesses(w, h)
	case tabChanges:
		return m.renderChanges(w, h)
	case tabDeclared:
		return m.renderDeclared(w, h)
	case tabInspect:
		if len(m.inspect.lines) == 0 {
			if m.detail.err != "" {
				return wrapLine(m.st.tone(toneBad, "Inspect failed: "+m.detail.err), w)
			}
			return []string{m.st.tone(toneDim, "Loading inspect data…")}
		}
		return m.inspect.render(w, h)
	default:
		m.info1.set(m.infoLines())
		return m.info1.render(w, h)
	}
}
