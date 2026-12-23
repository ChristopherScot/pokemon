package main

// Render the UI offscreen so tests can tap real widgets without a phone.

import (
	"image"
	"image/png"
	"os"
	"runtime/debug"
	"strconv"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/font/gofont"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"
)

// The harness uses one pixel per dp.
const phoneW, phoneH = 411, 891

type harness struct {
	t   *testing.T
	ui  *ui
	th  *material.Theme
	win *headless.Window
	rtr input.Router
	ops op.Ops
	img *image.RGBA
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	w, err := headless.NewWindow(phoneW, phoneH)
	if err != nil {
		// A skip on CI would pass a build whose screens were never drawn.
		if onCI() {
			t.Fatalf("no GPU available for headless rendering on CI (does the job set EGL_PLATFORM=surfaceless?): %v", err)
		}
		t.Skipf("no GPU available for headless rendering (on Linux without a display, set EGL_PLATFORM=surfaceless): %v", err)
	}
	t.Cleanup(w.Release)

	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	// Use the app's colours in screenshots.
	applyScheme(th)

	// newUI allocates the slices of battle buttons.
	return &harness{
		t: t, th: th, win: w,
		ui:  newUI(nil),
		img: image.NewRGBA(image.Rect(0, 0, phoneW, phoneH)),
	}
}

func (h *harness) frame() *image.RGBA {
	h.t.Helper()
	h.ops.Reset()
	gtx := layout.Context{
		Ops:         &h.ops,
		Constraints: layout.Exact(image.Pt(phoneW, phoneH)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Now(),
		Source:      h.rtr.Source(),
	}
	h.ui.drain()
	h.ui.layout(gtx, h.th)
	h.rtr.Frame(gtx.Ops)
	if err := h.win.Frame(gtx.Ops); err != nil {
		h.t.Fatalf("render: %v", err)
	}
	if err := h.win.Screenshot(h.img); err != nil {
		h.t.Fatalf("screenshot: %v", err)
	}
	return h.img
}

// onCI treats an empty CI or a value that parses as false as a local run.
// An unfamiliar value still makes a missing GPU fail the test.
func onCI() bool {
	v := os.Getenv("CI")
	if v == "" {
		return false
	}
	ci, err := strconv.ParseBool(v)
	return err != nil || ci
}

// frameUntil applies background replies on each frame until done or timeout.
func (h *harness) frameUntil(d time.Duration, done func() bool) bool {
	h.t.Helper()
	deadline := time.Now().Add(d)
	for {
		h.frame()
		if done() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// framesFor keeps drawing for d to let pending replies reach the UI.
func (h *harness) framesFor(d time.Duration) {
	h.t.Helper()
	h.frameUntil(d, func() bool { return false })
}

func (h *harness) tap(x, y int) {
	h.t.Helper()
	pos := f32.Pt(float32(x), float32(y))
	for _, k := range []pointer.Kind{pointer.Press, pointer.Release} {
		h.rtr.Queue(pointer.Event{
			Kind:     k,
			Source:   pointer.Touch,
			Position: pos,
			Time:     time.Since(time.Time{}),
		})
	}
	h.frame()
}

// drag sends moves while the pointer is down. Gio derives Drag events
// itself and panics if we queue one directly.
func (h *harness) drag(x, y0, y1 int) {
	h.t.Helper()
	base := time.Since(time.Time{})
	steps := []struct {
		k  pointer.Kind
		y  int
		dt time.Duration
	}{
		{pointer.Press, y0, 0},
		{pointer.Move, y0 - (y0-y1)/3, 16 * time.Millisecond},
		{pointer.Move, y0 - 2*(y0-y1)/3, 32 * time.Millisecond},
		{pointer.Move, y1, 48 * time.Millisecond},
		{pointer.Release, y1, 64 * time.Millisecond},
	}
	for _, s := range steps {
		h.rtr.Queue(pointer.Event{
			Kind:     s.k,
			Source:   pointer.Touch,
			Position: f32.Pt(float32(x), float32(s.y)),
			Time:     base + s.dt,
		})
		h.frame()
	}
}

// scroll sends a mouse wheel event.
func (h *harness) scroll(x, y, dy int) {
	h.t.Helper()
	h.rtr.Queue(pointer.Event{
		Kind:     pointer.Scroll,
		Source:   pointer.Mouse,
		Position: f32.Pt(float32(x), float32(y)),
		Scroll:   f32.Pt(0, float32(dy)),
		Time:     time.Since(time.Time{}),
	})
	h.frame()
}

// pressBack queues Back after the previous frame and reports whether
// Gio claimed it. If so, draw the frames that handle the press.
//
// This mirrors Gio's Android path in the version pinned below.
// GioActivity.onBackPressed delegates to Android if GioView.backPressed
// returns false (app/GioActivity.java and app/GioView.java). The native
// onBack in app/os_android.go sends key.NameBack to Window.processEvent
// in app/window.go. It checks the router's WakeupTime after queuing the
// event. The router uses the last frame's key filters (io/input/router.go).
//
// Consume the previous wakeup as Window.updateState does. Otherwise
// a blinking caret or a ripple can look like a handled Back press.
func (h *harness) pressBack() (kept bool) {
	h.t.Helper()
	h.rtr.WakeupTime()
	h.rtr.Queue(key.Event{Name: key.NameBack})
	_, kept = h.rtr.WakeupTime()
	if kept {
		// The handler can request another frame to draw the destination.
		h.frame()
		if _, again := h.rtr.WakeupTime(); again {
			h.frame()
		}
	}
	return kept
}

// pressBackCopiesGio pins the version whose Android event handling
// we reproduce. Check pressBack against Gio before updating this constant.
const pressBackCopiesGio = "v0.10.3"

func TestPressBackCopiesTheGioInUse(t *testing.T) {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		t.Fatal("no build info, so the Gio in use cannot be checked")
	}
	for _, d := range bi.Deps {
		if d.Path != "gioui.org" {
			continue
		}
		got := d.Version
		if d.Replace != nil {
			got += " replaced by " + d.Replace.Path + " " + d.Replace.Version
		}
		if d.Version != pressBackCopiesGio || d.Replace != nil {
			t.Fatalf("gioui.org is %s, but pressBack copies %s's Android glue: re-read app/GioActivity.java, app/GioView.java, app/os_android.go, app/window.go and io/input/router.go in the new Gio, update pressBack to match, then pressBackCopiesGio", got, pressBackCopiesGio)
		}
		return
	}
	t.Fatal("gioui.org is not in the build info")
}

// find returns a point on a widget with the given description or label.
func (h *harness) find(desc string) (image.Point, bool) {
	h.t.Helper()
	return h.findFrom(desc, 0, 4)
}

// tapTab searches from the bottom so it finds the tab before a
// heading with the same label.
func (h *harness) tapTab(label string) {
	h.t.Helper()
	p, ok := h.findFrom(label, phoneH-1, -4)
	if !ok {
		h.t.Fatalf("no tab labelled %q on screen; visible: %v", label, h.visible())
	}
	h.tap(p.X, p.Y)
}

// findFrom searches rows starting at y0 in steps of dy.
func (h *harness) findFrom(desc string, y0, dy int) (image.Point, bool) {
	h.t.Helper()
	// Probe a 4px grid because SemanticNode hides the widget bounds.
	// Prefer a description over a matching label so a tap on "Join battle"
	// hits the button even when the heading has the same text.
	described, labelled := map[input.SemanticID]bool{}, map[input.SemanticID]bool{}
	var walk func([]input.SemanticNode)
	walk = func(ns []input.SemanticNode) {
		for _, n := range ns {
			if n.Desc.Description == desc {
				described[n.ID] = true
			}
			if n.Desc.Label == desc {
				labelled[n.ID] = true
			}
			walk(n.Children)
		}
	}
	walk(h.rtr.AppendSemantics(nil))
	want := described
	if len(want) == 0 {
		want = labelled
	}
	if len(want) == 0 {
		return image.Point{}, false
	}
	for y := y0; 0 <= y && y < phoneH; y += dy {
		for x := 0; x < phoneW; x += 4 {
			if id, ok := h.rtr.SemanticAt(f32.Pt(float32(x), float32(y))); ok && want[id] {
				return image.Pt(x, y), true
			}
		}
	}
	return image.Point{}, false
}

func (h *harness) tapOn(desc string) {
	h.t.Helper()
	p, ok := h.find(desc)
	if !ok {
		h.t.Fatalf("no widget described %q on screen; visible: %v", desc, h.visible())
	}
	h.tap(p.X, p.Y)
}

// visible lists widget descriptions for failed taps.
func (h *harness) visible() []string {
	var out []string
	var walk func([]input.SemanticNode)
	walk = func(ns []input.SemanticNode) {
		for _, n := range ns {
			if d := n.Desc.Description; d != "" {
				out = append(out, d)
			}
			walk(n.Children)
		}
	}
	walk(h.rtr.AppendSemantics(nil))
	return out
}

// shot writes a screenshot when SHOTS is set.
func (h *harness) shot(name string) {
	h.t.Helper()
	if os.Getenv("SHOTS") == "" {
		return
	}
	f, err := os.Create("/tmp/shot-" + name + ".png")
	if err != nil {
		h.t.Fatalf("create screenshot: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, h.img); err != nil {
		h.t.Fatalf("encode screenshot: %v", err)
	}
}

// notBlank samples the frame for a second colour.
func notBlank(img *image.RGBA) bool {
	first := img.RGBAAt(0, 0)
	for y := 0; y < img.Bounds().Dy(); y += 7 {
		for x := 0; x < img.Bounds().Dx(); x += 7 {
			if img.RGBAAt(x, y) != first {
				return true
			}
		}
	}
	return false
}

func TestOnlyAnUnsetOrFalseCIIsALocalRun(t *testing.T) {
	for v, want := range map[string]bool{
		"": false, "false": false, "0": false,
		"true": true, "1": true, "yes": true, "woodpecker": true,
	} {
		t.Setenv("CI", v)
		if got := onCI(); got != want {
			t.Errorf("with CI=%q, onCI() = %v, want %v", v, got, want)
		}
	}
}
