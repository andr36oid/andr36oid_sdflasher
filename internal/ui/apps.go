package ui

import (
	"context"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"github.com/andr36oid/andr36oid-sdflasher/internal/firmware"
)

func (s *screen) needApps() bool {
	return !s.updating && s.im != nil && s.im.NeedsApps() && s.im.AppsPath == ""
}

func (s *screen) chooseApps() {
	im := s.im
	s.releaseLabel.SetText(s.t("Choose the apps ZIP from the same release as the image."))
	d := dialog.NewFileOpen(func(r fyne.URIReadCloser, e error) {
		if e != nil {
			s.showError(e)
			return
		}
		if r == nil {
			return
		}
		src := r.URI().Path()
		r.Close()
		if s.im != im || s.busy {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		s.cancel = cancel
		s.setBusy(true)
		s.progress.SetValue(0)
		s.progress.Show()
		s.releaseLabel.SetText(s.t("Checking the apps ZIP..."))
		selected := *im
		selected.AppsPath = src
		go func() {
			err := firmware.CheckApps(ctx, &selected, s.progressFn())
			fyne.Do(func() {
				stopped := ctx.Err() != nil
				cancel()
				s.cancel = nil
				s.progress.Hide()
				s.setBusy(false)
				if s.closeAfter {
					s.win.Close()
					return
				}
				if stopped || err != nil {
					s.releaseLabel.SetText(s.t("Choose the apps ZIP from the same release as the image."))
					if !stopped {
						s.showError(err)
					}
					return
				}
				im.AppsPath = src
				s.releaseLabel.SetText(filepath.Base(src))
				s.imageReady()
			})
		}()
	}, s.win)
	d.SetFilter(storage.NewExtensionFileFilter([]string{".zip"}))
	if location, e := storage.ListerForURI(storage.NewFileURI(filepath.Dir(s.localFile))); e == nil {
		d.SetLocation(location)
	}
	s.showFileDialog(d)
}

func (s *screen) imageReady() {
	s.populateImage()
	s.autoProfile()
	if s.inSteps && s.step == stepImage {
		s.showStep(s.after(stepImage))
	}
	s.ready()
}
