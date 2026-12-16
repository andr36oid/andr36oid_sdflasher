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
