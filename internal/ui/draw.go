package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"path/filepath"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
)

var (
	colText      = color.NRGBA{R: 0xF2, G: 0xF4, B: 0xF8, A: 0xFF}
	colDim       = color.NRGBA{R: 0xA7, G: 0xB0, B: 0xC0, A: 0xFF}
	colFaint     = color.NRGBA{R: 0x7C, G: 0x86, B: 0x98, A: 0xFF}
	colAccent    = color.NRGBA{R: 0x9C, G: 0xBE, B: 0xFF, A: 0xFF}
	colError     = color.NRGBA{R: 0xFF, G: 0x9D, B: 0x9D, A: 0xFF}
	colPanel     = color.NRGBA{R: 0x0D, G: 0x0F, B: 0x15, A: 0xF5}
	colToast     = color.NRGBA{R: 0x18, G: 0x1C, B: 0x26, A: 0xF2}
	colToastErr  = color.NRGBA{R: 0x3B, G: 0x18, B: 0x1C, A: 0xF2}
	colScrim     = color.NRGBA{A: 0xB8}
	colEditor    = color.NRGBA{R: 0x18, G: 0x1D, B: 0x29, A: 0xFF}
	colEditRing  = color.NRGBA{R: 0x9C, G: 0xBE, B: 0xFF, A: 0x66}
	colSelection = color.NRGBA{R: 0x3D, G: 0x5A, B: 0x9A, A: 0xA0}
)

var (
	faceRegular = font.Font{Typeface: "Go", Weight: font.Normal}
	faceSemi    = font.Font{Typeface: "Go", Weight: font.SemiBold}
	faceMono    = font.Font{Typeface: "Go Mono", Weight: font.Normal}
)

type textStyle struct {
	size      unit.Sp
	face      font.Font
	color     color.NRGBA
	align     text.Alignment
	wrap      text.WrapPolicy
	maxLines  int
	truncator string
}

func fillRect(ops *op.Ops, r image.Rectangle, col color.NRGBA) {
	if r.Empty() {
		return
	}
	defer clip.Rect(r).Push(ops).Pop()
	paint.Fill(ops, col)
}

func fillRRect(ops *op.Ops, r image.Rectangle, radius int, col color.NRGBA) {
	if r.Empty() {
		return
	}
	if radius > r.Dx()/2 {
		radius = r.Dx() / 2
	}
	if radius > r.Dy()/2 {
		radius = r.Dy() / 2
	}
	if radius < 0 {
		radius = 0
	}
	defer clip.UniformRRect(r, radius).Push(ops).Pop()
	paint.Fill(ops, col)
}

// measureLabel lays out txt without drawing it and returns its size.
func measureLabel(gtx layout.Context, shaper *text.Shaper, txt string, st textStyle, maxW int) image.Point {
	if maxW < 1 {
		maxW = 1
	}
	macro := op.Record(gtx.Ops)
	g := gtx
	g.Constraints = labelConstraints(st.align, maxW)
	dims := widget.Label{Alignment: st.align, WrapPolicy: st.wrap, MaxLines: st.maxLines, Truncator: st.truncator}.Layout(g, shaper, st.face, st.size, txt, op.CallOp{})
	macro.Stop()
	return dims.Size
}

// labelConstraints gives the label a fixed paragraph width when centring.
// Gio's text alignment uses the minimum width, not the maximum, so centred
// text needs Min.X == Max.X == maxW.
func labelConstraints(align text.Alignment, maxW int) layout.Constraints {
	minX := 0
	if align == text.Middle {
		minX = maxW
	}
	return layout.Constraints{
		Min: image.Pt(minX, 0),
		Max: image.Pt(maxW, 1<<20),
	}
}

// drawLabel draws txt at (x, y) inside maxW and returns the size it used.
func drawLabel(gtx layout.Context, shaper *text.Shaper, txt string, st textStyle, x, y, maxW int) image.Point {
	if maxW < 1 {
		maxW = 1
	}
	macro := op.Record(gtx.Ops)
	paint.ColorOp{Color: st.color}.Add(gtx.Ops)
	material := macro.Stop()

	g := gtx
	g.Constraints = labelConstraints(st.align, maxW)
	off := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
	dims := widget.Label{Alignment: st.align, WrapPolicy: st.wrap, MaxLines: st.maxLines, Truncator: st.truncator}.Layout(g, shaper, st.face, st.size, txt, material)
	off.Pop()
	return dims.Size
}

func blend(dst, src color.NRGBA, t float32) color.NRGBA {
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	mix := func(a, b uint8) uint8 {
		return uint8(math.Round(float64(a) + (float64(b)-float64(a))*float64(t)))
	}
	return color.NRGBA{
		R: mix(dst.R, src.R),
		G: mix(dst.G, src.G),
		B: mix(dst.B, src.B),
		A: mix(dst.A, src.A),
	}
}

func (a *App) draw(gtx layout.Context) {
	win := gtx.Constraints.Max
	if win.X <= 0 || win.Y <= 0 {
		return
	}
	defer clip.Rect(image.Rectangle{Max: win}).Push(gtx.Ops).Pop()
	// The whole window is the pointer target for wheel zoom/navigation, drag
	// panning and double-click toggling.
	event.Op(gtx.Ops, &a.pointerTag)

	paint.Fill(gtx.Ops, a.bg)

	switch {
	case a.tex != nil:
		a.drawImage(gtx)
	case a.seq.Len() == 0 || a.allFailed:
		a.drawEmpty(gtx)
	default:
		a.drawLoading(gtx)
	}

	if a.infoOn && a.tex != nil && !a.helpOpen && !a.promptOpen {
		a.drawInfo(gtx)
	}
	a.drawToast(gtx)

	if a.helpOpen {
		a.drawHelp(gtx)
	} else if a.promptOpen {
		a.drawPrompt(gtx)
	}
}

func (a *App) drawImage(gtx layout.Context) {
	tex := a.tex
	winW, winH := gtx.Constraints.Max.X, gtx.Constraints.Max.Y

	a.view.ClampPan(tex.w, tex.h, winW, winH, a.cfg.FitUpscale)
	scale := a.view.Scale(tex.w, tex.h, winW, winH, a.cfg.FitUpscale)
	effW, effH := a.view.EffectiveSize(tex.w, tex.h)

	cx := float32(winW)/2 + float32(a.view.PanX)
	cy := float32(winH)/2 + float32(a.view.PanY)
	dispW := float32(math.Round(float64(float32(effW) * float32(scale))))
	dispH := float32(math.Round(float64(float32(effH) * float32(scale))))

	screenRect := image.Rect(
		int(math.Round(float64(cx-dispW/2))),
		int(math.Round(float64(cy-dispH/2))),
		int(math.Round(float64(cx+dispW/2))),
		int(math.Round(float64(cy+dispH/2))),
	)

	// A subtle checkerboard shows through transparent images. Opaque images
	// skip it entirely, which keeps browsing large photos cheap.
	if tex.alpha {
		if vis := screenRect.Intersect(image.Rect(0, 0, winW, winH)); !vis.Empty() {
			a.drawChecker(gtx, vis, screenRect)
		}
	}

	filter := paint.FilterLinear
	switch a.cfg.Resample {
	case "nearest":
		filter = paint.FilterNearest
	case "linear":
		filter = paint.FilterLinear
	default: // auto: crisp pixels when zoomed in well past native size
		if scale >= 2.0 {
			filter = paint.FilterNearest
		}
	}

	affine := f32.AffineId().
		Offset(f32.Pt(-float32(tex.w)/2, -float32(tex.h)/2)).
		Scale(f32.Point{}, f32.Pt(float32(scale), float32(scale))).
		Rotate(f32.Point{}, float32(a.view.Rotation)*math.Pi/180).
		Offset(f32.Pt(cx, cy))

	tr := op.Affine(affine).Push(gtx.Ops)
	cl := clip.Rect(image.Rect(0, 0, tex.w, tex.h)).Push(gtx.Ops)
	imgOp := tex.op
	imgOp.Filter = filter
	imgOp.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	cl.Pop()
	tr.Pop()
}

func (a *App) drawChecker(gtx layout.Context, vis, full image.Rectangle) {
	cell := gtx.Dp(unit.Dp(10))
	if cell < 4 {
		cell = 4
	}
	white := color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	colA := blend(a.bg, white, 0.085)
	colB := blend(a.bg, white, 0.030)

	fillRect(gtx.Ops, vis, colA)
	startCol := (vis.Min.X - full.Min.X) / cell
	startRow := (vis.Min.Y - full.Min.Y) / cell
	endCol := (vis.Max.X - 1 - full.Min.X) / cell
	endRow := (vis.Max.Y - 1 - full.Min.Y) / cell
	for row := startRow; row <= endRow; row++ {
		for col := startCol; col <= endCol; col++ {
			if (row+col)&1 == 0 {
				continue
			}
			x0 := full.Min.X + col*cell
			y0 := full.Min.Y + row*cell
			r := image.Rect(x0, y0, x0+cell, y0+cell).Intersect(vis)
			fillRect(gtx.Ops, r, colB)
		}
	}
}

func (a *App) drawLoading(gtx layout.Context) {
	win := gtx.Constraints.Max
	maxW := win.X - gtx.Dp(unit.Dp(48))
	if maxW < 40 {
		maxW = win.X
	}
	name := filepath.Base(a.currentPath)
	lines := []struct {
		txt string
		st  textStyle
	}{
		{name, textStyle{size: 15, face: faceSemi, color: colText, align: text.Middle}},
		{"Loading…", textStyle{size: 12, face: faceRegular, color: colDim, align: text.Middle}},
	}
	gap := gtx.Dp(unit.Dp(6))
	total := 0
	sizes := make([]image.Point, len(lines))
	for i, ln := range lines {
		sizes[i] = measureLabel(gtx, a.shaper, ln.txt, ln.st, maxW)
		total += sizes[i].Y
		if i > 0 {
			total += gap
		}
	}
	x := (win.X - maxW) / 2
	y := (win.Y - total) / 2
	for i, ln := range lines {
		drawLabel(gtx, a.shaper, ln.txt, ln.st, x, y, maxW)
		y += sizes[i].Y + gap
	}
}

func (a *App) drawEmpty(gtx layout.Context) {
	win := gtx.Constraints.Max
	margin := gtx.Dp(unit.Dp(24))
	maxW := win.X - 2*margin
	if maxW > gtx.Dp(unit.Dp(680)) {
		maxW = gtx.Dp(unit.Dp(680))
	}
	if maxW < 60 {
		maxW = win.X
	}

	heading := "No images found"
	detail := a.rootDir
	sub := "Supported formats: JPEG, PNG, WebP, BMP, TIFF, GIF"
	if a.allFailed {
		heading = "No viewable images"
		sub = fmt.Sprintf("First error: %s", a.firstFail)
	}

	type line struct {
		txt   string
		st    textStyle
		space int // extra space before this line
	}
	lines := []line{
		{heading, textStyle{size: 26, face: faceSemi, color: colText, align: text.Middle}, 0},
		{detail, textStyle{size: 13, face: faceRegular, color: colDim, align: text.Middle}, 10},
		{sub, textStyle{size: 12, face: faceRegular, color: colFaint, align: text.Middle}, 6},
		{"Press o to open a directory  ·  F5 to rescan", textStyle{size: 13, face: faceRegular, color: colAccent, align: text.Middle}, 26},
		{"? for keyboard help  ·  q to quit", textStyle{size: 12, face: faceRegular, color: colDim, align: text.Middle}, 6},
	}

	heights := make([]int, len(lines))
	total := 0
	for i, ln := range lines {
		dims := measureLabel(gtx, a.shaper, ln.txt, ln.st, maxW)
		heights[i] = dims.Y
		if i > 0 {
			total += gtx.Dp(unit.Dp(float32(ln.space)))
		}
		total += dims.Y
	}

	x := (win.X - maxW) / 2
	y := (win.Y - total) / 2
	if y < margin {
		y = margin
	}
	for i, ln := range lines {
		if i > 0 {
			y += gtx.Dp(unit.Dp(float32(ln.space)))
		}
		drawLabel(gtx, a.shaper, ln.txt, ln.st, x, y, maxW)
		y += heights[i]
	}
}

func (a *App) drawInfo(gtx layout.Context) {
	win := gtx.Constraints.Max
	margin := gtx.Dp(unit.Dp(16))
	padX := gtx.Dp(unit.Dp(15))
	padY := gtx.Dp(unit.Dp(12))
	gap := gtx.Dp(unit.Dp(3))

	maxW := win.X - 2*margin
	if maxW > gtx.Dp(unit.Dp(560)) {
		maxW = gtx.Dp(unit.Dp(560))
	}
	if maxW < gtx.Dp(unit.Dp(160)) {
		return
	}
	innerW := maxW - 2*padX
	if innerW < 40 {
		return
	}

	name := filepath.Base(a.currentPath)
	dir := filepath.Dir(a.currentPath)
	ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(name), "."))

	meta := a.orderDescription()
	effectiveW, effectiveH := a.view.EffectiveSize(a.tex.w, a.tex.h)
	geo := fmt.Sprintf("%d × %d px  ·  rotation %d°", effectiveW, effectiveH, a.view.Rotation)
	zoom := "Zoom: " + a.zoomDescription(win.X, win.Y)
	file := fmt.Sprintf("File: %s", formatBytes(a.currentSize))
	if ext != "" {
		file += "  ·  " + ext
	}

	type line struct {
		txt string
		st  textStyle
	}
	lines := []line{
		{name, textStyle{size: 15, face: faceSemi, color: colText}},
		{dir, textStyle{size: 11, face: faceRegular, color: colDim}},
		{meta, textStyle{size: 12, face: faceRegular, color: colAccent}},
		{geo, textStyle{size: 12, face: faceRegular, color: colText}},
		{zoom, textStyle{size: 12, face: faceRegular, color: colText}},
		{file, textStyle{size: 11, face: faceRegular, color: colFaint}},
	}

	heights := make([]int, len(lines))
	maxLineW := 0
	totalH := 2 * padY
	for i, ln := range lines {
		dims := measureLabel(gtx, a.shaper, ln.txt, ln.st, innerW)
		heights[i] = dims.Y
		if dims.X > maxLineW {
			maxLineW = dims.X
		}
		totalH += dims.Y
		if i > 0 {
			totalH += gap
		}
	}

	panelW := maxLineW + 2*padX
	if panelW > maxW {
		panelW = maxW
	}
	if panelW < gtx.Dp(unit.Dp(220)) && panelW < maxW {
		panelW = min(gtx.Dp(unit.Dp(220)), maxW)
	}
	// Give wrapped lines the width of the actual panel.
	textW := panelW - 2*padX
	if textW != innerW {
		totalH = 2 * padY
		for i, ln := range lines {
			dims := measureLabel(gtx, a.shaper, ln.txt, ln.st, textW)
			heights[i] = dims.Y
			totalH += dims.Y
			if i > 0 {
				totalH += gap
			}
		}
	}

	panel := image.Rect(margin, margin, margin+panelW, margin+totalH)
	fillRRect(gtx.Ops, panel, gtx.Dp(unit.Dp(10)), colPanel)
	// Thin accent rule on the left edge.
	rule := image.Rect(panel.Min.X, panel.Min.Y+padY, panel.Min.X+gtx.Dp(unit.Dp(2)), panel.Max.Y-padY)
	fillRRect(gtx.Ops, rule, gtx.Dp(unit.Dp(1)), colAccent)

	x := panel.Min.X + padX
	y := panel.Min.Y + padY
	for i, ln := range lines {
		drawLabel(gtx, a.shaper, ln.txt, ln.st, x, y, textW)
		y += heights[i] + gap
	}
}

func (a *App) drawToast(gtx layout.Context) {
	if a.toastText == "" {
		return
	}
	now := gtx.Now
	if now.IsZero() {
		now = time.Now()
	}
	if !now.Before(a.toastUntil) {
		a.toastText = ""
		return
	}
	// Wake up once more when the toast expires so it disappears even if no
	// further input arrives.
	if until := a.toastUntil; until.After(now) {
		gtx.Execute(op.InvalidateCmd{At: until})
	}

	win := gtx.Constraints.Max
	margin := gtx.Dp(unit.Dp(18))
	padX := gtx.Dp(unit.Dp(14))
	padY := gtx.Dp(unit.Dp(8))
	maxW := win.X - 2*margin
	if maxW > gtx.Dp(unit.Dp(720)) {
		maxW = gtx.Dp(unit.Dp(720))
	}
	if maxW < 80 {
		maxW = win.X
	}
	textW := maxW - 2*padX
	if textW < 40 {
		return
	}

	col := colText
	bg := colToast
	if a.toastErr {
		col = colError
		bg = colToastErr
	}
	st := textStyle{size: 13, face: faceRegular, color: col}
	dims := measureLabel(gtx, a.shaper, a.toastText, st, textW)

	panelW := dims.X + 2*padX
	panelH := dims.Y + 2*padY
	x := (win.X - panelW) / 2
	y := win.Y - margin - panelH
	if y < margin {
		y = margin
	}
	fillRRect(gtx.Ops, image.Rect(x, y, x+panelW, y+panelH), gtx.Dp(unit.Dp(9)), bg)
	drawLabel(gtx, a.shaper, a.toastText, st, x+padX, y+padY, textW)
}

type helpRow struct {
	heading bool
	key     string
	desc    string
}

var helpRows = []helpRow{
	{heading: true, desc: "NAVIGATION"},
	{key: "← / →", desc: "Previous / next image"},
	{key: "Space", desc: "Next image"},
	{key: "Home / End", desc: "First / last image in sorted order"},
	{key: "r", desc: "Toggle random order"},
	{key: "t", desc: "Cycle ctime order: newest → oldest → off"},
	{heading: true, desc: "VIEW"},
	{key: "+ / = / -", desc: "Zoom in / zoom out"},
	{key: "0", desc: "Fit to window (leaves zoom)"},
	{key: "1", desc: "Actual pixels (1:1)"},
	{key: "h j k l", desc: "Pan while zoomed"},
	{key: "Shift + arrows", desc: "Pan while zoomed"},
	{key: "[  /  ]", desc: "Rotate 90° left / right"},
	{key: "\\", desc: "Rotate 180°"},
	{key: "f / F11", desc: "Toggle fullscreen"},
	{key: "Esc", desc: "Close overlay / leave fullscreen"},
	{heading: true, desc: "MOUSE"},
	{key: "Wheel (Fit)", desc: "Previous / next image"},
	{key: "Wheel (zoom)", desc: "Zoom around the pointer"},
	{key: "Drag (zoom)", desc: "Pan the zoomed image"},
	{key: "Double-click", desc: "Toggle Fit / 1:1"},
	{heading: true, desc: "OVERLAYS & FILES"},
	{key: "i", desc: "Toggle info overlay"},
	{key: "o", desc: "Open a folder (recents + completion)"},
	{key: "F5", desc: "Rescan current folder"},
	{key: "?", desc: "Toggle this help"},
	{key: "q", desc: "Quit"},
}

func (a *App) drawHelp(gtx layout.Context) {
	win := gtx.Constraints.Max
	fillRect(gtx.Ops, image.Rectangle{Max: win}, colScrim)

	margin := gtx.Dp(unit.Dp(14))
	padX := gtx.Dp(unit.Dp(26))
	padY := gtx.Dp(unit.Dp(20))
	panelW := win.X - 2*margin
	if panelW > gtx.Dp(unit.Dp(680)) {
		panelW = gtx.Dp(unit.Dp(680))
	}
	if panelW < 120 {
		panelW = win.X
	}
	innerW := panelW - 2*padX
	if innerW < 80 {
		padX = gtx.Dp(unit.Dp(12))
		innerW = panelW - 2*padX
	}
	if innerW < 40 {
		return
	}

	keyW := gtx.Dp(unit.Dp(156))
	if innerW < gtx.Dp(unit.Dp(460)) {
		keyW = innerW * 36 / 100
	}
	colGap := gtx.Dp(unit.Dp(14))
	descW := innerW - keyW - colGap
	if descW < 40 {
		descW = 40
	}

	titleSt := textStyle{size: 18, face: faceSemi, color: colText}
	headingSt := textStyle{size: 10.5, face: faceSemi, color: colAccent}
	keySt := textStyle{size: 12, face: faceMono, color: colText}
	descSt := textStyle{size: 12, face: faceRegular, color: colDim}
	footerSt := textStyle{size: 11, face: faceRegular, color: colFaint}

	rowGap := gtx.Dp(unit.Dp(5))
	headingGap := gtx.Dp(unit.Dp(6))

	type measuredRow struct {
		row    helpRow
		keyH   int
		descH  int
		height int
	}
	rows := make([]measuredRow, 0, len(helpRows))
	for _, r := range helpRows {
		mr := measuredRow{row: r}
		if r.heading {
			mr.descH = measureLabel(gtx, a.shaper, r.desc, headingSt, innerW).Y
			mr.height = mr.descH
		} else {
			mr.keyH = measureLabel(gtx, a.shaper, r.key, keySt, keyW).Y
			mr.descH = measureLabel(gtx, a.shaper, r.desc, descSt, descW).Y
			mr.height = max(mr.keyH, mr.descH)
		}
		rows = append(rows, mr)
	}

	titleTxt := "Keyboard shortcuts"
	titleDims := measureLabel(gtx, a.shaper, titleTxt, titleSt, innerW)
	footerTxt := "Esc or ? closes this help  ·  q quits  ·  nothing is written to your images"
	footerDims := measureLabel(gtx, a.shaper, footerTxt, footerSt, innerW)

	titleGap := gtx.Dp(unit.Dp(12))
	footerGap := gtx.Dp(unit.Dp(14))
	contentH := titleDims.Y + titleGap
	for i, mr := range rows {
		if mr.row.heading && i > 0 {
			contentH += headingGap
		}
		contentH += mr.height
		if i < len(rows)-1 {
			contentH += rowGap
		}
	}
	contentH += footerGap + footerDims.Y
	panelH := contentH + 2*padY
	if panelH > win.Y-2*margin {
		// On very short windows tighten padding rather than pushing the footer
		// completely off-screen.
		if reduced := 2 * (padY / 2); panelH-reduced <= win.Y {
			padY /= 2
			panelH = contentH + 2*padY
		}
	}

	panelX := (win.X - panelW) / 2
	panelY := (win.Y - panelH) / 2
	if panelY < margin {
		panelY = margin
	}
	panel := image.Rect(panelX, panelY, panelX+panelW, panelY+panelH)
	fillRRect(gtx.Ops, panel, gtx.Dp(unit.Dp(14)), colPanel)

	x := panelX + padX
	y := panelY + padY
	drawLabel(gtx, a.shaper, titleTxt, titleSt, x, y, innerW)
	y += titleDims.Y + titleGap

	for i, mr := range rows {
		if mr.row.heading && i > 0 {
			y += headingGap
		}
		if mr.row.heading {
			drawLabel(gtx, a.shaper, mr.row.desc, headingSt, x, y, innerW)
		} else {
			drawLabel(gtx, a.shaper, mr.row.key, keySt, x, y, keyW)
			drawLabel(gtx, a.shaper, mr.row.desc, descSt, x+keyW+colGap, y, descW)
		}
		y += mr.height
		if i < len(rows)-1 {
			y += rowGap
		}
	}

	y += footerGap
	drawLabel(gtx, a.shaper, footerTxt, footerSt, x, y, innerW)
}

func (a *App) drawPrompt(gtx layout.Context) {
	win := gtx.Constraints.Max
	fillRect(gtx.Ops, image.Rectangle{Max: win}, colScrim)

	margin := gtx.Dp(unit.Dp(18))
	padX := gtx.Dp(unit.Dp(24))
	padY := gtx.Dp(unit.Dp(20))
	panelW := win.X - 2*margin
	if panelW > gtx.Dp(unit.Dp(640)) {
		panelW = gtx.Dp(unit.Dp(640))
	}
	if panelW < 100 {
		panelW = win.X
	}
	innerW := panelW - 2*padX
	if innerW < 40 {
		padX = gtx.Dp(unit.Dp(12))
		innerW = panelW - 2*padX
	}
	if innerW < 30 {
		return
	}

	titleSt := textStyle{size: 17, face: faceSemi, color: colText}
	subSt := textStyle{size: 11.5, face: faceRegular, color: colFaint}
	boxPadX := gtx.Dp(unit.Dp(12))
	editorSt := textStyle{size: 15, face: faceRegular, color: colText}
	hintInBoxSt := textStyle{size: 15, face: faceRegular, color: colFaint}
	errSt := textStyle{size: 12, face: faceRegular, color: colError}
	helpSt := textStyle{size: 11.5, face: faceRegular, color: colDim}
	keySt := textStyle{size: 11.5, face: faceMono, color: colAccent}
	sectionSt := textStyle{size: 10.5, face: faceSemi, color: colAccent}
	sugSt := textStyle{size: 13, face: faceRegular, color: colDim, maxLines: 1, truncator: "…"}

	input := a.promptEditor.Text()
	emptyInput := strings.TrimSpace(input) == ""
	sugs := a.promptSuggestions(input)
	selIdx := 0
	if len(sugs) > 0 {
		selIdx = a.completionIdx
		if selIdx < 0 || selIdx >= len(sugs) {
			selIdx = 0
		}
	}

	title := "Open directory"
	subtitle := "Current folder: " + a.rootDir

	var help1, help2, sectionTitle string
	switch {
	case len(sugs) > 0 && emptyInput:
		sectionTitle = "RECENT FOLDERS"
		help1 = "Enter open selected  ·  Tab fill  ·  ↑/↓ select  ·  Esc cancel"
		help2 = "Ctrl+U clears input  ·  Ctrl+V pastes"
	case len(sugs) > 0:
		sectionTitle = "FOLDER COMPLETIONS"
		help1 = "Tab complete  ·  ↑/↓ select  ·  Enter open typed path  ·  Esc cancel"
		help2 = "Ctrl+U clears  ·  Ctrl+V pastes  ·  relative paths resolve against the current folder"
	default:
		help1 = "Enter open  ·  Esc cancel  ·  Ctrl+U clear"
		help2 = "Relative paths resolve against the current folder. ~ and absolute paths work too."
	}

	titleDims := measureLabel(gtx, a.shaper, title, titleSt, innerW)
	subDims := measureLabel(gtx, a.shaper, subtitle, subSt, innerW)
	help1Dims := measureLabel(gtx, a.shaper, help1, keySt, innerW)
	help2Dims := measureLabel(gtx, a.shaper, help2, helpSt, innerW)
	lineDims := measureLabel(gtx, a.shaper, "Ag", editorSt, innerW)
	errH := 0
	if a.promptErr != "" {
		errH = measureLabel(gtx, a.shaper, a.promptErr, errSt, innerW).Y
	}

	sugRowPadX := gtx.Dp(unit.Dp(10))
	sugRowPadY := gtx.Dp(unit.Dp(5))
	sugRowGap := gtx.Dp(unit.Dp(2))
	sugSectionGap := gtx.Dp(unit.Dp(4))
	minRowH := gtx.Dp(unit.Dp(28))
	sugTextW := innerW - 2*sugRowPadX
	sectionH := 0
	var labelHeights []int
	var rowHeights []int
	if len(sugs) > 0 {
		sectionH = measureLabel(gtx, a.shaper, sectionTitle, sectionSt, innerW).Y
		labelHeights = make([]int, len(sugs))
		rowHeights = make([]int, len(sugs))
		for i, s := range sugs {
			lh := measureLabel(gtx, a.shaper, s.label, sugSt, sugTextW).Y
			labelHeights[i] = lh
			rowHeights[i] = max(lh+2*sugRowPadY, minRowH)
		}
	}

	gap := gtx.Dp(unit.Dp(10))
	boxPadY := gtx.Dp(unit.Dp(10))
	boxH := lineDims.Y + 2*boxPadY
	boxW := innerW
	helpGap := gtx.Dp(unit.Dp(4))

	panelH := 2*padY + titleDims.Y + gap + subDims.Y + gap + boxH
	if a.promptErr != "" {
		panelH += gap + errH
	}
	if len(sugs) > 0 {
		panelH += gap + sectionH + sugSectionGap
		for i, rh := range rowHeights {
			panelH += rh
			if i < len(rowHeights)-1 {
				panelH += sugRowGap
			}
		}
	}
	panelH += gap + help1Dims.Y + helpGap + help2Dims.Y

	panelX := (win.X - panelW) / 2
	panelY := (win.Y - panelH) / 2
	if panelY < margin {
		panelY = margin
	}
	panel := image.Rect(panelX, panelY, panelX+panelW, panelY+panelH)
	fillRRect(gtx.Ops, panel, gtx.Dp(unit.Dp(14)), colPanel)

	x := panelX + padX
	y := panelY + padY
	drawLabel(gtx, a.shaper, title, titleSt, x, y, innerW)
	y += titleDims.Y + gap
	drawLabel(gtx, a.shaper, subtitle, subSt, x, y, innerW)
	y += subDims.Y + gap

	// Text field with a subtle focus ring.
	box := image.Rect(x, y, x+boxW, y+boxH)
	fillRRect(gtx.Ops, box, gtx.Dp(unit.Dp(9)), colEditRing)
	inset := max(1, gtx.Dp(unit.Dp(1)))
	fillRRect(gtx.Ops, box.Inset(inset), gtx.Dp(unit.Dp(8)), colEditor)

	textX := box.Min.X + boxPadX
	textY := box.Min.Y + boxPadY
	textW := boxW - 2*boxPadX

	hintMacro := op.Record(gtx.Ops)
	paint.ColorOp{Color: hintInBoxSt.color}.Add(gtx.Ops)
	hintMat := hintMacro.Stop()
	if a.promptEditor.Len() == 0 {
		off := op.Offset(image.Pt(textX, textY)).Push(gtx.Ops)
		g := gtx
		g.Constraints = layout.Constraints{Max: image.Pt(textW, lineDims.Y+4)}
		widget.Label{WrapPolicy: text.WrapGraphemes}.Layout(g, a.shaper, editorSt.face, editorSt.size, "Type a folder path…", hintMat)
		off.Pop()
	}

	textMacro := op.Record(gtx.Ops)
	paint.ColorOp{Color: editorSt.color}.Add(gtx.Ops)
	textMat := textMacro.Stop()
	selMacro := op.Record(gtx.Ops)
	paint.ColorOp{Color: colSelection}.Add(gtx.Ops)
	selMat := selMacro.Stop()

	eg := gtx
	eg.Constraints = layout.Constraints{Max: image.Pt(textW, boxH)}
	off := op.Offset(image.Pt(textX, textY)).Push(gtx.Ops)
	a.promptEditor.Layout(eg, a.shaper, editorSt.face, editorSt.size, textMat, selMat)
	off.Pop()

	y += boxH
	if a.promptErr != "" {
		y += gap
		drawLabel(gtx, a.shaper, a.promptErr, errSt, x, y, innerW)
		y += errH
	}

	if len(sugs) > 0 {
		y += gap
		drawLabel(gtx, a.shaper, sectionTitle, sectionSt, x, y, innerW)
		y += sectionH + sugSectionGap
		selBg := color.NRGBA{R: 0x9C, G: 0xBE, B: 0xFF, A: 0x26}
		for i, s := range sugs {
			rowH := rowHeights[i]
			st := sugSt
			if i == selIdx {
				fillRRect(gtx.Ops, image.Rect(x, y, x+innerW, y+rowH), gtx.Dp(unit.Dp(7)), selBg)
				st.color = colText
			}
			labelY := y + (rowH-labelHeights[i])/2
			drawLabel(gtx, a.shaper, s.label, st, x+sugRowPadX, labelY, sugTextW)
			y += rowH
			if i < len(sugs)-1 {
				y += sugRowGap
			}
		}
	}

	y += gap
	drawLabel(gtx, a.shaper, help1, keySt, x, y, innerW)
	y += help1Dims.Y + helpGap
	drawLabel(gtx, a.shaper, help2, helpSt, x, y, innerW)
}
