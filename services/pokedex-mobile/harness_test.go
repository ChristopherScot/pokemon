package main

// Headless harness that renders the real UI to an offscreen buffer and injects taps; playthroughs run on CI without a device.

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

// A mid-range Android in density-independent pixels.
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
	// Without applyScheme the screenshots render in Gio's stock purple and lie about what ships.
	applyScheme(th)

	// newUI, not &ui{}: the constructor allocates the widget slices; skipping it renders a battle with no buttons.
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

// onCI reports whether these tests run under CI. Only an unset CI, or one
// that parses as false, is a local run: any other value counts as CI, even
// one that is not a boolean, so no runner's spelling can turn the CI
// failure into a skip.
func onCI() bool {
	v := os.Getenv("CI")
	if v == "" {
		return false
	}
	ci, err := strconv.ParseBool(v)
	return err != nil || ci
}

// frameUntil draws frames until done reports true or d passes, so results from background calls are applied as the app would apply them.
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

// framesFor draws frames for d, so results already on their way are applied before a test looks at what they did.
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

// drag scrolls by press/move/release; the router derives Drag from Move-while-pressed and panics on a queued Drag.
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

// scroll delivers a wheel-style scroll, which is what material.List consumes directly.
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

// pressBack delivers Android's back key straight after the last frame and
// reports whether the app kept it; when it did not, Android takes the app
// off screen. When the app kept it, pressBack also draws the frames that
// handle the press, so the UI is where back went.
//
// It does what the Android glue of the Gio named by pressBackCopiesGio
// does, which no test can run. GioActivity.onBackPressed calls
// super.onBackPressed, which hands back to Android, only when
// GioView.backPressed (app/GioView.java) returns false. That calls the
// native onBack (app/os_android.go), which queues key.Event{Name:
// key.NameBack} on the window's input.Router and returns
// Window.processEvent's answer (app/window.go): the router's WakeupTime
// flag right after the queue. The router (io/input/router.go) matches the
// press against the key filters the last frame asked for, which Frame
// swaps in.
//
// After every frame the window takes the router's wakeup request to
// schedule the next frame (Window.updateState), so a ripple or a caret
// still animating does not answer the press; pressBack does the same.
// Pressing before any frame the UI asked for is the hardest case for the
// app: what it asked for must already match the screen that frame ended on.
func (h *harness) pressBack() (kept bool) {
	h.t.Helper()
	h.rtr.WakeupTime()
	h.rtr.Queue(key.Event{Name: key.NameBack})
	_, kept = h.rtr.WakeupTime()
	if kept {
		// The frame that handles the press, then the one it asks for, which draws where back went.
		h.frame()
		if _, again := h.rtr.WakeupTime(); again {
			h.frame()
		}
	}
	return kept
}

// pressBackCopiesGio is the Gio whose Android glue pressBack copies. Another
// Gio can change that glue while every back test keeps passing.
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

// find returns the on-screen bounds of the widget whose a11y description matches, so tests name what to tap rather than pick coordinates.
func (h *harness) find(desc string) (image.Point, bool) {
	h.t.Helper()
	return h.findFrom(desc, 0, 4)
}

// tapTab taps the nav bar tab with this label. The tabs are the bottom
// row, so searching up from the bottom finds the tab rather than a title
// with the same text, such as the Pokedex heading.
func (h *harness) tapTab(label string) {
	h.t.Helper()
	p, ok := h.findFrom(label, phoneH-1, -4)
	if !ok {
		h.t.Fatalf("no tab labelled %q on screen; visible: %v", label, h.visible())
	}
	h.tap(p.X, p.Y)
}

// findFrom is find, probing rows from y0 in steps of dy.
func (h *harness) findFrom(desc string, y0, dy int) (image.Point, bool) {
	h.t.Helper()
	// SemanticNode carries no public bounds, so probe a 4px grid via the router and return the first hit.
	// A control's description names it; prefer that over a label with the
	// same text, such as the "Join battle" heading above the Join battle button.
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

// visible lists what a test could have tapped, so a failure names the alternatives.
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

// notBlank reports whether anything was drawn; a test that tapped into a void must fail rather than pass silently.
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

// Only an unset CI, or one that says false, is a local run. Any other value
// is a CI run, so a runner that spells it its own way cannot have the
// screen tests skip there.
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
