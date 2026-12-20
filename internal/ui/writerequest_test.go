package ui

import (
	"testing"

	"github.com/andr36oid/andr36oid-sdflasher/internal/firmware"
	"github.com/andr36oid/andr36oid-sdflasher/internal/flash"
	"github.com/andr36oid/andr36oid-sdflasher/internal/platform"
)

// Reported 2026-12-16: whatever Android size was chosen, a card for a prepared release came
// out at the recommended split (half and half on 128 GB). The helper plans the card again
// from the request, and a prepared plan keeps UserdataGiB at 0 (nothing for the console's
// resizer to do), so the request has to carry the size chosen in the window.
func TestWriteRequestCarriesTheChosenAndroidSize(t *testing.T) {
	for _, tc := range []struct {
		name   string
		chosen int
		plan   flash.Plan
	}{
		{"prepared release", 16, flash.Plan{Mode: "install", Prepared: true}},
		{"resizer release", 32, flash.Plan{Mode: "install", UserdataGiB: 32}},
		{"recommended", 0, flash.Plan{Mode: "install", Prepared: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &screen{locale: "en", userdataGiB: tc.chosen, drive: &platform.Drive{}, card: &flash.Card{}, im: &firmware.Image{Path: "x.img", SHA256: "00"}}
			if got := s.writeRequest(&tc.plan).UserdataGiB; got != tc.chosen {
				t.Fatalf("request asks for %d GiB of Android, the window chose %d", got, tc.chosen)
			}
		})
	}
}

func TestAppsSelectionFollowsImage(t *testing.T) {
	im := &firmware.Image{Path: "local.img", Facts: map[string]string{"autoapk": "zip"}}
	s := &screen{drive: &platform.Drive{}, card: &flash.Card{}, im: im}
	if !s.needApps() || s.stepDone(stepImage) {
		t.Fatal("split image skipped the local picker")
	}
	s.updating = true
	if s.needApps() {
		t.Fatal("update requested a ZIP")
	}
	s.updating = false
	im.AppsPath = "local-apps.zip"
	if s.needApps() || s.writeRequest(&flash.Plan{Mode: "install"}).AppsPath != im.AppsPath {
		t.Fatal("the helper lost the selected apps ZIP")
	}
	s.im = &firmware.Image{Path: "legacy.img"}
	if s.needApps() || s.writeRequest(&flash.Plan{Mode: "install"}).AppsPath != "" {
		t.Fatal("an older image inherited another image's apps ZIP")
	}
}
