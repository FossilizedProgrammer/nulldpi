package main

import (
	"fmt"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

// A long log must leave the newest line visible: the pane has to scroll itself,
// not sit at the top while output piles up below the window.
func TestLogViewKeepsTheNewestLineInView(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	v := newLogView()
	w := test.NewWindow(v)
	defer w.Close()
	w.Resize(fyne.NewSize(400, 200))

	for i := 0; i < 120; i++ {
		v.append(fmt.Sprintf("[%d] line of command output", i))
	}
	w.Resize(fyne.NewSize(400, 200)) // let the test window lay out again

	viewport := v.scroll.Size().Height
	content := v.label.MinSize().Height
	if content <= viewport {
		t.Fatalf("test needs content taller than the pane: content=%v viewport=%v", content, viewport)
	}
	bottom := v.scroll.Offset.Y + viewport
	if bottom+1 < content {
		t.Fatalf("newest line is out of view: offset=%v viewport=%v content=%v",
			v.scroll.Offset.Y, viewport, content)
	}
}

// Clearing the pane must also reset the scroll, or the next lines start below
// the top of an empty view.
func TestLogViewClearResetsScroll(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	v := newLogView()
	w := test.NewWindow(v)
	defer w.Close()
	w.Resize(fyne.NewSize(400, 200))

	for i := 0; i < 60; i++ {
		v.append(fmt.Sprintf("[%d] line", i))
	}
	if v.scroll.Offset.Y == 0 {
		t.Fatal("pane did not scroll at all")
	}

	v.clear()
	if v.scroll.Offset.Y != 0 {
		t.Fatalf("clear left the scroll at %v", v.scroll.Offset.Y)
	}
}
