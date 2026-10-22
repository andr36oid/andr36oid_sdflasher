// Package cli implements read-only command-line tools that run before the GUI.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/andr36oid/andr36oid-sdflasher/internal/firmware"
)

// Identify accepts: identify file.dtb [--image release.img]. It creates no files.
func Identify(args []string, out, errOut io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: andr36oid-sdflasher identify <file.dtb> [--image <release.img>]")
	}
	flags := flag.NewFlagSet("identify", flag.ContinueOnError)
	flags.SetOutput(errOut)
	image := flags.String("image", "", "release .img to match profiles against (read-only)")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected identify arguments")
	}
	var im *firmware.Image
	if *image != "" {
		var err error
		im, err = firmware.Inspect(context.Background(), *image, nil)
		if err != nil {
			return err
		}
	}
	id, err := firmware.IdentifyCustom(im, args[0])
	if err != nil {
		return err
	}
	_, err = fmt.Fprint(out, id.Report())
	return err
}
