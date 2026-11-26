//go:build android || ios

package ui

import "fyne.io/fyne/v2"

// probeGL is a no-op on mobile: the GLFW desktop driver isn't used there, and
// a GL ES context is always available.
func probeGL() error { return nil }

func terminateGUI() {
	if a := fyne.CurrentApp(); a != nil {
		a.Quit()
	}
}
