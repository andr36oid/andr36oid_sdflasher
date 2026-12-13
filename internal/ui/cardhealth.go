package ui

import (
	"fyne.io/fyne/v2"
	"github.com/andr36oid/andr36oid-sdflasher/internal/flash"
	"github.com/andr36oid/andr36oid-sdflasher/internal/jobs"
	"github.com/andr36oid/andr36oid-sdflasher/internal/platform"
)

func (s *screen) canCheckCardHealth() bool {
	return !s.busy && !s.inspecting && s.card != nil && s.drive != nil &&
		!s.drive.Fixed && !s.drive.External && !s.drive.WriteProtected
}

func (s *screen) checkCardHealth() {
	if !s.canCheckCardHealth() {
		return
	}
	drive, fingerprint := *s.drive, s.card.Fingerprint
	s.confirmDialog(s.t("Check card health"), s.t("Use an empty or backed-up card. The test samples capacity and speed for up to a few minutes. A defective card could lose existing data."), func(ok bool) {
		if !ok || !s.canCheckCardHealth() || !platform.Same(*s.drive, drive) || s.card.Fingerprint != fingerprint {
			return
		}
		s.setBusy(true)
		s.cardHealthText.SetText(s.t("Opening the card"))
		go func() {
			result, err := jobs.Run(jobs.Request{Action: "card-health", Drive: drive, CardFingerprint: fingerprint}, func(p flash.Progress) {
				fyne.Do(func() { s.cardHealthText.SetText(s.t(p.Name)) })
			})
			fyne.Do(func() {
				s.setBusy(false)
				if err != nil {
					s.cardHealthText.SetText(s.t("The card health check failed."))
					s.showError(err)
				} else if speed := result.CardHealth; speed != nil {
					message := s.t("Capacity sample passed. Write speed %.1f MB/s. Random read %.2f ms.", speed.WriteMBps, speed.ReadLatency)
					if speed.Slow {
						message += "\n" + s.t("This card or reader is slow.")
					}
					s.cardHealthText.SetText(message)
				}
			})
		}()
	}, s.win)
}
