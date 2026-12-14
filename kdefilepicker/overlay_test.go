// SPDX-License-Identifier: MIT

package kdefilepicker

import (
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// TestDelayedFocusArmingReleasesTheFocusLock pins the lock discipline of the
// deferred focus retries, with the retries left on as they are in production.
// They take focusMu to re-check their state, so every path that takes it has to
// give it back: an arm path that locked without unlocking left the mutex owned
// by a goroutine that had already finished, and everything after it that takes
// the same lock - Accept, Dismiss, Close - hung until the test binary's
// timeout. The other overlay tests set noDelayedFocus, which is why they never
// saw it.
//
// The retries do their canvas work on their own goroutine here, because fyne's
// software test driver runs queued work on the caller rather than one GUI
// goroutine; that is what production cannot do, so the test keeps its own hands
// off the canvas while they are in flight. Dismissal and accept behaviour with
// the retries off is TestOverlayShowAndAutoDismiss.
func TestDelayedFocusArmingReleasesTheFocusLock(t *testing.T) {
	test.NewApp()
	dir := makeTestDir(t)
	host := test.NewWindow(widget.NewLabel("host window"))
	defer host.Close()
	host.Resize(fyne.NewSize(1200, 800))

	d := NewOpenDialog(dir) // delayed focus on: the production default
	d.ShowOverlay(host)
	if !d.ShowingOverlay() {
		t.Fatal("dialog not reported as shown")
	}

	// Probe before the retries fire: an arm path that leaked the lock shows up
	// here as a hang on a lock nobody holds, which is a failure rather than a
	// package timeout.
	if !focusLockFree(t, d, "after arming the retries") {
		return
	}
	time.Sleep(500 * time.Millisecond) // let the 40ms and 250ms retries run
	if !focusLockFree(t, d, "after the retries ran") {
		return
	}
	d.Dismiss()
	if d.ShowingOverlay() {
		t.Error("dismiss did not clear the overlay state")
	}
}

// focusLockFree reports whether the dialog's focus lock can be taken. It is a
// separate goroutine because a lock left held by a finished goroutine blocks
// forever, and a test that blocks forever reports as a timeout instead of a
// failure.
func focusLockFree(t *testing.T, d *Dialog, when string) bool {
	t.Helper()
	locked := make(chan struct{})
	go func() {
		d.focusMu.Lock()
		defer d.focusMu.Unlock()
		close(locked)
	}()
	select {
	case <-locked:
		return true
	case <-time.After(3 * time.Second):
		t.Fatalf("focus lock still held %s: a deferred focus path did not release it", when)
		return false
	}
}

func TestOverlayShowAndAutoDismiss(t *testing.T) {
	test.NewApp()
	dir := makeTestDir(t)
	host := test.NewWindow(widget.NewLabel("host window"))
	defer host.Close()
	host.Resize(fyne.NewSize(1200, 800))

	d := NewOpenDialog(dir)
	d.noDelayedFocus = true

	d.ShowOverlay(host)
	if !d.ShowingOverlay() {
		t.Fatal("dialog not reported as shown")
	}
	if len(host.Canvas().Overlays().List()) != 1 {
		t.Fatalf("overlay stack = %d objects, want 1", len(host.Canvas().Overlays().List()))
	}
	// The dialog is centered and inset by overlayMargin within the bounds.
	if s := d.Size(); s.Width != 1200-2*overlayMargin || s.Height != 800-2*overlayMargin {
		t.Errorf("overlay dialog size = %v", s)
	}
	if len(d.installed) == 0 {
		t.Fatal("shortcuts not installed on ShowOverlay")
	}

	// Accepting delivers the path and dismisses the overlay automatically.
	var got string
	d.SetOnAccept(func(p string) { got = p })
	d.SetFileName("alpha.txt")
	d.Accept()
	if want := filepath.Join(dir, "alpha.txt"); got != want {
		t.Fatalf("accept delivered %q, want %q", got, want)
	}
	if d.ShowingOverlay() || len(host.Canvas().Overlays().List()) != 0 {
		t.Fatal("overlay not dismissed after accept")
	}
	if len(d.installed) != 0 {
		t.Fatal("shortcuts not removed after auto-dismiss")
	}

	// Cancelling delivers the cancel callback and dismisses.
	var cancelled bool
	d.SetOnCancel(func() { cancelled = true })
	d.ShowOverlay(host)
	d.Cancel()
	if !cancelled {
		t.Fatal("cancel callback not fired")
	}
	if len(host.Canvas().Overlays().List()) != 0 {
		t.Fatal("overlay not dismissed after cancel")
	}

	// Re-showing works and does not stack overlays or shortcut handlers.
	d.ShowOverlay(host)
	d.ShowOverlay(host)
	if len(host.Canvas().Overlays().List()) != 1 {
		t.Fatalf("overlay stack = %d objects, want 1", len(host.Canvas().Overlays().List()))
	}
	d.Dismiss()
	if len(host.Canvas().Overlays().List()) != 0 {
		t.Fatal("Dismiss did not remove the overlay")
	}

	// Close() in overlay mode dismisses instead of closing the host window.
	d.ShowOverlay(host)
	d.Close()
	if v, ok := host.(interface{ Visible() bool }); ok && !v.Visible() {
		t.Fatal("Close closed the host window in overlay mode")
	}
	if len(host.Canvas().Overlays().List()) != 0 {
		t.Fatal("Close did not dismiss the overlay")
	}
}

func TestOverlayScalesWithHost(t *testing.T) {
	test.NewApp()
	d := NewOpenDialog("")
	d.noDelayedFocus = true
	host := test.NewWindow(widget.NewLabel("host window"))
	defer host.Close()
	host.Resize(fyne.NewSize(2000, 1400))
	d.ShowOverlay(host)
	if s := d.Size(); s.Width != refWidth || s.Height != refHeight {
		t.Errorf("dialog size on large host = %v, want reference %vx%v", s, refWidth, refHeight)
	}
	host.Resize(fyne.NewSize(700, 500))
	if s := d.Size(); s.Width != 700 || s.Height != 500 {
		t.Errorf("dialog size on small host = %v, want clamped to host", s)
	}
}

func TestButtonLabels(t *testing.T) {
	test.NewApp()
	d := NewSaveDialog(makeTestDir(t), "")
	w := test.NewWindow(d)
	defer w.Close()
	if d.bottom.open.label != "Save" {
		t.Fatalf("default save label = %q", d.bottom.open.label)
	}
	d.SetOpenLabel("Save File")
	d.SetCancelLabel("Discard")
	if d.bottom.open.label != "Save File" || d.bottom.open.txt.Text != "Save File" {
		t.Errorf("open label not applied: %q / %q", d.bottom.open.label, d.bottom.open.txt.Text)
	}
	if d.bottom.cancel.label != "Discard" || d.bottom.cancel.txt.Text != "Discard" {
		t.Errorf("cancel label not applied: %q / %q", d.bottom.cancel.label, d.bottom.cancel.txt.Text)
	}
	d.SetOpenLabel("  ")
	if d.bottom.open.label != "Save File" {
		t.Error("blank label should be ignored")
	}
}
