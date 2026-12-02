package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// logView is the desktop log pane: a text block that grows downwards inside a
// scroll container which always shows the newest line.
//
// A disabled multi-line widget.Entry cannot do this job: a multi-line Entry has
// a fixed three-row minimum size and scrolls inside itself, so wrapping it in a
// scroll container gives the outer scroll nothing to scroll and new lines stay
// below the visible area. A Label has no inner scroll and its height follows
// the line count, so the container can follow the bottom.
type logView struct {
	widget.BaseWidget

	label  *widget.Label
	scroll *container.Scroll
}

func newLogView() *logView {
	v := &logView{label: widget.NewLabel("")}
	// Wrapping is off so one log line stays one row: the tables printed by
	// "test" and "tune" keep their alignment, and the label's height is a
	// straightforward line count.
	v.label.Wrapping = fyne.TextWrapOff
	v.label.Selectable = true
	v.ExtendBaseWidget(v)
	return v
}

func (v *logView) append(line string) {
	if v.label.Text == "" {
		v.label.SetText(line)
	} else {
		v.label.SetText(v.label.Text + "\n" + line)
	}
	v.toBottom()
}

func (v *logView) clear() {
	v.label.SetText("")
	if v.scroll != nil {
		v.scroll.ScrollToOffset(fyne.NewPos(0, 0))
	}
}

// toBottom scrolls with the label's freshly measured height. Scroll itself
// keeps using the laid-out size of its content, which is one layout pass behind
// and would leave the last line just out of view.
func (v *logView) toBottom() {
	if v.scroll == nil {
		return // not shown yet; nothing to scroll
	}
	y := v.label.MinSize().Height - v.scroll.Size().Height
	if y < 0 {
		y = 0
	}
	v.scroll.ScrollToOffset(fyne.NewPos(0, y))
}

func (v *logView) CreateRenderer() fyne.WidgetRenderer {
	v.scroll = container.NewVScroll(v.label)
	return &logViewRenderer{scroll: v.scroll}
}

type logViewRenderer struct {
	scroll *container.Scroll
}

func (r *logViewRenderer) Layout(size fyne.Size) {
	r.scroll.Resize(size)
}

// MinSize is deliberately independent of the text: one very long log line must
// not force the window wider than the screen.
func (r *logViewRenderer) MinSize() fyne.Size {
	return fyne.NewSize(240, 80)
}

func (r *logViewRenderer) Refresh() {
	r.scroll.Refresh()
}

func (r *logViewRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.scroll}
}

func (r *logViewRenderer) Destroy() {}
