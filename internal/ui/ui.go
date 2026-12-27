// Package ui implements Spixr's Gio-based window, input handling and drawing.
package ui

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/font/gofont"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"spixr/internal/config"
	"spixr/internal/imaging"
	"spixr/internal/loader"
	"spixr/internal/recent"
	"spixr/internal/scan"
	"spixr/internal/sequence"
	"spixr/internal/view"
)

const (
	defaultWindowW = 1280
	defaultWindowH = 800

	toastShort  = 1500 * time.Millisecond
	toastMedium = 2300 * time.Millisecond
	toastLong   = 4200 * time.Millisecond
	toastHint   = 3600 * time.Millisecond
)

// Options is the startup state passed from main to the UI.
type Options struct {
	Config      config.Config
	RootDir     string
	Entries     []scan.Entry
	InitialPath string
}

type texture struct {
	op    paint.ImageOp
	w, h  int
	alpha bool
}

func newTexture(img *image.NRGBA) *texture {
	if img == nil {
		return nil
	}
	sz := img.Bounds().Size()
	if sz.X <= 0 || sz.Y <= 0 {
		return nil
	}
	return &texture{
		op:    paint.NewImageOp(img),
		w:     sz.X,
		h:     sz.Y,
		alpha: imaging.HasTransparency(img),
	}
}

// App holds all viewer state. It is owned by the window event goroutine; the
// loader's result-forwarding goroutine communicates only through channels.
type App struct {
	w      *app.Window
	cfg    config.Config
	bg     color.NRGBA
	shaper *text.Shaper

	rootDir     string
	currentSort string
	seq         *sequence.Sequence
	ld          *loader.Loader
	results     chan loader.Result
	done        chan struct{}

	view      view.State
	rotations map[string]int
	failed    map[string]string
	allFailed bool
	firstFail string

	tex          *texture
	currentPath  string
	currentSize  int64
	pendingToken uint64
	pendingDir   int

	infoOn        bool
	helpOpen      bool
	promptOpen    bool
	promptEditor  widget.Editor
	promptErr     string
	completionIdx int
	recents       []string

	toastText  string
	toastErr   bool
	toastUntil time.Time

	// Pointer state (mouse wheel zoom/navigation, drag pan, double-click).
	pointerTag      struct{}
	pointerDown     bool
	pointerID       pointer.ID
	dragLast        f32.Point
	lastClickAt     time.Time
	lastClickPos    f32.Point
	lastClickValid  bool
	scrollAccum     f32.Point
	lastScrollAt    time.Time
	lastNavAt       time.Time
	lastScroll      pointer.Event
	lastScrollValid bool
	x11Backend      bool

	fullscreen  bool
	restoreDp   image.Point
	winW, winH  int
	pxPerDp     float32
	previewEdge int
	lastTitle   string
	held        map[key.Name]bool
}

// Run creates the window and runs the event loop until the window is closed.
// On desktop platforms it must be called from a goroutine while the main
// goroutine calls app.Main.
func Run(opts Options) error {
	w := new(app.Window)
	a := newApp(w, opts)
	return a.loop()
}

func newApp(w *app.Window, opts Options) *App {
	a := &App{
		w:           w,
		cfg:         opts.Config,
		bg:          parseColor(opts.Config.Background, color.NRGBA{R: 0x12, G: 0x14, B: 0x1A, A: 0xFF}),
		rootDir:     opts.RootDir,
		rotations:   make(map[string]int),
		failed:      make(map[string]string),
		held:        make(map[key.Name]bool),
		results:     make(chan loader.Result, 64),
		done:        make(chan struct{}),
		infoOn:      opts.Config.ShowInfo,
		fullscreen:  opts.Config.FullscreenOnStart,
		restoreDp:   image.Pt(defaultWindowW, defaultWindowH),
		previewEdge: 2560,
		pxPerDp:     1,
	}
	a.shaper = text.NewShaper(text.NoSystemFonts(), text.WithCollection(gofont.Collection()))
	a.currentSort = a.cfg.Sort
	if a.currentSort == "" {
		a.currentSort = "natural"
	}

	mode := sequence.Ordered
	if a.cfg.Mode == "random" {
		mode = sequence.Random
	}
	a.seq = sequence.New(opts.Entries, mode, a.cfg.Wrap, nil)
	if opts.InitialPath != "" {
		a.seq.SelectPath(opts.InitialPath)
	}

	a.ld = loader.New(loader.Options{
		Workers:       a.cfg.DecodeWorkers,
		CacheBytes:    int64(a.cfg.MemoryBudgetMB) * 1024 * 1024,
		MaxMegapixels: a.cfg.MaxImageMegapixels,
		PreviewEdge:   a.previewEdge,
	})

	a.promptEditor.SingleLine = true
	a.promptEditor.Submit = true
	a.promptEditor.InputHint = key.HintURL

	a.recents = recent.Load()
	a.rememberDir(a.rootDir)

	// Size resets the window mode to Windowed, so fullscreen must be applied
	// afterwards.
	w.Option(
		app.Title("Spixr"),
		app.Size(defaultWindowW, defaultWindowH),
		app.MinSize(360, 240),
	)
	if a.fullscreen {
		w.Option(app.Fullscreen.Option())
	}
	a.lastTitle = "Spixr"

	if a.seq.Len() > 0 {
		if e, ok := a.seq.Current(); ok {
			a.showEntry(e, 1, false)
		}
	}
	a.setToast("Press ? for keyboard help", false, toastHint)

	go a.forwardResults()
	return a
}

func (a *App) forwardResults() {
	for res := range a.ld.Results() {
		select {
		case a.results <- res:
			a.w.Invalidate()
		case <-a.done:
			return
		}
	}
}

func (a *App) loop() error {
	defer func() {
		// Unblock the forwarding goroutine, then stop the loader's workers.
		close(a.done)
		a.ld.Close()
	}()

	var ops op.Ops
	for {
		switch e := a.w.Event().(type) {
		case app.DestroyEvent:
			return e.Err
		case app.ConfigEvent:
			a.fullscreen = e.Config.Mode == app.Fullscreen
			if !e.Config.Focused {
				clear(a.held)
			}
		case app.X11ViewEvent:
			a.x11Backend = true
		case app.WaylandViewEvent:
			a.x11Backend = false
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			a.frame(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

func (a *App) frame(gtx layout.Context) {
	a.drainResults()
	win := gtx.Constraints.Max
	a.winW, a.winH = win.X, win.Y
	if gtx.Metric.PxPerDp > 0 {
		a.pxPerDp = gtx.Metric.PxPerDp
	}
	a.updatePreviewEdge(win.X, win.Y)

	if !a.promptOpen {
		a.pollViewerKeys(gtx)
	}
	if a.promptOpen {
		a.handlePromptInput(gtx)
	}
	a.pollPointer(gtx)
	a.draw(gtx)
}

func (a *App) drainResults() {
	for {
		select {
		case res := <-a.results:
			a.handleResult(res)
		default:
			return
		}
	}
}

func (a *App) updatePreviewEdge(w, h int) {
	edge := max(w, h)
	if edge > 4096 {
		edge = 4096
	}
	if edge < 640 {
		edge = 640
	}
	if edge != a.previewEdge {
		a.previewEdge = edge
		a.ld.SetPreviewEdge(edge)
	}
}

func (a *App) setToast(text string, isErr bool, ttl time.Duration) {
	a.toastText = text
	a.toastErr = isErr
	a.toastUntil = time.Now().Add(ttl)
}

func (a *App) updateTitle(name string) {
	title := "Spixr"
	if name != "" {
		title = name + " — Spixr"
	}
	if title == a.lastTitle {
		return
	}
	a.lastTitle = title
	a.w.Option(app.Title(title))
}

func (a *App) quit() {
	a.w.Perform(system.ActionClose)
}

// ---------------------------------------------------------------------------
// Key handling
// ---------------------------------------------------------------------------

// viewerKeys matches every non-system key event regardless of modifiers. The
// per-key handlers decide which modifier combinations are acceptable; without
// listing modifiers as Optional, Gio would filter out shifted keys such as
// "?" and "+" before they reach us.
var viewerKeys = key.Filter{
	Optional: key.ModShift | key.ModCtrl | key.ModAlt | key.ModSuper | key.ModCommand,
}

// pollViewerKeys handles global shortcuts and help-overlay keys. While the
// open-directory prompt is active it is not called, so the text editor owns
// keyboard input.
func (a *App) pollViewerKeys(gtx layout.Context) {
	for {
		ev, ok := gtx.Event(viewerKeys)
		if !ok {
			break
		}
		ke, ok := ev.(key.Event)
		if !ok {
			continue
		}
		if a.helpOpen {
			a.handleHelpKey(ke)
			continue
		}
		if a.promptOpen {
			break
		}
		a.handleViewerKey(gtx, ke)
	}
}

// keyAction filters out key releases and repeated presses of toggle keys. It
// records the pressed state so held keys do not flicker toggles.
func (a *App) keyAction(ke key.Event, toggle bool) bool {
	switch ke.State {
	case key.Release:
		delete(a.held, ke.Name)
		return false
	case key.Press:
		if toggle && a.held[ke.Name] {
			return false
		}
		a.held[ke.Name] = true
		return true
	default:
		return false
	}
}

func hasSystemMod(m key.Modifiers) bool {
	return m.Contain(key.ModCtrl | key.ModAlt | key.ModSuper | key.ModCommand)
}

func hasShift(m key.Modifiers) bool {
	return m.Contain(key.ModShift)
}

func (a *App) handleHelpKey(ke key.Event) {
	if ke.State == key.Release {
		delete(a.held, ke.Name)
		return
	}
	if ke.State != key.Press {
		return
	}
	switch ke.Name {
	case key.NameEscape, "?":
		if a.held[ke.Name] {
			return
		}
		// Keep the key marked as held until its release arrives, so key
		// repeat cannot immediately reopen or re-close the overlay.
		a.held[ke.Name] = true
		a.helpOpen = false
	case "Q":
		if hasSystemMod(ke.Modifiers) || hasShift(ke.Modifiers) || a.held[ke.Name] {
			return
		}
		a.held[ke.Name] = true
		a.quit()
	}
}

func (a *App) handleViewerKey(gtx layout.Context, ke key.Event) {
	if ke.State == key.Release {
		delete(a.held, ke.Name)
		return
	}
	if ke.State != key.Press {
		return
	}
	mods := ke.Modifiers
	name := ke.Name

	// Arrow keys: navigate; Shift+arrows pan.
	if name == key.NameLeftArrow || name == key.NameRightArrow || name == key.NameUpArrow || name == key.NameDownArrow {
		if hasSystemMod(mods) {
			return
		}
		if !a.keyAction(ke, false) {
			return
		}
		shift := hasShift(mods)
		switch name {
		case key.NameLeftArrow:
			if shift {
				a.pan(-1, 0)
			} else {
				a.navigate(-1)
			}
		case key.NameRightArrow:
			if shift {
				a.pan(1, 0)
			} else {
				a.navigate(1)
			}
		case key.NameUpArrow:
			if shift {
				a.pan(0, -1)
			}
		case key.NameDownArrow:
			if shift {
				a.pan(0, 1)
			}
		}
		return
	}

	// Space advances to the next image, like Right arrow (repeats allowed).
	if name == key.NameSpace {
		if hasSystemMod(mods) || hasShift(mods) {
			return
		}
		if a.keyAction(ke, false) {
			a.navigate(1)
		}
		return
	}

	// Home/End jump within sorted order.
	if name == key.NameHome || name == key.NameEnd {
		if hasSystemMod(mods) || hasShift(mods) {
			return
		}
		if !a.keyAction(ke, true) {
			return
		}
		a.jumpExtreme(name == key.NameHome)
		return
	}

	if name == key.NameF5 {
		if hasSystemMod(mods) || hasShift(mods) {
			return
		}
		if a.keyAction(ke, true) {
			a.rescan()
		}
		return
	}
	if name == key.NameF11 {
		if hasSystemMod(mods) {
			return
		}
		if a.keyAction(ke, true) {
			a.toggleFullscreen()
		}
		return
	}
	if name == key.NameEscape {
		if hasSystemMod(mods) || hasShift(mods) {
			return
		}
		if !a.keyAction(ke, true) {
			return
		}
		if a.fullscreen {
			a.exitFullscreen()
		}
		return
	}

	// Symbol and digit keys. Symbol names already reflect Shift, so Shift is
	// allowed here; Ctrl/Alt/Super combinations are left to the desktop.
	switch name {
	case "+", "=":
		if hasSystemMod(mods) {
			return
		}
		if a.keyAction(ke, false) {
			a.zoomIn()
		}
		return
	case "-":
		if hasSystemMod(mods) {
			return
		}
		if a.keyAction(ke, false) {
			a.zoomOut()
		}
		return
	case "0":
		if hasSystemMod(mods) {
			return
		}
		if a.keyAction(ke, true) {
			a.fitToWindow()
		}
		return
	case "1":
		if hasSystemMod(mods) {
			return
		}
		if a.keyAction(ke, true) {
			a.actualPixels()
		}
		return
	case "[":
		if hasSystemMod(mods) {
			return
		}
		if a.keyAction(ke, true) {
			a.rotate(-90)
		}
		return
	case "]":
		if hasSystemMod(mods) {
			return
		}
		if a.keyAction(ke, true) {
			a.rotate(90)
		}
		return
	case "\\":
		if hasSystemMod(mods) {
			return
		}
		if a.keyAction(ke, true) {
			a.rotate(180)
		}
		return
	case "?":
		if hasSystemMod(mods) {
			return
		}
		if !a.keyAction(ke, true) {
			return
		}
		a.helpOpen = true
		a.resetPointerGesture()
		return
	}

	// Letter shortcuts: unmodified lowercase letters only (Gio reports them
	// as uppercase names with no Shift modifier).
	if hasSystemMod(mods) || hasShift(mods) {
		return
	}
	switch name {
	case "H":
		if a.keyAction(ke, false) {
			a.pan(-1, 0)
		}
	case "L":
		if a.keyAction(ke, false) {
			a.pan(1, 0)
		}
	case "K":
		if a.keyAction(ke, false) {
			a.pan(0, -1)
		}
	case "J":
		if a.keyAction(ke, false) {
			a.pan(0, 1)
		}
	case "R":
		if a.keyAction(ke, true) {
			a.toggleRandom()
		}
	case "T":
		if a.keyAction(ke, true) {
			a.cycleCTimeSort()
		}
	case "I":
		if a.keyAction(ke, true) {
			a.infoOn = !a.infoOn
		}
	case "O":
		if a.keyAction(ke, true) {
			a.openPrompt(gtx)
		}
	case "F":
		if a.keyAction(ke, true) {
			a.toggleFullscreen()
		}
	case "Q":
		if a.keyAction(ke, true) {
			a.quit()
		}
	}
}

func (a *App) openPrompt(gtx layout.Context) {
	a.helpOpen = false
	a.promptOpen = true
	a.promptErr = ""
	a.completionIdx = 0
	a.promptEditor.SetText("")
	a.resetPointer()
	clear(a.held)
	gtx.Execute(key.FocusCmd{Tag: &a.promptEditor})
}

func (a *App) closePrompt(gtx layout.Context) {
	a.promptOpen = false
	a.promptErr = ""
	a.completionIdx = 0
	a.promptEditor.SetText("")
	clear(a.held)
	gtx.Execute(key.FocusCmd{Tag: nil})
}

func (a *App) handlePromptInput(gtx layout.Context) {
	if !a.promptOpen {
		return
	}

	// Editor text events are consumed by Editor.Update. Esc, Tab, Up/Down and
	// Ctrl+U are handled through explicit filters so they drive completion
	// instead of reaching the viewer or moving the editor caret.
	for {
		ev, ok := gtx.Event(
			key.Filter{Name: key.NameEscape, Optional: key.ModShift},
			key.Filter{Name: key.NameTab, Optional: key.ModShift},
			key.Filter{Name: key.NameUpArrow, Optional: key.ModShift},
			key.Filter{Name: key.NameDownArrow, Optional: key.ModShift},
			key.Filter{Name: "U", Required: key.ModCtrl, Optional: key.ModShift},
		)
		if !ok {
			break
		}
		ke, ok := ev.(key.Event)
		if !ok || ke.State != key.Press {
			continue
		}
		switch ke.Name {
		case key.NameEscape:
			a.closePrompt(gtx)
			return
		case key.NameTab:
			if hasShift(ke.Modifiers) {
				a.moveSuggestionSelection(-1)
			} else {
				a.applySelectedSuggestion()
			}
		case key.NameUpArrow:
			a.moveSuggestionSelection(-1)
		case key.NameDownArrow:
			a.moveSuggestionSelection(1)
		case "U":
			if !ke.Modifiers.Contain(key.ModAlt | key.ModSuper | key.ModCommand) {
				a.promptEditor.SetText("")
				a.completionIdx = 0
				a.promptErr = ""
			}
		}
	}

	var (
		submitted bool
		text      string
	)
	for {
		ev, ok := a.promptEditor.Update(gtx)
		if !ok {
			break
		}
		switch ev := ev.(type) {
		case widget.SubmitEvent:
			text = ev.Text
			submitted = true
		case widget.ChangeEvent:
			a.promptErr = ""
			a.completionIdx = 0
		}
	}
	if !submitted {
		return
	}
	// With an empty input, Enter opens the highlighted recent folder.
	if strings.TrimSpace(text) == "" {
		if s, ok := a.selectedSuggestion(a.promptSuggestions("")); ok {
			text = s.text
		}
	}
	if err := a.openPath(text); err != nil {
		a.promptErr = err.Error()
		return
	}
	a.closePrompt(gtx)
}

// ---------------------------------------------------------------------------
// Viewer actions
// ---------------------------------------------------------------------------

func (a *App) showEntry(entry scan.Entry, dir int, navToast bool) {
	if dir == 0 {
		dir = 1
	}
	a.allFailed = false
	a.firstFail = ""
	a.currentPath = entry.Path
	if fi, err := os.Stat(entry.Path); err == nil && fi.Mode().IsRegular() {
		a.currentSize = fi.Size()
	} else {
		a.currentSize = 0
	}

	// Each image opens fitted; rotation is remembered per path in memory.
	a.view = view.State{Mode: view.Fit, Rotation: a.rotations[entry.Path]}
	a.tex = nil
	a.resetPointerGesture()

	gen, cached := a.ld.RequestCurrent(entry.Path)
	a.pendingToken = gen
	a.pendingDir = dir
	if cached != nil {
		a.tex = newTexture(cached)
	}

	a.updateTitle(entry.Name)
	if navToast {
		a.setToast(a.navToastText(entry), false, toastShort)
	}
	a.prefetchNeighbors()
}

func (a *App) navToastText(entry scan.Entry) string {
	if a.seq.Mode() == sequence.Random {
		return fmt.Sprintf("%s  ·  random  ·  %s", entry.Name, imageCount(a.seq.Len()))
	}
	idx := a.seq.Index()
	if idx < 0 || a.seq.Len() == 0 {
		return entry.Name
	}
	return fmt.Sprintf("%s  ·  %d / %d", entry.Name, idx+1, a.seq.Len())
}

func (a *App) orderDescription() string {
	idx := a.seq.Index()
	n := a.seq.Len()
	if a.seq.Mode() == sequence.Random {
		if idx >= 0 {
			return fmt.Sprintf("Random order  ·  %s  ·  sorted #%d", imageCount(n), idx+1)
		}
		return fmt.Sprintf("Random order  ·  %s", imageCount(n))
	}
	if idx >= 0 {
		return fmt.Sprintf("Image %d of %d  ·  %s", idx+1, n, sortDisplayName(a.scanSort()))
	}
	return "No image"
}

// scanSort returns the effective sort order of the current sequence.
func (a *App) scanSort() string {
	if a.currentSort != "" {
		return a.currentSort
	}
	if a.cfg.Sort != "" {
		return a.cfg.Sort
	}
	return "natural"
}

func sortDisplayName(sortBy string) string {
	switch sortBy {
	case "ctime":
		return "ctime order (newest saved first)"
	case "ctime-oldest":
		return "ctime order (oldest saved first)"
	case "modified":
		return "modified-time order (newest first)"
	case "size":
		return "size order (largest first)"
	case "name":
		return "name order"
	default:
		return "natural order"
	}
}

func (a *App) zoomPercent(winW, winH int) int {
	if a.tex == nil {
		return 100
	}
	scale := a.view.Scale(a.tex.w, a.tex.h, winW, winH, a.cfg.FitUpscale)
	return int(math.Round(scale * 100))
}

func (a *App) zoomDescription(winW, winH int) string {
	pct := a.zoomPercent(winW, winH)
	switch a.view.Mode {
	case view.Fit:
		return fmt.Sprintf("Fit (%d%%)", pct)
	case view.Actual:
		return "1:1 (100%)"
	default:
		return fmt.Sprintf("%d%%", pct)
	}
}

func (a *App) zoomToast() {
	pct := a.zoomPercent(a.winW, a.winH)
	switch a.view.Mode {
	case view.Fit:
		a.setToast(fmt.Sprintf("Fit to window  ·  %d%%", pct), false, toastShort)
	case view.Actual:
		a.setToast("Actual pixels  ·  1:1 (100%)", false, toastShort)
	default:
		a.setToast(fmt.Sprintf("Zoom  ·  %d%%", pct), false, toastShort)
	}
}

func (a *App) navigate(dir int) {
	n := a.seq.Len()
	if n == 0 || a.allFailed {
		return
	}
	for i := 0; i < n; i++ {
		var (
			entry scan.Entry
			ok    bool
		)
		if dir > 0 {
			entry, ok = a.seq.Next()
		} else {
			entry, ok = a.seq.Prev()
		}
		if !ok {
			a.boundaryToast(dir)
			return
		}
		if _, bad := a.failed[entry.Path]; bad {
			continue
		}
		a.showEntry(entry, dir, true)
		return
	}
	a.showAllFailedState()
}

func (a *App) boundaryToast(dir int) {
	if a.seq.Len() <= 1 {
		return
	}
	if a.seq.Mode() == sequence.Random {
		if dir > 0 {
			a.setToast("End of shuffle cycle (wrap is off)", false, toastShort)
		} else {
			a.setToast("Start of shuffle history (wrap is off)", false, toastShort)
		}
		return
	}
	if dir > 0 {
		a.setToast("End of folder (wrap is off)", false, toastShort)
	} else {
		a.setToast("Start of folder (wrap is off)", false, toastShort)
	}
}

func (a *App) jumpExtreme(first bool) {
	if a.seq.Len() == 0 || a.allFailed {
		return
	}
	var (
		entry scan.Entry
		ok    bool
		dir   int
	)
	if first {
		entry, ok = a.seq.First()
		dir = 1
	} else {
		entry, ok = a.seq.Last()
		dir = -1
	}
	if !ok {
		return
	}
	a.showEntry(entry, dir, true)
}

func (a *App) stepSkippingFailed(dir int) (scan.Entry, bool) {
	n := a.seq.Len()
	for i := 0; i < n; i++ {
		var (
			entry scan.Entry
			ok    bool
		)
		if dir > 0 {
			entry, ok = a.seq.Next()
		} else {
			entry, ok = a.seq.Prev()
		}
		if !ok {
			return scan.Entry{}, false
		}
		if _, bad := a.failed[entry.Path]; !bad {
			return entry, true
		}
	}
	return scan.Entry{}, false
}

func (a *App) toggleRandom() {
	if a.seq.Len() == 0 {
		return
	}
	target := sequence.Random
	if a.seq.Mode() == sequence.Random {
		target = sequence.Ordered
	}
	if _, ok := a.seq.SetMode(target); !ok {
		return
	}
	a.resetPointerGesture()
	if target == sequence.Random {
		a.setToast(fmt.Sprintf("Random mode on  ·  %s", imageCount(a.seq.Len())), false, toastShort)
	} else if idx := a.seq.Index(); idx >= 0 {
		a.setToast(fmt.Sprintf("Normal order  ·  %d / %d", idx+1, a.seq.Len()), false, toastShort)
	}
	if a.pendingToken != 0 && !a.allFailed {
		a.prefetchNeighbors()
	}
}

// isCTimeSort reports whether sortBy is one of the ctime orderings.
func isCTimeSort(sortBy string) bool {
	return sortBy == "ctime" || sortBy == "ctime-oldest"
}

// nextCTimeTarget returns the next state in the t-key cycle: configured/base
// sort -> ctime newest first -> ctime oldest first -> base sort.
func (a *App) nextCTimeTarget() string {
	switch a.scanSort() {
	case "ctime":
		return "ctime-oldest"
	case "ctime-oldest":
		base := a.cfg.Sort
		if base == "" || isCTimeSort(base) {
			base = "natural"
		}
		return base
	default:
		return "ctime"
	}
}

// cycleCTimeSort implements the t key: it cycles from the configured/current
// sort to ctime newest-first, then ctime oldest-first, then back to the
// configured sort (natural when that sort is itself a ctime order). The
// current image, its zoom, rotation, and random/normal mode stay selected;
// only the sequence order changes.
func (a *App) cycleCTimeSort() {
	target := a.nextCTimeTarget()
	opts := a.scanOptions()
	opts.Sort = target
	entries, err := scan.Scan(a.rootDir, opts)
	if err != nil {
		a.setToast(fmt.Sprintf("Sort change failed  —  %v", err), true, toastLong)
		return
	}

	hadCurrent := a.currentPath != ""
	wasAllFailed := a.allFailed
	a.currentSort = target
	a.seq.Update(entries)
	a.resetPointerGesture()

	switch {
	case a.seq.Len() == 0:
		a.clearCurrentState()
	case !wasAllFailed && !hadCurrent:
		// The viewer was showing the empty state; show an image if one appeared.
		if entry, ok := a.seq.Current(); ok {
			a.showEntry(entry, 1, false)
		}
	case !a.allFailed && a.pendingToken != 0:
		a.prefetchNeighbors()
	}

	switch target {
	case "ctime":
		a.setToast("ctime order on  ·  newest saved first", false, toastMedium)
	case "ctime-oldest":
		a.setToast("ctime order reversed  ·  oldest saved first", false, toastMedium)
	default:
		a.setToast("ctime order off  ·  "+sortDisplayName(target), false, toastMedium)
	}
}

func (a *App) prefetchNeighbors() {
	n := a.cfg.PrefetchCount
	if a.pendingToken == 0 || a.allFailed || a.seq.Len() <= 1 || n <= 0 {
		a.ld.Prefetch(nil)
		return
	}
	paths := make([]string, 0, 2*n)
	nextAdded, prevAdded := 0, 0
	for step := 1; step <= n*2 && (nextAdded < n || prevAdded < n); step++ {
		if nextAdded < n {
			if e, ok := a.seq.Peek(1, step); ok {
				if _, bad := a.failed[e.Path]; !bad {
					paths = append(paths, e.Path)
					nextAdded++
				}
			} else {
				nextAdded = n
			}
		}
		if prevAdded < n {
			if e, ok := a.seq.Peek(-1, step); ok {
				if _, bad := a.failed[e.Path]; !bad {
					paths = append(paths, e.Path)
					prevAdded++
				}
			} else {
				prevAdded = n
			}
		}
	}
	a.ld.Prefetch(paths)
}

func (a *App) handleResult(res loader.Result) {
	if !res.IsCurrent || a.pendingToken == 0 || res.Generation != a.pendingToken {
		return
	}
	if a.currentPath == "" || res.Path != a.currentPath {
		return
	}
	if res.Err != nil {
		a.handleLoadError(res.Path, res.Err)
		return
	}
	if res.Full == nil {
		return
	}
	if tex := newTexture(res.Full); tex != nil {
		a.tex = tex
	}
}

func (a *App) handleLoadError(path string, err error) {
	msg := a.friendlyLoadError(err)
	a.failed[path] = msg
	if a.firstFail == "" {
		a.firstFail = fmt.Sprintf("%s: %s", filepath.Base(path), msg)
	}
	a.tex = nil
	a.pendingToken = 0
	a.setToast(fmt.Sprintf("Skipped %s  —  %s", filepath.Base(path), msg), true, toastLong)

	dir := a.pendingDir
	if dir == 0 {
		dir = 1
	}
	if entry, ok := a.stepSkippingFailed(dir); ok {
		a.showEntry(entry, dir, false)
		return
	}
	if entry, ok := a.stepSkippingFailed(-dir); ok {
		a.showEntry(entry, -dir, false)
		return
	}
	a.showAllFailedState()
}

func (a *App) friendlyLoadError(err error) string {
	switch {
	case errors.Is(err, imaging.ErrTooLarge):
		return fmt.Sprintf("image exceeds the %d MP limit", a.cfg.MaxImageMegapixels)
	case errors.Is(err, imaging.ErrUnsupported):
		return "unsupported image format"
	case errors.Is(err, os.ErrNotExist):
		return "file no longer exists"
	case errors.Is(err, os.ErrPermission):
		return "permission denied"
	default:
		return "could not decode image (file may be corrupt)"
	}
}

func (a *App) showAllFailedState() {
	a.ld.Cancel()
	a.tex = nil
	a.currentPath = ""
	a.currentSize = 0
	a.pendingToken = 0
	a.pendingDir = 0
	a.allFailed = a.seq.Len() > 0
	a.view = view.State{}
	a.resetPointer()
	a.updateTitle("")
}

// clearCurrentState resets the viewer when the current folder has no images.
func (a *App) clearCurrentState() {
	a.ld.Cancel()
	a.tex = nil
	a.currentPath = ""
	a.currentSize = 0
	a.pendingToken = 0
	a.pendingDir = 0
	a.allFailed = false
	a.firstFail = ""
	a.view = view.State{}
	a.resetPointer()
	a.updateTitle("")
}

func (a *App) zoomIn() {
	if a.tex == nil {
		return
	}
	a.resetPointerGesture()
	a.view.ZoomIn(a.tex.w, a.tex.h, a.winW, a.winH, a.cfg.FitUpscale)
	a.zoomToast()
}

func (a *App) zoomOut() {
	if a.tex == nil {
		return
	}
	a.resetPointerGesture()
	a.view.ZoomOut(a.tex.w, a.tex.h, a.winW, a.winH, a.cfg.FitUpscale)
	a.zoomToast()
}

func (a *App) fitToWindow() {
	if a.tex == nil {
		return
	}
	a.resetPointerGesture()
	a.view.FitToWindow()
	a.zoomToast()
}

func (a *App) actualPixels() {
	if a.tex == nil {
		return
	}
	a.resetPointerGesture()
	a.view.ActualPixels()
	a.zoomToast()
}

func (a *App) pan(dirX, dirY int) {
	if a.tex == nil {
		return
	}
	step := float64(64 * a.pxPerDp)
	if step <= 0 {
		step = 64
	}
	a.view.PanBy(float64(dirX)*step, float64(dirY)*step, a.tex.w, a.tex.h, a.winW, a.winH, a.cfg.FitUpscale)
}

func (a *App) rotate(delta int) {
	if a.tex == nil {
		return
	}
	a.resetPointerGesture()
	a.view.Rotate(delta, a.tex.w, a.tex.h, a.winW, a.winH, a.cfg.FitUpscale)
	if a.currentPath != "" {
		a.rotations[a.currentPath] = a.view.Rotation
	}
	msg := fmt.Sprintf("Rotated %d°", delta)
	switch delta {
	case 90:
		msg = "Rotated 90° clockwise"
	case -90:
		msg = "Rotated 90° counter-clockwise"
	case 180, -180:
		msg = "Rotated 180°"
	}
	a.setToast(msg, false, toastShort)
}

func (a *App) toggleFullscreen() {
	if a.fullscreen {
		a.exitFullscreen()
		return
	}
	if a.winW > 0 && a.winH > 0 {
		s := a.pxPerDp
		if s <= 0 {
			s = 1
		}
		a.restoreDp = image.Pt(
			max(1, int(math.Round(float64(float32(a.winW)/s)))),
			max(1, int(math.Round(float64(float32(a.winH)/s)))),
		)
	}
	a.fullscreen = true
	a.w.Option(app.Fullscreen.Option())
}

func (a *App) exitFullscreen() {
	a.fullscreen = false
	if a.restoreDp.X > 0 && a.restoreDp.Y > 0 {
		// Restoring the explicit size also restores the windowed mode and
		// gives consistent behaviour on both Wayland and X11.
		a.w.Option(app.Size(unit.Dp(a.restoreDp.X), unit.Dp(a.restoreDp.Y)))
	} else {
		a.w.Option(app.Windowed.Option())
	}
}

func (a *App) scanOptions() scan.Options {
	return scan.Options{
		Recursive:     a.cfg.Recursive,
		IncludeHidden: a.cfg.IncludeHidden,
		Sort:          a.scanSort(),
	}
}

// openPath implements the open-directory prompt. It accepts a folder or an
// image file; a file opens its parent folder with that file selected.
func (a *App) openPath(input string) error {
	p := strings.TrimSpace(input)
	if p == "" {
		return errors.New("Enter a directory path, for example ~/Pictures")
	}
	p, err := config.ExpandHome(p)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(p) && a.rootDir != "" {
		p = filepath.Join(a.rootDir, p)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return err
	}
	info, err := os.Stat(abs)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrNotExist):
			return fmt.Errorf("Not found: %s", abs)
		case errors.Is(err, os.ErrPermission):
			return fmt.Errorf("Permission denied: %s", abs)
		default:
			return fmt.Errorf("Cannot open %s: %v", abs, err)
		}
	}

	root := abs
	selectPath := ""
	var selected scan.Entry
	if !info.IsDir() {
		entry, err := scan.EntryForFile(abs)
		if err != nil {
			return fmt.Errorf("Not a supported image or folder: %s", abs)
		}
		selected = entry
		root = filepath.Dir(abs)
		selectPath = entry.Path
	}

	entries, err := scan.Scan(root, a.scanOptions())
	if err != nil {
		return fmt.Errorf("Cannot read %s: %v", root, err)
	}
	if selectPath != "" {
		found := false
		for _, e := range entries {
			if e.Path == selectPath {
				found = true
				break
			}
		}
		if !found {
			entries = append(entries, selected)
		}
	}

	a.switchFolder(root, entries, selectPath)
	return nil
}

func (a *App) switchFolder(root string, entries []scan.Entry, selectPath string) {
	mode := a.seq.Mode()
	a.rootDir = root
	a.resetPointer()
	a.rememberDir(root)
	a.rotations = make(map[string]int)
	a.failed = make(map[string]string)
	a.allFailed = false
	a.firstFail = ""
	a.ld.ClearCache()

	a.seq = sequence.New(entries, mode, a.cfg.Wrap, nil)
	if selectPath != "" {
		a.seq.SelectPath(selectPath)
	}
	if a.seq.Len() == 0 {
		a.clearCurrentState()
		return
	}
	entry, _ := a.seq.Current()
	a.showEntry(entry, 1, false)
	a.setToast(fmt.Sprintf("Opened %s  ·  %s", root, imageCount(a.seq.Len())), false, toastMedium)
}

func (a *App) rescan() {
	entries, err := scan.Scan(a.rootDir, a.scanOptions())
	if err != nil {
		a.setToast(fmt.Sprintf("Rescan failed  —  %v", err), true, toastLong)
		return
	}
	a.ld.ClearCache()
	a.failed = make(map[string]string)
	a.allFailed = false
	a.firstFail = ""

	a.seq.Update(entries)
	if a.seq.Len() == 0 {
		a.clearCurrentState()
		a.setToast("Rescanned  ·  no images found", false, toastMedium)
		return
	}
	entry, _ := a.seq.Current()
	dir := a.pendingDir
	if dir == 0 {
		dir = 1
	}
	a.showEntry(entry, dir, false)
	a.setToast(fmt.Sprintf("Rescanned  ·  %s", imageCount(a.seq.Len())), false, toastMedium)
}

// ---------------------------------------------------------------------------
// Small helpers
// ---------------------------------------------------------------------------

func parseColor(hex string, fallback color.NRGBA) color.NRGBA {
	s := strings.TrimSpace(hex)
	if !strings.HasPrefix(s, "#") {
		return fallback
	}
	s = s[1:]
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return fallback
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return fallback
	}
	return color.NRGBA{
		R: uint8(v >> 16),
		G: uint8(v >> 8),
		B: uint8(v),
		A: 0xFF,
	}
}

func imageCount(n int) string {
	if n == 1 {
		return "1 image"
	}
	return fmt.Sprintf("%d images", n)
}

func formatBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	const unit = int64(1024)
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := unit, 0
	for v := n / unit; v >= unit && exp < 4; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
