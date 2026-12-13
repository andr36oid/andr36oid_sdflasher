package cli

import (
	"fmt"
	"os"

	"github.com/andr36oid/andr36oid-sdflasher/internal/flash"
	"github.com/andr36oid/andr36oid-sdflasher/internal/jobs"
)

func runCardHealth(o opts) int {
	drive, err := pickDrive(o.in, false, o.drive)
	if err != nil {
		printFailure("Could not select a removable card.", err)
		return 1
	}
	if drive.WriteProtected || drive.Fixed || drive.External {
		fmt.Fprintln(os.Stderr, "Card health requires a writable removable card.")
		return 1
	}
	inspection, err := jobs.Run(jobs.Request{Action: "inspect", Drive: drive}, nil)
	if err != nil || inspection.Card == nil {
		if err == nil {
			fmt.Fprintln(os.Stderr, "The selected card could not be inspected.")
		} else {
			printFailure("The selected card could not be inspected.", err)
		}
		return 1
	}
	fmt.Println(drive.Label())
	fmt.Println("Use an empty or backed-up card. A defective card could lose existing data.")
	if !o.assumeYes && !yes(o.in, "Check card health? [y/N]: ", false) {
		return 0
	}
	result, err := jobs.Run(jobs.Request{Action: "card-health", Drive: drive,
		CardFingerprint: inspection.Card.Fingerprint}, func(p flash.Progress) { printProgress(p) })
	if err != nil {
		printFailure("The card health check failed.", err)
		return 1
	}
	if result.CardHealth == nil {
		fmt.Fprintln(os.Stderr, "The card health check returned no result.")
		return 1
	}
	speed := result.CardHealth
	fmt.Printf("\nCapacity sample passed. Write speed %.1f MB/s. Random read %.2f ms.\n",
		speed.WriteMBps, speed.ReadLatency)
	if speed.Slow {
		fmt.Println("This card or reader is slow.")
	}
	return 0
}
