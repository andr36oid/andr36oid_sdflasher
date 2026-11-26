package ui

import (
	"fmt"
	"log"
	"runtime/debug"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"github.com/andr36oid/andr36oid-sdflasher/internal/crashlog"
)

// CrashError is an application fault, not a failed graphics probe. Keep the
// stack, both in the diagnostic file and in the error passed to text mode.
type CrashError struct {
	// WindowShown marks a fault after startup, when automatic startup fallback no longer applies.
	WindowShown bool
	Value       any
	Stack       []byte
	File        string
}

func (e *CrashError) Error() string     { return fmt.Sprintf("%v\n\n%s", e.Value, e.Stack) }
func (e *CrashError) Crashed() bool     { return true }
func (e *CrashError) CrashFile() string { return e.File }

func recordCrash(value any) *CrashError {
	e := &CrashError{Value: value, Stack: debug.Stack(), File: crashlog.Path()}
	log.Printf("andr36oid SD Flasher %s crashed: %s", Version, e)
	return e
}

// do keeps the event loop alive when an application callback fails. A panic in
// Fyne's own event loop is handled by RunSafe instead; that loop cannot resume.
func (s *screen) do(f func()) {
	fyne.Do(func() {
		if s.crashed {
			return
		}
		defer s.recoverCrash()
		f()
	})
}

func (s *screen) recoverCrash() {
	if r := recover(); r != nil {
		e := recordCrash(r)
		s.crashed = true
		if s.cancel != nil {
			s.cancel()
		}
		details := widget.NewMultiLineEntry()
		details.SetText(e.Error())
		details.Disable()
		quit := widget.NewButton(s.t("Quit"), func() { s.win.SetCloseIntercept(nil); s.win.Close() })
		content := container.NewBorder(wrapped(s.t("This is a fault in the flasher. Please send us the file %s.", e.File)), nil, nil, nil, container.NewVScroll(details))
		d := dialog.NewCustomWithoutButtons(s.t("The flasher stopped unexpectedly"), content, s.win)
		d.SetButtons([]fyne.CanvasObject{s.copyDetails(e), quit})
		d.Show()
		size := s.win.Canvas().Size()
		d.Resize(fyne.NewSize(min(720, size.Width-40), min(520, size.Height-40)))
	}
}

// GraphicsError is reserved for the pre-window graphics probe.
type GraphicsError struct{ Err error }

func (e *GraphicsError) Error() string { return e.Err.Error() }
func (e *GraphicsError) Unwrap() error { return e.Err }
