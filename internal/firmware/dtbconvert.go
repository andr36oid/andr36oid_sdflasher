package firmware

import (
	"errors"
	"fmt"
	"os"
	"path"
	"strings"

	"github.com/andr36oid/andr36oid-sdflasher/internal/dtbconv"
	"github.com/diskfs/go-diskfs/filesystem"
)

// BootOptions are extra choices for PrepareBoot.
type BootOptions struct {
	// ConvertDTB treats the custom DTB as an ArkOS, dArkOS or stock EmuELEC
	// DTB of the user's console and converts it (internal/dtbconv).
	ConvertDTB bool
	// UserdataGiB is written to userdata-size.txt for the first-boot resizer (0: automatic).
	UserdataGiB int
	// Keep are files from the card's old BOOT written again on an update (KeptFiles).
	Keep map[string][]byte
}

// BackupDir is the BOOT folder that keeps the user's original DTB, the
// DTBs the conversion replaced and the conversion report.
const BackupDir = "andr36oid-dtb-backup"

// Conversion is a converted console DTB plus the device profile whose boot
// files it goes with.
type Conversion struct {
	*dtbconv.Result
	Profile string          // device profile of the board family, e.g. "Experimental/EE-G80-Panel8"
	Input   []byte          // the user's original file
	Matches []dtbconv.Match // hardware matches in the selected release
	Refusal string          // conversion is unavailable, but a shipped profile can still be chosen
}

func readCustom(custom string) ([]byte, error) {
	st, e := os.Stat(custom)
	if e != nil {
		return nil, e
	}
	if !st.Mode().IsRegular() || st.Size() > 4<<20 {
		return nil, errors.New("custom DTB is too large or not a regular file")
	}
	b, e := os.ReadFile(custom)
	if e != nil {
		return nil, e
	}
	if !validDTB(b) {
		return nil, errors.New("custom file is not a valid flattened device tree")
	}
	return b, nil
}

// findProfile is the first of ids the image has.
func findProfile(im *Image, ids ...string) *Profile {
	for _, id := range ids {
		for i := range im.Profiles {
			if im.Profiles[i].ID == id {
				return &im.Profiles[i]
			}
		}
	}
	return nil
}

// imageBases takes the base DTBs from the image when it has them, so the
// result matches the kernel being written; else the built-in copies.
func imageBases(fs filesystem.FileSystem, im *Image) dtbconv.Bases {
	b := dtbconv.EmbeddedBases()
	read := func(name string) []byte {
		if d, e := ReadFile(fs, name, 4<<20); e == nil && validDTB(d) {
			return d
		}
		return nil
	}
	for fam, ids := range dtbconv.BaseProfiles {
		p := findProfile(im, ids...)
		if p == nil {
			continue
		}
		d := read(p.Kernel)
		if d == nil {
			continue
		}
		switch fam {
		case dtbconv.Genuine:
			b.Genuine = d
			for _, n := range p.BootFiles {
				if strings.HasSuffix(n, ".dtb") {
					if u := read(n); u != nil {
						b.UBoot = u
					}
					break
				}
			}
		case dtbconv.EE:
			b.EE = d
		case dtbconv.Soy:
			b.Soy = d
		}
	}
	return b
}

func convertWith(fs filesystem.FileSystem, im *Image, input []byte) (*Conversion, error) {
	return conversionWith(fs, im, input, false)
}

func conversionWith(fs filesystem.FileSystem, im *Image, input []byte, preview bool) (*Conversion, error) {
	id, r, e := identifyWith(fs, im, input)
	if e != nil {
		return nil, e
	}
	refusal := ""
	if r == nil {
		if !preview || len(id.Matches) == 0 || strings.HasPrefix(id.Description.Firmware, "Mainline Linux") {
			_, e = dtbconv.Convert(input, imageBases(fs, im))
			return nil, e
		}
		refusal = id.ConversionReason
		d := id.Description
		r = &dtbconv.Result{Model: d.Model, Width: d.Width, Height: d.Height}
	}
	c := &Conversion{Result: r, Input: input, Matches: id.Matches, Refusal: refusal}
	if p := findProfile(im, dtbconv.BaseProfiles[r.Family]...); p != nil {
		c.Profile = p.ID
	}
	if refusal != "" {
		c.Profile = id.Matches[0].ID
	}
	return c, nil
}

// ConvertCustom previews conversion and profile choices without writing. A
// refused conversion can still offer a matching profile (Refusal explains why).
func ConvertCustom(im *Image, custom string) (*Conversion, error) {
	input, e := readCustom(custom)
	if e != nil {
		return nil, e
	}
	f, e := os.Open(im.Path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	fs, e := OpenBoot(f, im.Table, true)
	if e != nil {
		return nil, e
	}
	return conversionWith(fs, im, input, true)
}

// writeConversion writes the boot logo DTBs and the backup folder after the
// profile's own files, so the converted panel wins.
func writeConversion(fs filesystem.FileSystem, write func(string, []byte) error, c *Conversion, selected *Profile, custom string) error {
	if _, e := fs.ReadDir(BackupDir); e != nil {
		if e := fs.Mkdir(BackupDir); e != nil {
			return e
		}
	}
	name := path.Base(strings.ReplaceAll(custom, "\\", "/"))
	if !strings.HasSuffix(strings.ToLower(name), ".dtb") || len(name) > 120 {
		name = "original.dtb"
	}
	backup := map[string][]byte{"original-" + name: c.Input, "conversion-report.txt": []byte(c.Report())}
	if b, e := ReadFile(fs, selected.Kernel, 4<<20); e == nil {
		backup["replaced-"+path.Base(selected.Kernel)] = b
	}
	for _, n := range selected.BootFiles {
		if strings.HasSuffix(n, ".dtb") {
			if b, e := ReadFile(fs, n, 4<<20); e == nil {
				backup["replaced-"+path.Base(n)] = b
			}
		}
	}
	for n, b := range backup {
		if e := write(BackupDir+"/"+n, b); e != nil {
			return e
		}
	}
	if c.UBoot != nil {
		for _, alias := range UBootDTBNames {
			if e := write(alias, c.UBoot); e != nil {
				return e
			}
		}
	}
	return nil
}

// Report includes the profile comparison even when the user converts anyway.
func (c *Conversion) Report() string {
	var b strings.Builder
	b.WriteString("Release profile comparison (converted hardware; source evidence retained):\n")
	if len(c.Matches) == 0 {
		b.WriteString("No matching profile in this release; conversion is available.\n")
	}
	for _, m := range c.Matches {
		fmt.Fprintf(&b, "%s [%s]: %s hardware match, %d/100 similarity.\n", m.Name, m.ID, m.Kind, m.Score)
		if m.Kind == "exact" {
			fmt.Fprintf(&b, "This is the %s console, which andr36oid supports directly. Use the shipped profile.\n", m.Name)
		} else if m.Cosmetic {
			b.WriteString("Only cosmetic differences; the shipped profile is recommended.\n")
		} else {
			b.WriteString("Hardware differences or incomplete evidence: review before choosing the profile or conversion.\n")
		}
		for _, d := range m.Differences {
			fmt.Fprintf(&b, "- %s\n", d)
		}
	}
	b.WriteString("\n")
	if c.Refusal != "" {
		b.WriteString("Conversion unavailable: " + c.Refusal + "\n")
	} else {
		b.WriteString(c.Result.Report())
	}
	return b.String()
}
