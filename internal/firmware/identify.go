package firmware

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/andr36oid/andr36oid-sdflasher/internal/dtbconv"
	"github.com/diskfs/go-diskfs/filesystem"
)

// Identification is read-only and works without a selected release.
type Identification struct {
	Description      *dtbconv.Description `json:"description"`
	Matches          []dtbconv.Match      `json:"matches"`
	HasImage         bool                 `json:"has_image"`
	ConversionReason string               `json:"conversion_reason,omitempty"`
}

func profileDTBs(fs filesystem.FileSystem, im *Image) ([]dtbconv.ProfileDTB, error) {
	profiles := make([]dtbconv.ProfileDTB, 0, len(im.Profiles))
	for _, p := range im.Profiles {
		b, e := ReadFile(fs, p.Kernel, 4<<20)
		if e != nil {
			return nil, fmt.Errorf("profile %s: %w", p.ID, e)
		}
		profiles = append(profiles, dtbconv.ProfileDTB{ID: p.ID, Name: p.Name, DTB: b})
	}
	return profiles, nil
}

func identifyWith(fs filesystem.FileSystem, im *Image, input []byte) (*Identification, *dtbconv.Result, error) {
	d, e := dtbconv.Describe(input)
	if e != nil {
		return nil, nil, e
	}
	id := &Identification{Description: d, HasImage: im != nil, Matches: []dtbconv.Match{}}
	bases := dtbconv.EmbeddedBases()
	if im != nil {
		bases = imageBases(fs, im)
	}
	converted, err := dtbconv.Convert(input, bases)
	if err != nil {
		id.ConversionReason = err.Error()
	}
	if im != nil {
		profiles, e := profileDTBs(fs, im)
		if e != nil {
			return nil, nil, e
		}
		id.Matches, e = dtbconv.MatchProfiles(input, converted, profiles)
		if e != nil {
			return nil, nil, e
		}
	}
	return id, converted, nil
}

// IdentifyCustom reads a DTB and optionally compares every profile in an image.
// Both files are opened read-only; no files are created, even for refused DTBs.
func IdentifyCustom(im *Image, custom string) (*Identification, error) {
	input, e := readCustom(custom)
	if e != nil {
		return nil, e
	}
	return IdentifyDTB(im, input)
}

// IdentifyDTB inspects bytes supplied by a document picker without staging files.
func IdentifyDTB(im *Image, input []byte) (*Identification, error) {
	if len(input) > 4<<20 {
		return nil, fmt.Errorf("DTB exceeds the allowed size")
	}
	var fs filesystem.FileSystem
	if im != nil {
		f, e := os.Open(im.Path)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		fs, e = OpenBoot(f, im.Table, true)
		if e != nil {
			return nil, e
		}
	}
	id, _, e := identifyWith(fs, im, input)
	return id, e
}

// Report accepts the apps' translator; the CLI defaults to English. Technical
// hardware values and conversion diagnostics retain the converter's English.
func (id *Identification) Report(translate ...func(string, ...any) string) string {
	t := func(key string, args ...any) string { return fmt.Sprintf(key, args...) }
	if len(translate) > 0 {
		t = translate[0]
	}
	known := func(value string) string {
		if value == "" {
			return t("Not described in the DTB")
		}
		return value
	}
	d := id.Description
	var b strings.Builder
	fmt.Fprintln(&b, t("Identify a DTB"))
	fmt.Fprintln(&b, t("Firmware family (inferred): %s", d.Firmware))
	fmt.Fprintln(&b, t("Model: %s", known(d.Model)))
	fmt.Fprintln(&b, t("Compatible: %s", strings.Join(d.Compatible, ", ")))
	if d.Width > 0 && d.Height > 0 {
		fmt.Fprintln(&b, t("Panel: %s; %d × %d at %.2f Hz", d.Panel, d.Width, d.Height, d.Refresh))
	} else {
		fmt.Fprintln(&b, t("Panel: %s; timing supplied by the panel driver or not described", d.Panel))
	}
	fmt.Fprintln(&b, t("Panel init fingerprint: %s", known(d.Init)))
	fmt.Fprintln(&b, t("Gamepad driver: %s", d.Driver))
	fmt.Fprintln(&b, t("Buttons present: %s", known(strings.Join(d.Buttons, ", "))))
	fmt.Fprintln(&b, t("Sticks: %s", d.Sticks))
	fmt.Fprintln(&b, t("eMMC: %s", d.EMMC))
	fmt.Fprintln(&b, t("Wi-Fi: %s", d.WiFi))
	fmt.Fprintln(&b, "\n"+t("Hardware details:"))
	keys := make([]string, 0, len(d.Facts))
	for k := range d.Facts {
		keys = append(keys, k)
	}
	// Keep the readout stable for copying into support conversations.
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "- %s: %s\n", k, d.Facts[k].Value)
	}
	if id.ConversionReason != "" {
		fmt.Fprintln(&b, "\n"+t("Conversion: %s", id.ConversionReason))
	}
	if !id.HasImage {
		fmt.Fprintln(&b, "\n"+t("Choose a release to match this DTB against its andr36oid profiles."))
	} else {
		fmt.Fprintln(&b, "\n"+t("Matching andr36oid profiles (score is similarity, not certainty):"))
		if len(id.Matches) == 0 {
			fmt.Fprintln(&b, t("No matching profile in this release."))
		}
		for _, m := range id.Matches {
			fmt.Fprintf(&b, "- %s [%s]: %s, %d/100\n", m.Name, m.ID, m.Kind, m.Score)
			for _, diff := range m.Differences {
				fmt.Fprintln(&b, "  - "+diff)
			}
		}
	}
	return b.String()
}
