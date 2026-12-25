// ctop is a system monitor built with caution
//
//	go run .                 # desktop window (default)
//	go run . -serve          # serve browsers on :8080 instead
//	go tool appbundle -pkg . -name ctop   # bundled .app
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	caution "github.com/nullentropy/caution"
	"github.com/nullentropy/caution/native"
	"github.com/nullentropy/ctop/sys"
)

const (
	fastEvery = 500 * time.Millisecond
	slowEvery = 2 * time.Second

	// pumpHz is how often the server asks the client for a frame at the
	// "full" effects level. Nothing in the tree animates itself, so this is
	// literally ctop's frame rate.
	pumpHz = 30

	// titleEvery rate-limits window-title updates; see applyFast.
	titleEvery = 2 * time.Second
)

// Layout constants for the cpu panel. The scrub cursor has to map a
// pointer x back to a sample, which means knowing the graph pane's width so
// these are named rather than inlined. The arithmetic has to match the layout
// precisely or the crosshair points at a different sample than the readout.
const (
	contentPad = 12 // outer DockPanel padding
	dockGap    = 10

	// The header doubles as the window's titlebar when the system one is
	// hidden. 66px matches TitlebarStyle "tall", which centres the traffic
	// lights in a ~66pt strip, so they land on the bar's own centre line
	// rather than floating above the content.
	titlebarH = 66
	// Room on the left for those lights before our own content starts.
	lightsW    = 78
	framePad   = 12 // framed() body inset, each side
	cardHeadH  = 32
	cpuDockGap = 8
	coreWidth  = 15 // px per core meter
	footerH    = 18
	statH      = 42
)

const (
	tierSmall = iota
	tierNormal
	tierWide
)

func tierFor(w float64) int {
	switch {
	case w < 1100:
		return tierSmall
	case w < 1600:
		return tierNormal
	}
	return tierWide
}

// effects levels, dialled from the View menu.
const (
	fxOff     = 0 // repaint only when data arrives; cheapest, visibly stepped
	fxReduced = 1 // half rate
	fxFull    = 2
)

// startMotion and startTheme are what a new session begins with, resolved in
// main() from the saved prefs and the flags. Package-level because
// the shader panes read startTheme while they are being constructed. Seeding
// their palette up front avoids a frame of the wrong colours.
var (
	startMotion  int32 = fxFull
	startTheme         = defaultTheme
	customChrome bool
	menuBar      bool
	fakeData     bool
)

// viewModeOf maps the persisted spelling to a process view mode.
func viewModeOf(s string) int {
	if s == "tree" {
		return viewTree
	}
	return viewFlat
}

// motionFPS caps the client's animation repaints to match the level. Without
// a cap the time-driven shaders run at the display's refresh rate
func motionFPS(level int32) int {
	switch level {
	case fxReduced:
		return pumpHz / 2
	case fxOff:
		return 2 // the data rate; enough that nothing looks frozen
	default:
		return pumpHz
	}
}

// app holds every node the update loop needs to touch. Handlers and
// Session.Update closures all run on the session goroutine, so none of this
// needs a lock.
type app struct {
	ses *caution.Session

	// effects is read by the pump goroutine and written by menu handlers on
	// the session goroutine, so it is atomic rather than a plain field.
	effects atomic.Int32

	st       sys.Static
	pal      float64
	themeIdx int

	backdrop *Backdrop
	plate    *Plate
	crt      *CRT

	tier       int
	short      bool
	detail     *caution.PanelNode
	fullscreen bool
	header     *caution.PanelNode
	headRow    *caution.StackNode
	cpuCard    *caution.PanelNode
	statsRow   *caution.StackNode
	cards      []*caution.PanelNode
	rounded    []roundedNode

	// cpu
	cpuGraph  *Graph
	cores     *Cores
	cpuNow    *caution.LabelNode
	cpuProbe  *caution.LabelNode
	probeText string // last readout written, so an unchanged one costs no patch
	cpuLoad   *caution.LabelNode
	cpuCores  *caution.LabelNode

	// memory
	memGraph  *Graph
	memMeter  *Meter
	swapMeter *Meter
	memPct    *caution.LabelNode
	memUsed   *caution.LabelNode
	memBreak  *caution.LabelNode
	swapHead  *caution.LabelNode

	// network
	netRxGraph *Graph
	netTxGraph *Graph
	netRx      *caution.LabelNode
	netTx      *caution.LabelNode
	netTotals  *caution.LabelNode

	// disk
	diskRead  *caution.LabelNode
	diskWrite *caution.LabelNode
	diskRows  *caution.StackNode
	diskMeter []*Meter

	// thermal
	tempPeak  *caution.LabelNode
	tempLabel *caution.LabelNode
	tempRows  *caution.StackNode
	tempMeter []*Meter

	// processes
	procMode    int
	procHolder  *caution.PanelNode
	modeSel     *caution.SelectNode
	tree        *caution.TreeNode
	expanded    map[string]bool // key -> is open; absent means "never touched"
	reveal      map[string]bool // ancestors a filter wants opened this pass
	table       *caution.TableNode
	procHead    *caution.LabelNode
	filterField *caution.TextFieldNode
	detailHead  *caution.LabelNode
	detailCmd   *caution.LabelNode
	procs       []sys.Proc // newest scan, unsorted
	view        []sys.Proc // filtered + sorted, what the table shows
	filter      string
	sortKey     string
	sortAsc     bool
	selected    int32
	frozen      bool // process list held still; the graphs keep running

	// Persistence: a snapshot goes to saveCh, a background writer drains to
	// the newest and writes atomically, so a burst of resizes never blocks the
	// session goroutine or races the file.
	saveCh     chan prefs
	winW, winH int

	crtOn    bool
	hidden   atomic.Bool
	root     *caution.PanelNode
	notice   string
	noticeAt time.Time
	lastFast sys.Fast
	setMenu  func()

	clock     *caution.LabelNode
	uptime    *caution.LabelNode
	status    *caution.LabelNode
	themeSel  *caution.SelectNode
	lastPct   int       // last percent written to the window title
	lastTitle time.Time // when, so the Cocoa titlebar update stays rate-limited
}

type roundedNode struct {
	n     *caution.PanelNode
	inner bool
}

func startCollector(ctx context.Context) (*sys.Collector, error) {
	if fakeData {
		return sys.StartFake(ctx, fastEvery, slowEvery), nil
	}
	return sys.Start(ctx, fastEvery, slowEvery)
}

func mount(s *caution.Session) caution.Node {
	ctx, cancel := context.WithCancel(context.Background())
	col, err := startCollector(ctx)
	if err != nil {
		cancel()
		return caution.Panel().Bg("#0b0f0d").Kids(
			caution.Label("ctop: cannot read system statistics: " + err.Error()).
				Mono().Color("#ff5c6c").Anchor(center()),
		)
	}

	pf := loadPrefs()
	a := &app{
		ses: s, st: col.Static, selected: -1,
		sortKey: pf.SortKey, sortAsc: pf.SortAsc,
		procMode: viewModeOf(pf.View),
		winW:     pf.WinW, winH: pf.WinH,
		crtOn:  pf.CRT,
		saveCh: make(chan prefs, 8),
		tier:   -1,
	}
	a.effects.Store(startMotion)
	go a.writePrefs(s)
	useFonts(s)
	a.fullscreen = s.Fullscreen()
	root := a.build()
	a.buildProcView()
	a.applyTheme(startTheme)
	a.wireCommands()
	a.wireMenuBar()

	vw, vh := s.Viewport()
	if vw < 100 {
		vw, vh = float64(a.winW), float64(a.winH)
	}
	a.layout(vw, vh)

	s.OnFullscreen(func(on bool) {
		a.fullscreen = on
		a.fillHeader()
	})
	s.OnResize(func(w, h float64) {
		a.layout(w, h)
		// Remember the size for next launch. OnResize is client-debounced (~250ms)
		if w >= minWinW && h >= minWinH {
			a.winW, a.winH = int(w), int(h)
			a.persist()
		}
	})

	go func() {
		defer cancel()
		pump := time.NewTicker(time.Second / pumpHz)
		defer pump.Stop()
		sampledAt := time.Now()
		tick := 0
		var pending *sys.Fast
		flush := func() {
			if f := pending; f != nil {
				pending = nil
				s.Update(func() { a.applyFast(*f) })
			}
		}
		animating := func() bool { return a.effects.Load() != fxOff && !a.hidden.Load() }

		for {
			select {
			case <-s.Done():
				return
			case f := <-col.Fast:
				flush()
				sampledAt = time.Now()
				pending = &f
				if !animating() {
					flush()
				}
			case sl := <-col.Slow:
				s.Update(func() { a.applySlow(sl) })
			case <-pump.C:
				fx := a.effects.Load()
				tick++
				if !animating() {
					flush()
					continue
				}
				if fx == fxReduced && tick%2 == 1 {
					continue
				}
				// how far we are between samples, which is where the graphs
				// should have scrolled to. captured out here because the
				// closure runs later, on the session goroutine.
				frac := float64(time.Since(sampledAt)) / float64(fastEvery)
				f := pending
				pending = nil
				s.Update(func() {
					if f != nil {
						a.applyFast(*f)
					}
					a.animate(frac)
				})
			}
		}
	}()
	return root
}

func (a *app) build() *caution.PanelNode {
	a.backdrop = NewBackdrop()

	a.cpuCard = a.buildCPU().Dock("top")
	a.cards = []*caution.PanelNode{a.buildMem(), a.buildNet(), a.buildDisk(), a.buildThermal()}
	a.statsRow = caution.HStack().Gap(dockGap).Align("stretch").Dock("top")

	content := caution.Dock().Kids(
		a.buildHeader().Dock("top").Height(titlebarH),
		caution.Dock().Pad(contentPad).Gap(dockGap).Kids(
			a.buildFooter().Dock("bottom").Height(footerH),
			a.cpuCard,
			a.statsRow,
			a.buildProcs(), // fill
		),
	)

	stage := caution.Panel().Anchor(fill()).Kids(content.Anchor(fill()))
	a.crt = Apply(stage, a.crtOn)

	a.root = caution.Panel().Bg("$bg").Kids(
		a.backdrop.Node().Anchor(fill()),
		stage,
	)
	return a.root
}

func (a *app) layout(w, h float64) {
	t, short := tierFor(w), h < 760
	if t == a.tier && short == a.short {
		return
	}
	a.tier, a.short = t, short
	cpuH, rowH, detailH := 214.0, 212.0, 66.0
	switch {
	case short:
		cpuH, rowH, detailH = 140, 190, 52
	case h >= 980:
		cpuH, rowH = 250, 224
	}
	a.cpuCard.Height(cpuH)
	a.statsRow.Height(rowH)
	a.detail.Height(detailH)
	shown := a.cards
	if t == tierSmall {
		shown = a.cards[:2]
	}
	a.statsRow.Clear()
	for i, c := range shown {
		w := 1.0
		if i == 0 {
			w = 1.15
		}
		a.statsRow.Add(c.Grow(w))
	}
	a.fillHeader()
}

func (a *app) lightsInset() float64 {
	if !customChrome || a.fullscreen {
		return 0
	}
	return lightsW
}

func (a *app) buildHeader() *caution.PanelNode {
	a.plate = NewPlate()
	a.clock = mono("--:--:--", 12, "$inkDim")
	a.uptime = sans("up --", 11, "$inkFaint")

	a.themeSel = caution.Select(themeNames(), startTheme).Width(120).
		OnSelect(func(i int) { a.applyTheme(i) })

	a.headRow = caution.HStack().Gap(18).Align("center")
	a.header = caution.Panel().Clips().WindowDrag().Kids(
		a.plate.Node().Anchor(fill()),
		caution.Panel().Bg("$edgeSoft").Height(1).
			Anchor(caution.A{Left: caution.Px(0), Right: caution.Px(0), Bottom: caution.Px(0)}),
		a.headRow,
	)
	return a.header
}

func (a *app) fillHeader() {
	if a.headRow == nil || a.tier < 0 {
		return
	}
	a.headRow.Anchor(caution.A{
		Left: caution.Px(14 + a.lightsInset()), Right: caution.Px(14), CenterY: caution.Px(0)})
	a.headRow.Clear()
	a.headRow.Add(caution.HStack().Gap(8).Align("center").Kids(
		caution.Panel().Bg("$accent").Radius(3).Width(10).Height(10),
		sans("ctop", 15, "$ink").Weight(650)))
	a.headRow.Add(caution.Panel().Width(4))
	a.headRow.Add(caution.VStack().Gap(2).Kids(
		sans(a.st.Hostname, 13, "$ink").Weight(600),
		sans(a.st.Platform+" · kernel "+a.st.Kernel, 11, "$inkFaint"),
	))
	if a.tier == tierWide {
		a.headRow.Add(caution.VStack().Gap(2).Kids(
			sans(a.st.CPUModel, 13, "$ink").Weight(600),
			sans(fmt.Sprintf("%d logical cores, %d physical", a.st.Cores, a.st.Physical), 11, "$inkFaint"),
		))
	}
	a.headRow.Add(caution.Panel().Grow(1))
	a.headRow.Add(caution.VStack().Gap(2).Align("end").Kids(a.clock, a.uptime))
	a.headRow.Add(a.themeSel)
}

func (a *app) buildFooter() *caution.PanelNode {
	a.status = sans("Starting collectors…", 11, "$inkFaint")
	return caution.Panel().Kids(
		a.status.Anchor(caution.A{Left: caution.Px(4), CenterY: caution.Px(0)}),
	)
}

func (a *app) coresPaneWidth() float64 {
	return float64(min(a.st.Cores, coreSlots))*coreWidth + 16
}

func (a *app) cpuGraphWidth() float64 {
	w, _ := a.ses.Viewport()
	return max(w-2*contentPad-2*framePad-a.coresPaneWidth()-cpuDockGap, 1)
}

// probeCPU points the scrub cursor at a pointer position over the graph and
// reports the sample under it
func (a *app) probeCPU(x float64, toggle bool) {
	w := a.cpuGraphWidth()
	_, back, _ := a.cpuGraph.ColumnAt(min(max(x/w, 0), 1), w)
	if toggle && back == a.cpuGraph.Pinned() {
		a.clearProbe()
		return
	}
	a.cpuGraph.Pin(back, w)
	a.syncProbe()
}

const noSampleText = "Nothing recorded there yet"

// syncProbe re-points the pinned crosshair at its sample and refreshes the
// readout
func (a *app) syncProbe() {
	back := a.cpuGraph.Pinned()
	if back < 0 {
		return
	}

	if back >= a.cpuGraph.Len() {
		a.clearProbe()
		return
	}

	a.cpuGraph.Pin(back, a.cpuGraphWidth())

	v, _, ok := a.cpuGraph.Sample(back)
	if !ok {
		if a.probeText != noSampleText {
			a.probeText = noSampleText
			a.cpuProbe.SetText(noSampleText)
		}
		return
	}

	when := "now"
	if secs := float64(back) * fastEvery.Seconds(); secs > 0 {
		when = fmt.Sprintf("%.1fs ago", secs)
		if secs >= 60 {
			when = humanDur(time.Duration(back)*fastEvery) + " ago"
		}
	}

	if text := fmt.Sprintf("%s: %.1f%%", when, v); text != a.probeText {
		a.probeText = text
		a.cpuProbe.SetText(text)
	}
}

func (a *app) clearProbe() {
	a.probeText = ""
	a.cpuGraph.Pin(-1, 0)
	a.cpuProbe.SetText("")
}

func (a *app) buildCPU() *caution.PanelNode {
	a.cpuGraph = NewGraph(6, 100, 0, histWide)
	a.cores = NewCores(a.st.Cores)
	a.cpuNow = headline("--.-%")
	a.cpuLoad = headline("-- -- --")
	a.cpuCores = headline(strconv.Itoa(a.st.Cores))
	a.cpuProbe = sans("", 12, "$accent").Weight(600)

	body := caution.Dock().Gap(cpuDockGap).Kids(
		caution.HStack().Gap(28).Align("center").Dock("top").Height(statH).Kids(
			stat(a.cpuNow, sans("total", 11, "$inkFaint")).Width(92),
			stat(a.cpuLoad, sans("load, 1, 5 and 15 min", 11, "$inkFaint")).Width(190),
			stat(a.cpuCores, sans("cores, "+a.st.CPUModel, 11, "$inkFaint")),
			a.cpuProbe,
		),
		caution.Panel().Dock("right").Width(a.coresPaneWidth()).Kids(
			sans("per core", 10.5, "$inkFaint").
				Anchor(caution.A{Left: caution.Px(2), Top: caution.Px(0)}),
			a.cores.Node().
				Anchor(caution.A{Left: caution.Px(0), Right: caution.Px(0), Top: caution.Px(16), Bottom: caution.Px(0)}),
		),
		caution.Panel().Kids(
			a.cpuGraph.Node().Anchor(fill()),
			caution.Glass().Anchor(fill()).
				OnPick(func(x, _ float64, _ caution.Node) { a.probeCPU(x, true) }).
				OnDragTo(func(x, _ float64) { a.probeCPU(x, false) }),
		),
	)
	return a.framed("cpu", body)
}

func (a *app) buildMem() *caution.PanelNode {
	a.memGraph = NewGraph(5, 100, 0, histNarrow)
	a.memMeter = NewMeter(0)
	a.swapMeter = NewMeter(0)
	a.memPct = headline("--")
	a.memUsed = sans("used", 11, "$inkFaint")
	a.memBreak = sans("", 11, "$inkFaint")
	a.swapHead = sans("swap --", 11, "$inkDim")

	body := caution.Dock().Gap(5).Kids(
		stat(a.memPct, a.memUsed).Dock("top").Height(statH),
		a.memMeter.Node().Dock("top").Height(9),
		a.memBreak.Dock("top").Height(14),
		a.swapHead.Dock("top").Height(14),
		a.swapMeter.Node().Dock("top").Height(7),
		a.memGraph.Node(),
	)
	return a.framed("memory", body)
}

func (a *app) buildNet() *caution.PanelNode {
	a.netRxGraph = NewGraph(5, 0, 64*1024, histNarrow)
	a.netTxGraph = NewGraph(5, 0, 64*1024, histNarrow)
	a.netRx = headline("--")
	a.netTx = headline("--")
	a.netTotals = sans("", 11, "$inkFaint")

	body := caution.Dock().Gap(4).Kids(
		caution.HStack().Gap(24).Align("center").Dock("top").Height(statH).Kids(
			stat(a.netRx, sans("received", 11, "$inkFaint")).Width(100),
			stat(a.netTx, sans("sent", 11, "$inkFaint")).Width(100),
		),
		a.netTotals.Dock("top").Height(16),
		sans("received", 10, "$inkFaint").Dock("top").Height(12),
		a.netRxGraph.Node().Dock("top").Height(34),
		sans("sent", 10, "$inkFaint").Dock("top").Height(12),
		a.netTxGraph.Node(),
	)
	return a.framed("network", body)
}

func (a *app) buildDisk() *caution.PanelNode {
	a.diskRead = headline("--")
	a.diskWrite = headline("--")
	a.diskRows = caution.VStack().Gap(6).Align("stretch")

	body := caution.Dock().Gap(8).Kids(
		caution.HStack().Gap(24).Align("center").Dock("top").Height(statH).Kids(
			stat(a.diskRead, sans("read", 11, "$inkFaint")).Width(100),
			stat(a.diskWrite, sans("written", 11, "$inkFaint")).Width(100),
		),
		a.diskRows,
	)
	return a.framed("disks", body)
}

func (a *app) buildThermal() *caution.PanelNode {
	a.tempPeak = headline("--")
	a.tempLabel = sans("peak", 11, "$inkFaint")
	a.tempRows = caution.VStack().Gap(3).Align("stretch")

	body := caution.Dock().Gap(8).Kids(
		stat(a.tempPeak, a.tempLabel).Dock("top").Height(statH),
		a.tempRows,
	)
	return a.framed("thermal", body)
}

func (a *app) buildProcs() *caution.PanelNode {
	a.procHead = sans("--", 11, "$inkFaint")
	a.expanded = map[string]bool{}
	a.reveal = map[string]bool{}

	a.filterField = caution.TextField("").Placeholder("Filter by name, user or PID").Width(280).
		OnInput(func(v string) {
			a.filter = v
			a.refreshProcs()
		})

	a.modeSel = caution.Select([]string{"list", "tree"}, a.procMode).Width(84).
		OnSelect(func(i int) { a.setProcMode(i) })

	a.procHolder = caution.Panel()

	a.detailHead = sans(noProcHead, 11, "$inkFaint")
	a.detailCmd = mono(noProcCmd, 11.5, "$inkDim").Wrap().Selectable()
	a.detail = a.round(caution.Panel().Dock("bottom").Bg("$panelInset").Clips(), true).Kids(
		a.detailHead.Anchor(caution.A{Left: caution.Px(12), Top: caution.Px(8)}),
		a.detailCmd.Anchor(caution.A{Left: caution.Px(12), Right: caution.Px(12), Top: caution.Px(26)}),
		caution.Button("Quit process").Height(20).OnClick(func() { a.quitSelected(false) }).
			Anchor(caution.A{Right: caution.Px(8), Top: caution.Px(5)}),
	)

	body := caution.Dock().Gap(8).Kids(
		caution.HStack().Gap(10).Align("center").Dock("top").Height(28).Kids(a.filterField, a.modeSel),
		a.detail,
		a.procHolder,
	)
	return a.framed("processes", body, a.procHead)
}

func (a *app) setProcMode(mode int) {
	if mode == a.procMode {
		return
	}
	a.procMode = mode
	a.modeSel.SetSelected(mode)
	a.buildProcView()
	a.refreshProcs()
	a.persist()
}

func (a *app) refreshProcs() {
	if a.procMode == viewTree {
		if a.tree != nil {
			a.tree.SetItems(a.forest())
			a.applyExpansion()
		}
		a.updateProcHead(len(a.procs))
		return
	}
	a.refreshTable()
}

func (a *app) selectedProc() (sys.Proc, bool) {
	for _, p := range a.procs {
		if p.PID == a.selected {
			return p, true
		}
	}
	return sys.Proc{}, false
}

func (a *app) setFilter(v string) {
	a.filter = v
	a.filterField.SetValueNow(v)
	a.refreshTable()
}

const (
	noProcHead = "No process selected"
	noProcCmd  = "Click a row to see its full command line."
)

func (a *app) showDetail() {
	p, ok := a.selectedProc()
	if !ok {
		a.detailHead.SetText(noProcHead)
		a.detailCmd.SetText(noProcCmd)
		return
	}
	a.detailHead.SetText(fmt.Sprintf(
		"PID %d · parent %d · %s · %d threads · %s resident · %.1f%% memory · %.1f%% CPU",
		p.PID, p.PPID, p.User, p.Threads, humanBytes(p.RSS), p.MemPct, p.CPU))
	a.detailCmd.SetText(p.Command)
}

// framed wraps a panel body in the standard chrome: the theme's panel fill, a
// hairline border, and a corner title
func (a *app) framed(title string, body *caution.DockNode, extra ...caution.Node) *caution.PanelNode {
	c := a.round(caution.Panel().Bg("$panel").Border("$edgeSoft", 1).Clips(), false).Kids(
		sans(strings.ToUpper(title), 11, "$inkDim").Weight(650).
			Anchor(caution.A{Left: caution.Px(14), Top: caution.Px(10)}),
		body.Anchor(caution.A{
			Left: caution.Px(framePad), Right: caution.Px(framePad),
			Top: caution.Px(cardHeadH), Bottom: caution.Px(10)}),
	)
	if len(extra) > 0 {
		c.Add(caution.HStack().Gap(8).Align("center").Height(22).
			Anchor(caution.A{Right: caution.Px(14), Top: caution.Px(5)}).Kids(extra...))
	}
	return c
}

func (a *app) round(n *caution.PanelNode, inner bool) *caution.PanelNode {
	a.rounded = append(a.rounded, roundedNode{n, inner})
	return n.Radius(a.radiusFor(themes[startTheme], inner))
}

func (a *app) radiusFor(t theme, inner bool) float64 {
	r := panelRadius(t)
	if inner {
		r = max(0, r-2)
	}
	return r
}

func headline(text string) *caution.LabelNode { return sans(text, 21, "$ink").Weight(650) }

func stat(value, label *caution.LabelNode) *caution.StackNode {
	return caution.VStack().Gap(1).Align("start").Kids(value, label)
}

func (a *app) writePrefs(s *caution.Session) {
	for {
		select {
		case <-s.Done():
			return
		case p := <-a.saveCh:
		drain:
			for {
				select {
				case p = <-a.saveCh:
				default:
					break drain
				}
			}
			savePrefs(p)
		}
	}
}

// persist snapshots the current choices and queues them.
func (a *app) persist() {
	view := "list"
	if a.procMode == viewTree {
		view = "tree"
	}
	select {
	case a.saveCh <- prefs{
		Theme: themes[a.themeIdx].Name, Motion: motionName(a.effects.Load()),
		View: view, SortKey: a.sortKey, SortAsc: a.sortAsc,
		CRT: a.crtOn, WinW: a.winW, WinH: a.winH,
	}:
	default: // full: a newer snapshot is already queued, drop this one
	}
}

// wireCommands installs the menu bar and the keyboard shortcuts
func (a *app) wireCommands() {
	a.ses.SetTitle("ctop: " + a.st.Hostname)

	sortItems := []caution.MenuItem{}
	for _, c := range []struct{ title, key, combo string }{
		{"Sort by CPU", "cpu", "shift+cmd+c"},
		{"Sort by memory", "mem", "shift+cmd+m"},
		{"Sort by resident size", "rss", "shift+cmd+r"},
		{"Sort by PID", "pid", "shift+cmd+i"},
		{"Sort by name", "command", "shift+cmd+n"},
	} {
		key := c.key
		a.ses.OnShortcut(c.combo, func() { a.sortBy(key) })
		sortItems = append(sortItems, caution.MenuItem{
			Title: c.title, Shortcut: c.combo, OnPick: func() { a.sortBy(key) },
		})
	}

	var themeItems []caution.MenuItem
	for i, t := range themes {
		if i > 0 && t.Classic && !themes[i-1].Classic {
			themeItems = append(themeItems, caution.MenuItem{Sep: true})
		}
		item := caution.MenuItem{Title: t.Name, OnPick: func() { a.applyTheme(i) }}
		if i < 9 {
			item.Shortcut = strconv.Itoa(i + 1)
			a.ses.OnShortcut("cmd+"+item.Shortcut, func() { a.applyTheme(i) })
		}
		themeItems = append(themeItems, item)
	}

	focusFilter := func() { a.filterField.Focus() }
	clearFilter := func() { a.setFilter("") }
	toggleFreeze := func() {
		a.frozen = !a.frozen
		a.refreshTable()
	}
	revealSelected := func() {
		if n := a.procView(); n != nil {
			n.Base().Reveal()
		}
	}
	clearSelection := func() {
		a.selected = -1
		switch n := a.procView().(type) {
		case *caution.TreeNode:
			n.SetSelectedKey("")
		case *caution.TableNode:
			n.SetSelectedKey("")
		}
		a.showDetail()
	}
	// Deselect drops the scrub pin and the process selection together.
	//
	// This is shift-cmd-A instead  of <esc> because that wouldn't reach the app.
	//
	// caution only dispatches registered combos when cmd/ctrl/alt is held, and
	// the terminal consumes a bare Escape itself to clear text selection
	deselect := func() {
		a.clearProbe()
		clearSelection()
	}
	a.ses.OnShortcut("shift+cmd+a", deselect)

	a.ses.OnShortcut("cmd+backspace", func() { a.quitSelected(false) })
	a.ses.OnShortcut("cmd+alt+backspace", func() { a.quitSelected(true) })
	a.ses.OnShortcut("cmd+f", focusFilter)
	a.ses.OnShortcut("cmd+k", clearFilter)
	a.ses.OnShortcut("cmd+p", toggleFreeze)

	setFX := func(level int32) func() {
		return func() {
			a.effects.Store(level)
			a.refreshStatus()
			a.persist()
		}
	}

	a.ses.OnShortcut("cmd+e", func() { a.toggleCRT(); a.setMenu() })

	a.setMenu = func() {
		a.ses.SetMenu(
			caution.Menu{Title: "View", Items: []caution.MenuItem{
				{Title: "Theme", Items: themeItems},
				{Title: "CRT effect: " + onoff(a.crtOn), Shortcut: "e", OnPick: func() {
					a.toggleCRT()
					a.setMenu()
				}},
				{Sep: true},
				{Title: "Motion", Items: []caution.MenuItem{
					{Title: "Full (30 fps)", OnPick: setFX(fxFull)},
					{Title: "Reduced (15 fps)", OnPick: setFX(fxReduced)},
					{Title: "Off (repaint only on new data)", OnPick: setFX(fxOff)},
				}},
				{Sep: true},
				{Title: "Freeze process list", Shortcut: "p", OnPick: toggleFreeze},
			}},
			caution.Menu{Title: "Processes", Items: append(slices.Clone(sortItems),
				caution.MenuItem{Sep: true},
				caution.MenuItem{Title: "Focus filter", Shortcut: "f", OnPick: focusFilter},
				caution.MenuItem{Title: "Clear filter", Shortcut: "k", OnPick: clearFilter},
				caution.MenuItem{Sep: true},
				caution.MenuItem{Title: "Scroll to selection", OnPick: revealSelected},
				caution.MenuItem{Title: "Deselect", Shortcut: "shift+cmd+a", OnPick: deselect},
				caution.MenuItem{Sep: true},
				caution.MenuItem{Title: "Quit process", OnPick: func() { a.quitSelected(false) }},
				caution.MenuItem{Title: "Force quit process…", OnPick: func() { a.quitSelected(true) }},
			)},
		)
	}
	a.setMenu()
}

func (a *app) toggleCRT() {
	a.crtOn = !a.crtOn
	a.crt.Set(a.crtOn)
	a.persist()
}

func onoff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func (a *app) sortBy(key string) {
	a.sortKey = key
	switch key {
	case "cpu", "mem", "rss", "thr":
		a.sortAsc = false
	default:
		a.sortAsc = true
	}
	a.table.SortBy(key, a.sortDir())
	a.refreshTable()
	a.persist()
}

func (a *app) applyFast(f sys.Fast) {
	a.lastFast = f
	a.cpuGraph.Push(f.CPUTotal)
	a.syncProbe() // the pin aged by one sample. refresh its readout
	a.cores.Set(f.CPUCores)
	a.cpuNow.SetText(fmt.Sprintf("%.1f%%", f.CPUTotal))
	a.cpuNow.Color(loadColor(f.CPUTotal / 100))
	a.cpuLoad.SetText(fmt.Sprintf("%.2f %.2f %.2f", f.Load[0], f.Load[1], f.Load[2]))

	if f.MemTotal > 0 {
		used := float64(f.MemUsed) / float64(f.MemTotal)
		a.memGraph.Push(used * 100)
		a.memMeter.Set(used)
		a.memPct.SetText(fmt.Sprintf("%.1f%%", used*100))
		a.memPct.Color(loadColor(used))
		a.memUsed.SetText(fmt.Sprintf("used, %s of %s", humanBytes(f.MemUsed), humanBytes(f.MemTotal)))
		a.memBreak.SetText(fmt.Sprintf("wired %s · active %s · available %s",
			humanBytes(f.MemWired), humanBytes(f.MemActive), humanBytes(f.MemAvail)))
	}
	if f.SwapTotal > 0 {
		sw := float64(f.SwapUsed) / float64(f.SwapTotal)
		a.swapMeter.Set(sw)
		a.swapHead.SetText(fmt.Sprintf("swap %s of %s, %.0f%%",
			humanBytes(f.SwapUsed), humanBytes(f.SwapTotal), sw*100))
	} else {
		a.swapHead.SetText("swap disabled")
	}

	a.netRxGraph.Push(f.NetRx)
	a.netTxGraph.Push(f.NetTx)
	iface := f.NetIface
	if iface == "" {
		iface = "n/a"
	}
	a.netRx.SetText(humanRate(f.NetRx))
	a.netTx.SetText(humanRate(f.NetTx))
	a.netTotals.SetText(fmt.Sprintf("%s · %s in, %s out since boot",
		iface, humanBytes(f.NetRxTotal), humanBytes(f.NetTxTotal)))

	a.diskRead.SetText(humanRate(f.DiskRead))
	a.diskWrite.SetText(humanRate(f.DiskWrite))

	if pct := int(f.CPUTotal + 0.5); pct != a.lastPct && f.Time.Sub(a.lastTitle) >= titleEvery {
		a.lastPct, a.lastTitle = pct, f.Time
		a.ses.SetTitle(fmt.Sprintf("ctop: %s, %d%% cpu", a.st.Hostname, pct))
	}

	if a.effects.Load() == fxOff {
		a.animate(0)
		a.cores.Ease(1)
		a.memMeter.Ease(1)
		a.swapMeter.Ease(1)
		for _, m := range a.diskMeter {
			m.Ease(1)
		}
		for _, m := range a.tempMeter {
			m.Ease(1)
		}
	}

	a.clock.SetText(f.Time.Format("15:04:05"))
	a.uptime.SetText("up " + humanDur(f.Uptime))
	a.refreshStatus()
}

func (a *app) animate(frac float64) {
	const alpha = 0.22 // per-tick approach; ~8 ticks to close a gap visibly

	a.cpuGraph.Shift(frac)
	a.memGraph.Shift(frac)
	a.netRxGraph.Shift(frac)
	a.netTxGraph.Shift(frac)

	a.syncProbe()

	a.cores.Ease(alpha)
	a.memMeter.Ease(alpha)
	a.swapMeter.Ease(alpha)
	for _, m := range a.diskMeter {
		m.Ease(alpha)
	}
	for _, m := range a.tempMeter {
		m.Ease(alpha)
	}
}

func (a *app) refreshStatus() {
	fps := "Motion off"
	switch a.effects.Load() {
	case fxFull:
		fps = fmt.Sprintf("%d fps", pumpHz)
	case fxReduced:
		fps = fmt.Sprintf("%d fps", pumpHz/2)
	}
	state := fmt.Sprintf("Sampling every %v, processes every %v · %s · %d samples of history",
		fastEvery, slowEvery, fps, histWide)
	if a.frozen {
		state = "Process list frozen, ⌘P resumes · " + state
	}
	if a.notice != "" && time.Since(a.noticeAt) < noticeFor {
		state = a.notice + " · " + state
	}
	a.status.SetText(state)
}

func (a *app) applySlow(s sys.Slow) {
	a.setDisks(s.Disks)
	a.setTemps(s.Temps)
	a.setStatusItem(s.Procs)
	if a.frozen {
		return // reading a row is impossible if it moves out from under you
	}
	a.procs = s.Procs
	a.refreshProcs()
}

func (a *app) setDisks(disks []sys.Disk) {
	if len(disks) != len(a.diskMeter) {
		a.diskRows.Clear()
		a.diskMeter = a.diskMeter[:0]
		for _, d := range disks {
			m := NewMeter(0)
			m.SetPal(a.pal)
			a.diskMeter = append(a.diskMeter, m)
			a.diskRows.Add(caution.VStack().Gap(3).Align("stretch").Kids(
				sans(diskCaption(d), 11, "$inkDim"),
				m.Node().Fixed(7),
			))
		}
	}
	for i, d := range disks {
		if i < len(a.diskMeter) {
			a.diskMeter[i].Set(d.Percent / 100)
			a.diskMeter[i].Node()
		}
		if row := nthChild(a.diskRows, i); row != nil {
			if cap, ok := nthChild(row, 0).(*caution.LabelNode); ok {
				cap.SetText(diskCaption(d))
			}
		}
	}
}

func (a *app) setTemps(temps []sys.Temp) {
	if len(temps) == 0 {
		a.tempPeak.SetText("--")
		a.tempLabel.SetText("no sensors")
		a.tempRows.Clear()
		a.tempMeter = a.tempMeter[:0]
		return
	}
	a.tempPeak.SetText(fmt.Sprintf("%.0f °C", temps[0].C))
	a.tempLabel.SetText("peak")

	rows := sys.GroupTemps(temps)
	if len(rows) != len(a.tempMeter) {
		a.tempRows.Clear()
		a.tempMeter = a.tempMeter[:0]
		for _, t := range rows {
			m := NewMeter(0)
			m.SetPal(a.pal)
			a.tempMeter = append(a.tempMeter, m)
			a.tempRows.Add(caution.Panel().Fixed(16).Kids(
				mono(tempCaption(t), 10.5, "$inkDim").
					Anchor(caution.A{Left: caution.Px(0), CenterY: caution.Px(0)}),
				m.Node().Anchor(caution.A{
					Left: caution.Px(tempLabelW), Right: caution.Px(0),
					Top: caution.Px(3), Bottom: caution.Px(3),
				}),
			))
		}
	}
	for i, t := range rows {
		frac := tempFrac(t)
		a.tempMeter[i].Set(frac)
		a.tempMeter[i].Node()
		if row := nthChild(a.tempRows, i); row != nil {
			if cap, ok := nthChild(row, 0).(*caution.LabelNode); ok {
				cap.SetText(tempCaption(t))
				cap.Color(loadColor(frac))
			}
		}
	}
}

func tempFrac(t sys.Temp) float64 {
	ceiling := t.Crit
	if ceiling <= 0 {
		ceiling = t.High
	}
	if ceiling <= 0 {
		ceiling = 100
	}
	return min(max(t.C/ceiling, 0), 1)
}

const tempLabelW = 76

func tempCaption(t sys.Temp) string {
	return fmt.Sprintf("%-4s  %.0f °C", t.Class, t.C)
}

func diskCaption(d sys.Disk) string {
	return fmt.Sprintf("%s · %s of %s · %.0f%%",
		d.Mount, humanBytes(d.Used), humanBytes(d.Total), d.Percent)
}

func nthChild(n caution.Node, i int) caution.Node {
	if i < 0 || i >= n.NumKids() {
		return nil
	}
	return n.Kid(i)
}

func (a *app) refreshTable() {
	if a.table == nil || a.procMode != viewFlat {
		return
	}
	q := strings.ToLower(strings.TrimSpace(a.filter))
	a.view = a.view[:0]
	for _, p := range a.procs {
		if q != "" && !matches(p, q) {
			continue
		}
		a.view = append(a.view, p)
	}

	asc := a.sortAsc
	sort.SliceStable(a.view, func(i, j int) bool {
		x, y := a.view[i], a.view[j]
		var less bool
		switch a.sortKey {
		case "pid":
			less = x.PID < y.PID
		case "user":
			less = x.User < y.User
		case "mem":
			less = x.MemPct < y.MemPct
		case "rss":
			less = x.RSS < y.RSS
		case "thr":
			less = x.Threads < y.Threads
		case "command":
			less = strings.ToLower(x.Command) < strings.ToLower(y.Command)
		default: // cpu
			less = x.CPU < y.CPU
		}
		if asc {
			return less
		}
		return !less
	})

	a.table.SetRowCount(len(a.view)).RefreshRows()

	if a.selected >= 0 {
		a.table.SetSelectedKey(strconv.Itoa(int(a.selected)))
	}
	a.showDetail()

	a.updateProcHead(len(a.view))
}

// updateProcHead reports how many processes are on screen out of how many
// exist
func (a *app) updateProcHead(shown int) {
	var busy float64
	for _, p := range a.procs {
		busy += p.CPU
	}
	label := fmt.Sprintf("%d processes · %.0f%% total CPU", shown, busy)
	if shown != len(a.procs) {
		label = fmt.Sprintf("%d of %d processes · %.0f%% total CPU", shown, len(a.procs), busy)
	}
	a.procHead.SetText(label)
}

func matches(p sys.Proc, q string) bool {
	return strings.Contains(strings.ToLower(p.Command), q) ||
		strings.Contains(strings.ToLower(p.User), q) ||
		strings.HasPrefix(strconv.Itoa(int(p.PID)), q)
}

func (a *app) rows(start, end int) [][]string {
	if start < 0 {
		start = 0
	}
	if end >= len(a.view) {
		end = len(a.view) - 1
	}
	out := make([][]string, 0, max(end-start+1, 0))
	for i := start; i <= end; i++ {
		out = append(out, a.flatCells(a.view[i]))
	}
	return out
}

func (a *app) applyTheme(i int) {
	if i < 0 || i >= len(themes) {
		return
	}
	t := themes[i]
	a.themeIdx = i
	a.pal = t.Pal
	a.ses.SetTheme(t.Tokens)
	a.ses.SetMetrics(metricsFor(t))
	a.themeSel.SetSelected(i)
	for _, r := range a.rounded {
		r.n.Radius(a.radiusFor(t, r.inner))
	}
	if t.Classic {
		a.header.Bg("#00000000")
	} else {
		a.header.Bg("$titlebar")
	}

	a.backdrop.SetPal(t.Pal)
	a.plate.SetPal(t.Pal)
	a.crt.SetPal(t.Pal)
	a.cpuGraph.SetPal(t.Pal)
	a.cores.SetPal(t.Pal)
	a.memGraph.SetPal(t.Pal)
	a.memMeter.SetPal(t.Pal)
	a.swapMeter.SetPal(t.Pal)
	a.netRxGraph.SetPal(t.Pal)
	a.netTxGraph.SetPal(t.Pal)
	for _, m := range a.diskMeter {
		m.SetPal(t.Pal)
	}
	for _, m := range a.tempMeter {
		m.SetPal(t.Pal)
	}
	a.persist()
}

func loadColor(frac float64) string {
	switch {
	case frac > 0.85:
		return "$crit"
	case frac > 0.6:
		return "$warn"
	default:
		return "$ink"
	}
}

func sans(text string, size float64, color string) *caution.LabelNode {
	return caution.Label(text).FontSize(size).Color(color)
}

func mono(text string, size float64, color string) *caution.LabelNode {
	return caution.Label(text).Mono().FontSize(size).Color(color)
}

func fill() caution.A {
	return caution.A{Left: caution.Px(0), Right: caution.Px(0), Top: caution.Px(0), Bottom: caution.Px(0)}
}

func center() caution.A {
	return caution.A{CenterX: caution.Px(0), CenterY: caution.Px(0)}
}

func main() {
	serve := flag.Bool("serve", false, "serve browsers over HTTP instead of opening a window")
	addr := flag.String("addr", ":8080", `listen address for -serve: ":8080" or "unix:/path.sock"`)
	motion := flag.String("motion", "", `animation: "full" (30fps), "reduced" (15fps), or "off" (repaint only on new data); default is whatever was last used`)
	systemBar := flag.Bool("system-titlebar", false, "keep the macOS titlebar instead of drawing our own")
	shot := flag.String("shot", "", "render one frame offscreen to this PNG and exit")
	settle := flag.Float64("settle", 1200, "milliseconds to let data arrive before -shot")
	clicks := flag.String("clicks", "", `synthetic input before -shot, e.g. "600,300@200"`)
	shotW := flag.Int("w", 1440, "window width for -shot")
	shotH := flag.Int("h", 900, "window height for -shot")
	flag.Parse()

	pf := loadPrefs()
	startTheme, _ = themeIndex(pf.Theme)
	startMotion, _ = motionLevel(pf.Motion)
	if *motion != "" {
		level, ok := motionLevel(*motion)
		if !ok {
			log.Fatalf("ctop: -motion must be full, reduced, or off (got %q)", *motion)
		}
		startMotion = level
	}

	w, h := pf.WinW, pf.WinH
	if *shot != "" {
		w, h = *shotW, *shotH
	}
	customChrome = !*systemBar
	menuBar = runtime.GOOS == "darwin" && !*serve && *shot == ""
	fakeData = *shot != ""

	caution.ServeClient()
	if *serve && !native.InBundle() {
		log.Printf("ctop serving on %s", *addr)
		log.Fatal(caution.Serve(*addr, mount))
	}
	if err := native.Run(mount, native.Options{
		Title: "ctop", W: w, H: h, MaxFPS: motionFPS(startMotion),
		CustomTitlebar: customChrome, TitlebarStyle: "tall",
		Shot: *shot, SettleMs: *settle, Clicks: *clicks,
	}); err != nil {
		log.Fatal(err)
	}
}
