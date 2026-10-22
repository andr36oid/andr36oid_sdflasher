package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/andr36oid/andr36oid-sdflasher/internal/dtbconv"
	"github.com/andr36oid/andr36oid-sdflasher/internal/firmware"
)

func dtbDialogButton(t *testing.T, w fyne.Window, text string) *widget.Button {
	t.Helper()
	var find func(fyne.CanvasObject) *widget.Button
	find = func(obj fyne.CanvasObject) *widget.Button {
		switch x := obj.(type) {
		case *widget.Button:
			if x.Text == text {
				return x
			}
		case *fyne.Container:
			for _, child := range x.Objects {
				if b := find(child); b != nil {
					return b
				}
			}
		case *widget.PopUp:
			return find(x.Content)
		case *container.Scroll:
			return find(x.Content)
		case fyne.Widget:
			for _, child := range test.WidgetRenderer(x).Objects() {
				if child != obj {
					if b := find(child); b != nil {
						return b
					}
				}
			}
		}
		return nil
	}
	b := find(w.Canvas().Overlays().Top())
	if b == nil {
		t.Fatalf("missing button %q", text)
	}
	return b
}

func tapDTBDialog(t *testing.T, w fyne.Window, text string) {
	t.Helper()
	test.Tap(dtbDialogButton(t, w, text))
}

func TestMatchedProfileUsesShippedDTB(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	for _, choice := range []string{"Cancel", "Use shipped profile"} {
		t.Run(choice, func(t *testing.T) {
			w := a.NewWindow("test")
			defer w.Close()
			s := &screen{win: w, locale: "en", profile: "Panels/Panel4", custom: "own.dtb", convert: true, customAccepted: true, im: &firmware.Image{Profiles: []firmware.Profile{{ID: "Panels/Panel4", Name: "Panel 4", Console: "R36S"}, {ID: "Panels/Other", Name: "Other profile", Console: "Other"}}}}
			s.build()
			s.populateImage()
			s.selectProfile("Panels/Panel4")
			s.showConversion("own.dtb", &firmware.Conversion{Matches: []dtbconv.Match{{ID: "Panels/Other", Name: "Other profile", Kind: "exact", Score: 100}}})
			tapDTBDialog(t, w, choice)
			if choice == "Cancel" {
				if s.custom != "own.dtb" || !s.convert || s.profile != "Panels/Panel4" {
					t.Fatal("cancel changed selection")
				}
			} else if s.custom != "" || s.convert || s.customAccepted || s.profile != "Panels/Other" {
				t.Fatalf("profile=%s custom=%s convert=%v", s.profile, s.custom, s.convert)
			}
		})
	}
}

func TestIdentifyCopyDoesNotChangeSelection(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := a.NewWindow("test")
	defer w.Close()
	s := &screen{win: w, locale: "en", profile: "kept", custom: "own.dtb", convert: true, customAccepted: true}
	s.showIdentificationReport("hardware report")
	tapDTBDialog(t, w, "Copy")
	if a.Clipboard().Content() != "hardware report" {
		t.Fatal("copy failed")
	}
	tapDTBDialog(t, w, "Close")
	if s.profile != "kept" || s.custom != "own.dtb" || !s.convert || !s.customAccepted {
		t.Fatal("identify changed selection")
	}
}

func TestConvertAnywayKeepsTheConversion(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := a.NewWindow("test")
	defer w.Close()
	im := &firmware.Image{Profiles: []firmware.Profile{{ID: "Panels/Panel4", Name: "Panel 4", Console: "R36S"}, {ID: "Panels/Other", Name: "Other profile", Console: "Other"}}}
	s := &screen{win: w, locale: "en", im: im}
	s.build()
	s.populateImage()
	s.selectProfile("Panels/Panel4")
	c := &firmware.Conversion{Result: &dtbconv.Result{Family: dtbconv.Genuine, Model: "Test console", Width: 640, Height: 480}, Profile: "Panels/Panel4", Matches: []dtbconv.Match{{ID: "Panels/Other", Name: "Other profile", Kind: "close", Score: 95}}}
	s.showConversion("console.dtb", c)
	tapDTBDialog(t, w, "Convert anyway…")
	tapDTBDialog(t, w, "Use this DTB")
	if s.profile != "Panels/Panel4" || s.custom != "console.dtb" || !s.convert || !s.customAccepted {
		t.Fatal("convert anyway did not keep conversion")
	}
}

func TestMatchedProfileRemainsAvailableWhenConversionIsRefused(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := a.NewWindow("test")
	defer w.Close()
	s := &screen{win: w, locale: "en", im: &firmware.Image{Profiles: []firmware.Profile{{ID: "Panels/Panel4", Name: "Panel 4", Console: "R36S"}}}}
	s.build()
	s.populateImage()
	s.showConversion("android.dtb", &firmware.Conversion{Refusal: "Already an Android DTB", Matches: []dtbconv.Match{{ID: "Panels/Panel4", Name: "Panel 4", Kind: "exact", Score: 100}}})
	if !dtbDialogButton(t, w, "Convert anyway…").Disabled() {
		t.Fatal("offered a refused conversion")
	}
	tapDTBDialog(t, w, "Use shipped profile")
	if s.profile != "Panels/Panel4" || s.convert || s.custom != "" {
		t.Fatal("did not select shipped profile")
	}
}
