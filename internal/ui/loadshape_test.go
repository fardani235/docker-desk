package ui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/fardani235/docker-desk/internal/fakeengine"
	"github.com/fardani235/docker-desk/internal/live"
)

// cpuSamples is a statistics window of the given CPU percentages, oldest
// first, one second apart.
func cpuSamples(percents ...float64) []live.Sample {
	out := make([]live.Sample, len(percents))
	for i, p := range percents {
		out[i] = live.Sample{Time: time.Unix(int64(1_700_000_000+i), 0), CPUPercent: p}
	}
	return out
}

func repeatCPU(p float64, n int) []live.Sample {
	ps := make([]float64, n)
	for i := range ps {
		ps[i] = p
	}
	return cpuSamples(ps...)
}

// The CPU cell of a container row: the number, then the shape, on one axis
// for every row.
func TestCPUCell(t *testing.T) {
	burst := make([]float64, live.StatsHistory)
	burst[live.StatsHistory-1-30] = 100 // one busy second, 30 s ago: the fourth bucket of five
	for _, tc := range []struct {
		name    string
		percent float64
		hist    []live.Sample
		w       int
		want    string
	}{
		{"idle draws blank, not the lowest block", 0, repeatCPU(0, 120), 12, "0.0%      "},
		{"a tenth of a core", 10, repeatCPU(10, 120), 12, "10.0% ▁▁▁▁▁"},
		{"half a core", 50, repeatCPU(50, 120), 12, "50.0% ▄▄▄▄▄"},
		{"nine tenths of a core", 90, repeatCPU(90, 120), 12, "90.0% ▇▇▇▇▇"},
		{"one core is the top of the axis", 100, repeatCPU(100, 120), 12, "100.0% █████"},
		{"above one core stays full and keeps the number", 250, repeatCPU(250, 120), 12, "250.0% █████"},
		{"a burst in one bucket shows", 0, cpuSamples(burst...), 12, "0.0%    █ "},
		{"a climb", 80, cpuSamples(5, 20, 40, 60, 80), 12, "80.0% ▁▂▃▅▆"},
		{"fewer samples than cells keep to the right", 50, cpuSamples(25, 50), 12, "50.0%    ▂▄"},
		{"no samples, no shape", 12.5, nil, 12, "12.5%"},
		{"a wide number leaves four cells", 1000, repeatCPU(1000, 120), 12, "1000.0% ████"},
		{"a wider one leaves three", 12800, repeatCPU(12800, 120), 12, "12800.0% ███"},
		{"the widest number there is leaves three", 99999.9, repeatCPU(99999.9, 120), 12, "99999.9% ███"},
		{"beyond it the number says so and keeps its unit", 12800000, repeatCPU(1, 120), 12, ">99999% ▁▁▁▁"},
		// The narrow cell: three cells of shape, the same axis.
		{"narrow: three cells", 50, repeatCPU(50, 120), 10, "50.0% ▄▄▄"},
		{"narrow: one core", 100, repeatCPU(100, 120), 10, "100.0% ███"},
		{"narrow: a burst still shows", 0, cpuSamples(burst...), 10, "0.0%   █"},
		{"narrow: a wide number leaves no shape", 1000, repeatCPU(1000, 120), 10, "1000.0%"},
		// A cell with no room for a shape is the number, as it always was.
		{"the old six cells", 50, repeatCPU(50, 120), 6, "50.0%"},
		{"no cell", 50, repeatCPU(50, 120), 0, "50.0%"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := cpuCell(tc.percent, tc.hist, tc.w)
			if got != tc.want {
				t.Errorf("cpuCell(%v, %d samples, %d) = %q, want %q", tc.percent, len(tc.hist), tc.w, got, tc.want)
			}
			if w := ansi.StringWidth(got); w > tc.w && got != cpuPercent(tc.percent) {
				t.Errorf("cpuCell(%v) is %d cells with a shape, the cell has %d", tc.percent, w, tc.w)
			}
		})
	}
	// Rows compare: the busier row draws higher, whatever each row's own
	// peak is. Scaled to themselves, these two would draw the same picture.
	for _, w := range []int{cpuCellW, cpuCellNarrowW} {
		quiet, busy := cpuCell(0.2, repeatCPU(0.2, 120), w), cpuCell(90, repeatCPU(90, 120), w)
		n := w - cpuNumW - 1
		if shapeOf(quiet) != strings.Repeat("▁", n) || shapeOf(busy) != strings.Repeat("▇", n) {
			t.Errorf("%d cells: a row at 0.2%% draws %q and a row at 90%% draws %q", w, quiet, busy)
		}
		// The number keeps its width: every cell whose number fits it has
		// the same shape width, so numbers and shapes line up down the list.
		for _, p := range []float64{0, 0.3, 7, 42.5, 99.9, 100, 640} {
			if got := cpuCell(p, repeatCPU(p, 9), w); ansi.StringWidth(got) != ansi.StringWidth(cpuPercent(p))+1+n {
				t.Errorf("%d cells: cpuCell(%v) = %q: the shape is not %d cells", w, p, got, n)
			}
		}
	}
	// What is not a percentage is not printed as one.
	for _, v := range []float64{nanValue(), infValue(), -1} {
		if got := cpuPercent(v); got != "?" {
			t.Errorf("cpuPercent(%v) = %q", v, got)
		}
	}
}

func nanValue() float64 { z := 0.0; return z / z }
func infValue() float64 { z := 0.0; return 1 / z }

// shapeOf is what follows the percentage in a CPU cell.
func shapeOf(cell string) string {
	_, shape, _ := strings.Cut(cell, "% ")
	return shape
}

// plainStats draws the Stats tab for a window of samples, without colour.
func plainStats(hist []live.Sample, w, h int) []string {
	state := live.StatsState{Collected: true, HasSample: true, Latest: hist[len(hist)-1]}
	lines := statsLines(newStyles(themes[0]), state, hist, w, h)
	for i := range lines {
		lines[i] = ansi.Strip(lines[i])
	}
	return lines
}

func statLine(t *testing.T, lines []string, sub string) (int, string) {
	t.Helper()
	for i, l := range lines {
		if strings.Contains(l, sub) {
			return i, l
		}
	}
	t.Fatalf("no line has %q:\n%s", sub, strings.Join(lines, "\n"))
	return 0, ""
}

// TestStatsViewAxes: CPU is drawn against 0 to 100% of one core, whatever the
// window holds, and network and disk against their own peak, which is printed.
func TestStatsViewAxes(t *testing.T) {
	const gib = 1 << 30
	hist := []live.Sample{
		{CPUPercent: 25, MemUsed: gib / 4, MemLimit: gib, MemPercent: 25, NetRxRate: 1000, NetTxRate: 10, BlkRdRate: 0, BlkWrRate: 3_000_000},
		{CPUPercent: 50, MemUsed: gib / 2, MemLimit: gib, MemPercent: 50, NetRxRate: 4000, NetTxRate: 40, BlkRdRate: 0, BlkWrRate: 1_500_000},
	}
	lines := plainStats(hist, 80, 40)

	i, cpu := statLine(t, lines, "CPU")
	for _, want := range []string{"50.0%", "peak 50.0%", "axis 0-100% (100% = one core)"} {
		if !strings.Contains(cpu, want) {
			t.Errorf("the CPU line does not say %q: %q", want, cpu)
		}
	}
	// 25% and 50% draw different heights: on the window's own scale they
	// were the half and the full block; on the axis they are what they are.
	if got := strings.TrimSpace(lines[i+1]); got != "▂▄" {
		t.Errorf("25%% and 50%% of one core draw %q, want %q", got, "▂▄")
	}
	// Above one core the shape stays full and the numbers stay true.
	over := plainStats(cpuSamples(100, 250, 400), 80, 40)
	i, cpu = statLine(t, over, "CPU")
	if got := strings.TrimSpace(over[i+1]); got != "███" || !strings.Contains(cpu, "400.0%") || !strings.Contains(cpu, "peak 400.0%") {
		t.Errorf("above one core: %q over %q", cpu, over[i+1])
	}
	// An idle container draws nothing, not a row of the lowest block.
	idle := plainStats(cpuSamples(0, 0, 0), 80, 40)
	i, _ = statLine(t, idle, "CPU")
	if strings.TrimSpace(idle[i+1]) != "" {
		t.Errorf("an idle container draws %q", idle[i+1])
	}

	// Network and disk: each series on its own scale, its peak beside it.
	for _, tc := range []struct{ line, shape string }{
		{"↓ peak 4.0kB/s", "▂█"},
		{"↑ peak 40B/s", "▂█"},
		{"r peak 0B/s", ""},
		{"w peak 3.0MB/s", "█▄"},
	} {
		_, l := statLine(t, lines, tc.line)
		if got := strings.TrimSpace(strings.SplitN(l, tc.line, 2)[1]); got != tc.shape {
			t.Errorf("%q draws %q, want %q", tc.line, got, tc.shape)
		}
	}
	// The labels the view always had are as they were.
	for _, want := range []string{"NET   ↓ 4.0kB/s    ↑ 40B/s     ", "  total ↓ 0B ↑ 0B", "DISK  r 0B/s       w 1.5MB/s  ", "  total r 0B w 0B", "PIDS  0", "2 samples, about one per second; newest on the right."} {
		statLine(t, lines, want)
	}

	// A peak is the peak of what is drawn. A window narrower than the
	// history draws the newest samples only, and a burst that has scrolled
	// out of the shape is not its peak.
	long := make([]live.Sample, live.StatsHistory)
	for j := range long {
		long[j] = live.Sample{CPUPercent: 10, NetRxRate: 100}
	}
	// 100 s ago: inside the shapes of a wide pane, scrolled out of a narrow one.
	long[20].CPUPercent, long[20].NetRxRate = 900, 9_000_000
	narrow := plainStats(long, 40, 40)
	_, cpu = statLine(t, narrow, "CPU")
	if !strings.Contains(cpu, "peak 10.0%") {
		t.Errorf("the CPU peak counts a sample the shape does not draw: %q", cpu)
	}
	statLine(t, narrow, "↓ peak 100B/s")
	wide := plainStats(long, 130, 40)
	_, cpu = statLine(t, wide, "CPU")
	if !strings.Contains(cpu, "peak 900.0%") {
		t.Errorf("the CPU peak misses a sample the shape draws: %q", cpu)
	}
	statLine(t, wide, "↓ peak 9.0MB/s")

	// No line is wider than the pane's graph, at any size the pane takes,
	// and a short pane drops shapes, never the figures.
	for _, w := range []int{1, 10, 19, 20, 21, 30, 58, 80, 122, 200} {
		for _, h := range []int{1, 8, 11, 12, 14, 15, 40} {
			got := plainStats(long, w, h)
			graphW := clamp(w-2, 10, live.StatsHistory)
			for _, l := range got {
				if strings.ContainsAny(l, "▁▂▃▄▅▆▇█") && ansi.StringWidth(l) > graphW+2 {
					t.Errorf("%dx%d: a shape line is %d cells, the graph has %d: %q", w, h, ansi.StringWidth(l), graphW+2, l)
				}
			}
			for _, want := range []string{"CPU", "MEM", "NET", "DISK", "PIDS"} {
				statLine(t, got, want)
			}
		}
	}
}

// TestStatsMemoryAxis: memory is drawn against the container's limit, and
// against the window when the daemon reports no limit.
func TestStatsMemoryAxis(t *testing.T) {
	const gib = 1 << 30
	// Drawn from samples: a quarter and a half of the limit are a quarter
	// and a half of the height, and the peak is a percentage.
	limited := plainStats([]live.Sample{
		{MemUsed: gib / 4, MemLimit: gib, MemPercent: 25},
		{MemUsed: gib / 2, MemLimit: gib, MemPercent: 50},
		{MemUsed: gib / 8, MemLimit: gib, MemPercent: 12.5},
	}, 80, 40)
	i, mem := statLine(t, limited, "MEM")
	for _, want := range []string{"128MiB / 1.0GiB", "12.5% of limit", "peak 50.0%"} {
		if !strings.Contains(mem, want) {
			t.Errorf("the MEM line does not say %q: %q", want, mem)
		}
	}
	if strings.Contains(mem, "no limit") {
		t.Errorf("a container with a limit is said to have none: %q", mem)
	}
	if got := strings.TrimSpace(limited[i+1]); got != "▂▄▁" {
		t.Errorf("25%%, 50%% and 12.5%% of the limit draw %q, want %q", got, "▂▄▁")
	}
	// At and above the limit the shape is full.
	full := plainStats([]live.Sample{{MemUsed: gib, MemLimit: gib, MemPercent: 100}, {MemUsed: 2 * gib, MemLimit: gib, MemPercent: 200}}, 80, 40)
	i, _ = statLine(t, full, "MEM")
	if got := strings.TrimSpace(full[i+1]); got != "██" {
		t.Errorf("at and above the limit the shape is %q", got)
	}

	// No limit: the window's own maximum is the scale, the view says so,
	// and the peak is an amount, not a percentage of nothing.
	free := plainStats([]live.Sample{{MemUsed: gib / 4}, {MemUsed: gib / 2}, {MemUsed: gib / 8}}, 80, 40)
	i, mem = statLine(t, free, "MEM")
	for _, want := range []string{"128MiB", "peak 512MiB", "no limit: own scale"} {
		if !strings.Contains(mem, want) {
			t.Errorf("the MEM line does not say %q: %q", want, mem)
		}
	}
	for _, not := range []string{"of limit", "/ 0B", "%"} {
		if strings.Contains(mem, not) {
			t.Errorf("without a limit the MEM line says %q: %q", not, mem)
		}
	}
	if got := strings.TrimSpace(free[i+1]); got != "▄█▂" {
		t.Errorf("without a limit the window draws %q, want %q", got, "▄█▂")
	}

	// And through the desk, from a daemon's statistics.
	b := newBench(t, benchOpts{seed: func(s *fakeengine.Server) {
		s.AddContainer(fakeengine.ContainerSpec{Name: "mem-capped", Image: "app:1", MemLimit: 2 * gib})
		s.AddContainer(fakeengine.ContainerSpec{Name: "mem-free", Image: "app:1", MemLimit: -1})
	}})
	b.m.focus = PaneList
	b.selectRow("mem-capped")
	b.keys("]", "]", "]") // Info Changes Logs Stats
	b.see("[Stats]", "/ 2.0GiB", "% of limit   peak ")
	b.notSee("no limit")
	capped := b.m.hub.Stats(b.srv.ContainerID("mem-capped")).Latest
	if capped.MemLimit != 2*gib || capped.MemPercent <= 0 {
		t.Fatalf("the capped container's sample: %+v", capped)
	}
	b.selectRow("mem-free")
	b.see("[Stats]", "no limit: own scale", "peak ")
	b.notSee("of limit")
	if got := b.m.hub.Stats(b.srv.ContainerID("mem-free")).Latest; got.MemLimit != 0 || got.MemPercent != 0 || got.MemUsed == 0 {
		t.Fatalf("the unlimited container's sample: %+v", got)
	}
}

// containerHeader returns the title and width of every column of the
// Containers list as the screen draws it.
func containerHeader(t *testing.T, screen string) (titles []string, widths map[string]int) {
	t.Helper()
	for _, line := range strings.Split(screen, "\n") {
		if !strings.Contains(line, "NAME") || !strings.Contains(line, "STATE") {
			continue
		}
		// The list's own cells: between its two border characters.
		cells := []rune(line)
		start := strings.Index(line, "NAME")
		lo := len([]rune(line[:start]))
		hi := lo
		for hi < len(cells) && cells[hi] != '┃' && cells[hi] != '│' {
			hi++
		}
		hdr := string(cells[lo:hi])
		titles = strings.Fields(hdr)
		widths = map[string]int{}
		// A left-aligned column runs from its title to the next title.
		for _, pair := range [][2]string{{"NAME", "IMAGE"}, {"IMAGE", "STATE"}} {
			a, b := strings.Index(hdr, pair[0]), strings.Index(hdr, pair[1])
			if a >= 0 && b > a {
				widths[pair[0]] = len([]rune(hdr[a:b])) - 2
			}
		}
		return titles, widths
	}
	t.Fatalf("no Containers header on screen:\n%s", screen)
	return nil, nil
}

// TestLayoutContainerColumns: at 150 columns the CPU cell is 12 wide and
// PORTS is the only column that is not drawn. At 80 and 120 the list keeps
// every column it had, NAME and IMAGE keep their minimum, and the CPU cell is
// the narrow one: 12 cells there would push IMAGE out.
func TestLayoutContainerColumns(t *testing.T) {
	if got := columns[KindContainers][colContainerCPU]; got.title != "CPU" || got.min != 12 || got.grow != 0 || !got.right {
		t.Fatalf("the CPU column: %+v", got)
	}
	b := newBench(t, benchOpts{})
	b.until("history", func() bool {
		return len(b.m.hub.StatsHistory(b.srv.ContainerID("shop-api-1"), live.StatsHistory)) >= 5
	})
	for _, tc := range []struct {
		w, h        int
		titles      string
		name, image int
		shape       int
	}{
		{80, 24, "NAME IMAGE STATE CPU MEM", 12, 10, 3},
		{120, 30, "NAME IMAGE STATE CPU MEM", 12, 10, 3},
		{150, 40, "NAME IMAGE STATE CPU MEM STATUS", 13, 11, 5},
	} {
		b.step(tea.WindowSizeMsg{Width: tc.w, Height: tc.h})
		b.settle()
		titles, widths := containerHeader(t, b.screen())
		if got := strings.Join(titles, " "); got != tc.titles {
			t.Errorf("%d columns: the list has %q, want %q\n%s", tc.w, got, tc.titles, b.screen())
		}
		if widths["NAME"] != tc.name || widths["IMAGE"] != tc.image {
			t.Errorf("%d columns: NAME is %d and IMAGE %d cells, want %d and %d\n%s", tc.w, widths["NAME"], widths["IMAGE"], tc.name, tc.image, b.screen())
		}
		// A running row carries its number and a shape of the cell's width,
		// right against the MEM cell's own column.
		row := regexp.MustCompile(fmt.Sprintf(`● \S+ +\d+\.\d%% [ ▁▂▃▄▅▆▇█]{%d}  +\d+(\.\d)?[KMG]iB`, tc.shape))
		if !row.MatchString(b.screen()) {
			t.Errorf("%d columns: no running row draws a %d-cell shape\n%s", tc.w, tc.shape, b.screen())
		}
		b.assertFrameGeometry()
	}
	// The column table itself, at the content widths those sizes give: the
	// pane's inside less the two cells of the cursor gutter.
	for _, tc := range []struct {
		content int
		want    string
	}{
		{58, "NAME:12 IMAGE:10 STATE:10 CPU:10 MEM:8"},
		{59, "NAME:12 IMAGE:10 STATE:10 CPU:10 MEM:8"},
		{60, "NAME:12 IMAGE:10 STATE:10 CPU:12 MEM:8"},
		// 140 columns: STATUS stays, and the cell is the narrow one.
		{72, "NAME:12 IMAGE:10 STATE:10 CPU:10 MEM:8 STATUS:12"},
		// A list that had STATUS only with the bare number keeps it.
		{68, "NAME:12 IMAGE:10 STATE:10 CPU:6 MEM:8 STATUS:12"},
		{78, "NAME:13 IMAGE:11 STATE:10 CPU:12 MEM:8 STATUS:13"},
		// PORTS is the one column that gives way to the shape.
		{80, "NAME:14 IMAGE:12 STATE:10 CPU:12 MEM:8 STATUS:13"},
		{84, "NAME:12 IMAGE:10 STATE:10 CPU:10 MEM:8 STATUS:12 PORTS:10"},
		{86, "NAME:12 IMAGE:10 STATE:10 CPU:12 MEM:8 STATUS:12 PORTS:10"},
		// Too narrow for a CPU column at all: what the layout always did.
		{40, "NAME:18 STATE:10 MEM:8"},
	} {
		if got := containerLayout(nil, tc.content); got != tc.want {
			t.Errorf("%d content cells: %s, want %s", tc.content, got, tc.want)
		}
	}
	if columns[KindContainers][colContainerCPU].min != cpuCellW {
		t.Fatal("containerColumns changed the column table")
	}
}

// containerLayout is the Containers layout for rows in w content cells, as
// "TITLE:width ...".
func containerLayout(rows []row, w int) string {
	cols, _ := containerColumns(columns[KindContainers], rows, w)
	idx, ws := layoutColumns(cols, w)
	var got []string
	for i, ci := range idx {
		got = append(got, fmt.Sprintf("%s:%d", cols[ci].title, ws[i]))
	}
	return strings.Join(got, " ")
}

// TestCPUShapeCostsTheListNothing: against the list as it was with the bare
// six-cell number, at every width and with every health a row can have, the
// shape takes no column but PORTS, never the full health word, and never
// leaves NAME or IMAGE below their minimum.
func TestCPUShapeCostsTheListNothing(t *testing.T) {
	old := append([]column(nil), columns[KindContainers]...)
	old[colContainerCPU].min = cpuNumW
	for _, health := range []string{"", "healthy", "starting", "unhealthy"} {
		rows := []row{{state: "running"}, {state: "running", health: health}, {state: "exited"}}
		shapes := 0
		for w := 0; w <= 240; w++ {
			// Before: the health decides the STATE cell, the number is six cells.
			was, wasShort := stateColumns(old, rows, w)
			wasIdx, _ := layoutColumns(was, w)
			cols, short := containerColumns(columns[KindContainers], rows, w)
			idx, ws := layoutColumns(cols, w)

			now := map[string]int{}
			for i, ci := range idx {
				now[cols[ci].title] = ws[i]
			}
			for _, ci := range wasIdx {
				title := was[ci].title
				if _, ok := now[title]; !ok && title != "PORTS" {
					t.Errorf("health %q, %d cells: %s was drawn with the bare number and is not now (%s)", health, w, title, containerLayout(rows, w))
				}
			}
			if short != wasShort {
				t.Errorf("health %q, %d cells: the short STATE form is %v, was %v", health, w, short, wasShort)
			}
			if cw, ok := now["CPU"]; ok {
				if cw != cpuCellW && cw != cpuCellNarrowW && cw != cpuNumW {
					t.Errorf("health %q, %d cells: the CPU cell is %d wide", health, w, cw)
				}
				if cw > cpuNumW {
					shapes++
				}
			}
			total := 0
			for _, cw := range ws {
				total += cw
			}
			if w >= 26 && total+2*(len(idx)-1) > w { // below it NAME and STATE alone do not fit
				t.Errorf("health %q, %d cells: the columns need %d", health, w, total+2*(len(idx)-1))
			}
		}
		if shapes < 100 {
			t.Errorf("health %q: a shape is drawn at only %d of 241 widths", health, shapes)
		}
		// The sizes the design names: no column lost, and a shape wherever
		// the list has the room for one.
		for _, tc := range []struct {
			w    int
			want map[string]string
		}{
			{58, map[string]string{"": "NAME:12 IMAGE:10 STATE:10 CPU:10 MEM:8", "healthy": "NAME:12 IMAGE:10 STATE:10 CPU:10 MEM:8", "starting": "NAME:12 IMAGE:10 STATE:10 CPU:10 MEM:8",
				// One cell short of the narrow cell beside "● unhealthy":
				// IMAGE stays, and the number is drawn alone.
				"unhealthy": "NAME:13 IMAGE:11 STATE:11 CPU:6 MEM:8"}},
			{78, map[string]string{"": "NAME:13 IMAGE:11 STATE:10 CPU:12 MEM:8 STATUS:13", "unhealthy": "NAME:13 IMAGE:11 STATE:11 CPU:12 MEM:8 STATUS:12"}},
		} {
			if want, ok := tc.want[health]; ok {
				if got := containerLayout(rows, tc.w); got != want {
					t.Errorf("health %q, %d cells: %s, want %s", health, tc.w, got, want)
				}
			}
		}
	}
}

// On the desk: an unhealthy container does not cost the list its IMAGE
// column at 80 and at 120 columns, and a wider terminal never shows fewer
// columns than a narrower one.
func TestUnhealthyRowKeepsTheImageColumn(t *testing.T) {
	b := newBench(t, benchOpts{seed: func(s *fakeengine.Server) {
		s.AddContainer(fakeengine.ContainerSpec{Name: "sick", Image: "app:1", Health: "unhealthy"})
	}})
	last := 0
	for _, sz := range [][2]int{{80, 24}, {81, 24}, {82, 24}, {96, 30}, {108, 30}, {120, 30}, {123, 30}, {140, 40}, {150, 40}, {161, 40}, {200, 50}} {
		b.step(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		b.settle()
		titles, _ := containerHeader(t, b.screen())
		got := strings.Join(titles, " ")
		if !strings.HasPrefix(got, "NAME IMAGE STATE CPU MEM") {
			t.Errorf("%d columns: the list has %q\n%s", sz[0], got, b.screen())
		}
		// 120 is where the layout changes shape and the list gets narrower.
		if sz[0] != 120 && len(titles) < last {
			t.Errorf("%d columns: %d columns of list, a narrower terminal had %d", sz[0], len(titles), last)
		}
		last = len(titles)
		b.assertFrameGeometry()
	}
}

// TestRowsShowTheCPUShape: on the desk, a running row with samples carries
// the number and the shape; a row without samples keeps its text.
func TestRowsShowTheCPUShape(t *testing.T) {
	b := newBench(t, benchOpts{width: 150, height: 40})
	b.m.focus = PaneList
	id := b.srv.ContainerID("shop-api-1")
	b.until("history", func() bool { return len(b.m.hub.StatsHistory(id, live.StatsHistory)) >= 5 })
	b.selectRow("shop-api-1")
	cell := regexp.MustCompile(`^\d+\.\d% [ ▁▂▃▄▅▆▇█]{5}$`)
	var row row
	for _, r := range b.m.rows[KindContainers] {
		if r.name == "shop-api-1" {
			row = r
		}
	}
	cpu, mem := b.m.liveCells(row, cpuCellW)
	if !cell.MatchString(cpu) || !strings.HasSuffix(mem, "iB") {
		t.Fatalf("the live cells of a running row: %q, %q", cpu, mem)
	}
	if ansi.StringWidth(cpu) > cpuCellW {
		t.Fatalf("the CPU cell %q is wider than its column", cpu)
	}
	// The row on screen carries a number and, after it, the shape.
	onScreen := regexp.MustCompile(`shop-api-1 .*\d+\.\d% [ ▁▂▃▄▅▆▇█]{5}  +\d`)
	b.until("the row draws the shape", func() bool { b.settle(); return onScreen.MatchString(b.screen()) })

	// Not running: no figures, no shape.
	for _, r := range b.m.rows[KindContainers] {
		if r.name == "old-migration" || r.name == "paused-batch" {
			if cpu, mem := b.m.liveCells(r, cpuCellW); cpu != "" || mem != "" {
				t.Errorf("%s is %s and has live cells %q, %q", r.name, r.state, cpu, mem)
			}
		}
	}
	stopped := 0
	for _, line := range strings.Split(b.screen(), "\n") {
		if strings.Contains(line, "old-migration") && strings.Contains(line, "exited") {
			list := strings.SplitN(line, "┃", 3)
			if len(list) != 3 {
				t.Fatalf("the row is not inside the list's border: %q", line)
			}
			stopped++
			if strings.ContainsAny(list[1], "▁▂▃▄▅▆▇█%") {
				t.Errorf("a stopped row draws a figure or a shape: %q", line)
			}
		}
	}
	if stopped != 1 {
		t.Fatalf("the stopped row is on screen %d times:\n%s", stopped, b.screen())
	}
}

// A daemon is not trusted: whatever figures it sends, the view prints
// something true about them, in the room it has.
func TestStatsOfAHostileDaemon(t *testing.T) {
	const maxU = ^uint64(0)
	// A counter that jumps over a nanosecond: a rate beyond any integer.
	for v, want := range map[float64]string{1.8e28: "9.2EB/s", 9.3e18: "9.2EB/s", 9.2e18: "9.2EB/s", -1: "0B/s", nanValue(): "0B/s", infValue(): "9.2EB/s", 1500: "1.5kB/s"} {
		if got := humanRate(v); got != want {
			t.Errorf("humanRate(%v) = %q, want %q", v, got, want)
		}
	}
	for v, want := range map[float64]string{0: "0.0%", 99999.9: "99999.9%", 100000: ">99999%", 7.9e30: ">99999%", 1e300: ">99999%", nanValue(): "?", infValue(): "?", -0.1: "?"} {
		if got := percentText(v); got != want {
			t.Errorf("percentText(%v) = %q, want %q", v, got, want)
		}
		if w := ansi.StringWidth(percentText(v)); w > 8 {
			t.Errorf("percentText(%v) is %d cells", v, w)
		}
	}
	// No shape beside a number that is not one; a capped number keeps its
	// unit and its full shape.
	if got := cpuCell(nanValue(), repeatCPU(50, 9), cpuCellW); got != "?" {
		t.Errorf("cpuCell(NaN) = %q", got)
	}
	if got := cpuCell(7.9e30, repeatCPU(7.9e30, 9), cpuCellW); got != ">99999% ████" {
		t.Errorf("cpuCell(7.9e30) = %q", got)
	}

	steady := func(n int) []live.Sample {
		out := make([]live.Sample, n)
		for i := range out {
			out[i] = live.Sample{CPUPercent: 40, MemUsed: 512 << 20, MemLimit: 1 << 30, MemPercent: 50, NetRxRate: 50e6, NetTxRate: 50e6, BlkRdRate: 1e6, BlkWrRate: 1e6}
		}
		return out
	}
	// One poisoned sample in a steady minute. The peak says how absurd it
	// is — not "-" — and the headline keeps the true current rate.
	hist := steady(60)
	hist[30].NetRxRate, hist[30].BlkRdRate = 1.8e28, 1.8e28
	lines := plainStats(hist, 100, 30)
	statLine(t, lines, "↓ peak 9.2EB/s")
	statLine(t, lines, "r peak 9.2EB/s")
	statLine(t, lines, "NET   ↓ 50.0MB/s")
	statLine(t, lines, "↑ peak 50.0MB/s")

	// Absurd percentages keep their unit, and the legend stays on the line.
	hist = steady(10)
	for i := range hist {
		hist[i].CPUPercent, hist[i].MemLimit, hist[i].MemPercent = 7.9e30, 1, 5.3e10
	}
	lines = plainStats(hist, 60, 30)
	_, cpu := statLine(t, lines, "CPU")
	if !strings.Contains(cpu, ">99999%   peak >99999%   axis 0-100% (100% = one core)") || ansi.StringWidth(cpu) > 60 {
		t.Errorf("the CPU line of an absurd figure: %q", cpu)
	}
	i, mem := statLine(t, lines, "MEM")
	if !strings.Contains(mem, ">99999% of limit   peak >99999%") || ansi.StringWidth(mem) > 60 {
		t.Errorf("the MEM line of an absurd figure: %q", mem)
	}
	if got := strings.TrimSpace(lines[i+1]); got != strings.Repeat("█", 10) {
		t.Errorf("memory far above its limit draws %q", got)
	}

	// Memory near the top of a uint64, with no limit: the peak is the
	// figure, not half of it.
	hist = steady(3)
	for i := range hist {
		hist[i].MemUsed, hist[i].MemLimit, hist[i].MemPercent = maxU, 0, 0
	}
	_, mem = statLine(t, plainStats(hist, 80, 30), "MEM")
	if !strings.Contains(mem, "16.0EiB   peak 16.0EiB   no limit") {
		t.Errorf("the MEM line at the top of the range: %q", mem)
	}

	// A limit that appears, or moves, in the window: the whole shape is
	// against the limit that is printed, and so is the peak. Memory that
	// was there before the limit is not drawn as zero.
	hist = []live.Sample{{MemUsed: 512 << 20}, {MemUsed: 512 << 20}, {MemUsed: 512 << 20, MemLimit: 1 << 30, MemPercent: 50}}
	lines = plainStats(hist, 80, 30)
	i, mem = statLine(t, lines, "MEM")
	if got := strings.TrimSpace(lines[i+1]); got != "▄▄▄" || !strings.Contains(mem, "50.0% of limit   peak 50.0%") {
		t.Errorf("a limit set mid-window: %q over %q", mem, lines[i+1])
	}
	hist = []live.Sample{{MemUsed: 922 << 20, MemLimit: 1 << 30, MemPercent: 90}, {MemUsed: 922 << 20, MemLimit: 4 << 30, MemPercent: 22.5}}
	lines = plainStats(hist, 80, 30)
	i, mem = statLine(t, lines, "MEM")
	if got := strings.TrimSpace(lines[i+1]); got != "▂▂" || !strings.Contains(mem, "/ 4.0GiB   22.5% of limit   peak 22.5%") {
		t.Errorf("a limit raised mid-window: %q over %q", mem, lines[i+1])
	}

	// The lines the Details pane has 60 cells for, at 80 and at 120
	// columns, are not cut: with a limit and without, at ordinary figures.
	for _, limit := range []uint64{0, 16 << 30} {
		hist = steady(5)
		for i := range hist {
			hist[i].CPUPercent, hist[i].MemUsed, hist[i].MemLimit = 100, 1023<<20, limit
		}
		for _, l := range plainStats(hist, 60, 30) {
			if ansi.StringWidth(l) > 60 {
				t.Errorf("limit %d: a line is %d cells in a 60-cell pane: %q", limit, ansi.StringWidth(l), l)
			}
		}
	}
}
