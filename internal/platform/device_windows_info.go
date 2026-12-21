package platform

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// The provider and native records are kept separate so a failed PowerShell
// query cannot erase a safety decision. These tests run on every host.
type windowsRow struct {
	Number                            *int
	Boot, System, Blocked, Incomplete bool
	Bus                               int
	Size                              int64
	ReadOnly                          bool `json:"read_only"`
	Drive                             *Drive
}

type windowsInventory struct {
	Disks  []windowsRow
	Errors []struct {
		Number  *int
		Message string
	}
	SystemVolumes []string `json:"system_volumes"`
}

type nativeDisk struct {
	size, sector                  int64
	bus                           int
	removable, readOnly, external bool
	serial                        string
}

// DISK_GEOMETRY_EX starts with DISK_GEOMETRY followed by a LARGE_INTEGER.
// MEDIA_TYPE.RemovableMedia = 11, independent of the display language.
func readGeometry(b []byte) (nativeDisk, error) {
	if len(b) < 32 {
		return nativeDisk{}, errors.New("short disk geometry")
	}
	le := binary.LittleEndian
	return nativeDisk{size: int64(le.Uint64(b[24:])), sector: int64(le.Uint32(b[20:])), removable: le.Uint32(b[8:]) == 11}, nil
}

// STORAGE_DEVICE_DESCRIPTOR contains byte offsets, including an optional
// NUL-terminated serial. Keep it for revalidation across elevation.
func (d *nativeDisk) descriptor(b []byte) {
	if len(b) < 32 {
		return
	}
	d.bus = int(binary.LittleEndian.Uint32(b[28:]))
	d.external = b[10] == 0
	off := binary.LittleEndian.Uint32(b[24:])
	if off >= 36 && uint64(off) < uint64(len(b)) {
		if serial, _, ok := strings.Cut(string(b[off:]), "\x00"); ok {
			d.serial = strings.TrimSpace(serial)
		}
	}
}

func cardBus(bus int) bool { return bus == 7 || bus == 12 || bus == 13 } // USB, SD, MMC

func physicalPath(n int) string { return fmt.Sprintf(`\\.\PhysicalDrive%d`, n) }

func mergeWindows(data []byte, all bool, windowsDisk int, volume func(string) (int, error), probe func(int) (nativeDisk, error)) ([]Drive, []string, error) {
	var inv windowsInventory
	if err := json.Unmarshal(data, &inv); err != nil {
		return nil, nil, err
	}
	if inv.Disks == nil || windowsDisk < 0 {
		return nil, nil, errors.New("incomplete Windows disk inventory")
	}
	var out []Drive
	var warnings []string
	warn := func(n int, msg string) {
		warnings = append(warnings, fmt.Sprintf("Disk %d could not be read: %s", n, firstLine(msg)))
	}
	for _, issue := range inv.Errors {
		if issue.Number != nil {
			warn(*issue.Number, issue.Message)
		} else {
			warnings = append(warnings, firstLine(issue.Message))
		}
	}

	// Never probe any excluded disk again, including with Show all drives.
	skip := map[int]bool{windowsDisk: true}
	known := map[int]windowsRow{}
	haveSystem := false
	for _, row := range inv.Disks {
		if row.Number == nil || *row.Number < 0 {
			return nil, warnings, errors.New("invalid disk number")
		}
		n := *row.Number
		if _, ok := known[n]; ok {
			skip[n] = true
			warn(n, "duplicate disk number")
		}
		known[n] = row
		if row.System {
			haveSystem = true
		}
		if row.Boot || row.System || row.Blocked || row.Size < 1<<30 || (!cardBus(row.Bus) && (!all || row.ReadOnly)) {
			skip[n] = true
		}
	}
	if !haveSystem && len(inv.SystemVolumes) > 0 {
		haveSystem = true
		for _, v := range inv.SystemVolumes {
			n, err := volume(v)
			if err != nil || n < 0 {
				haveSystem = false
				break
			}
			skip[n] = true
		}
	}
	for _, row := range inv.Disks {
		n := *row.Number
		if skip[n] || row.Drive == nil {
			continue
		}
		d := *row.Drive
		d.incompleteVolumes = row.Incomplete
		d.Path = physicalPath(n)
		d.Serial = strings.TrimSpace(d.Serial)
		d.Size = row.Size
		d.Fixed = !cardBus(row.Bus)
		d.WriteProtected = row.ReadOnly
		if row.Bus == 7 {
			// A USB disk with uncertain media type also gets the extra confirmation.
			native, err := probe(n)
			d.WriteProtected = d.WriteProtected || native.readOnly
			d.External = err != nil || !native.removable || native.external
		}
		out = append(out, d)
		skip[n] = true
	}
	if !haveSystem {
		warnings = append(warnings, "Additional readers were skipped because the system disk could not be identified.")
		return out, warnings, nil
	}
	for n := 0; n < 32; n++ {
		if skip[n] {
			continue
		}
		d, err := probe(n)
		if err != nil {
			warn(n, err.Error())
			continue
		}
		if !d.removable || d.size < 1<<30 || d.sector <= 0 {
			continue
		}
		if row, ok := known[n]; ok {
			if d.size != row.Size {
				warn(n, "disk capacity changed")
				continue
			}
			d.readOnly = d.readOnly || row.ReadOnly
			if d.bus == 0 || !cardBus(row.Bus) {
				d.bus = row.Bus
			}
		}
		fixed := !cardBus(d.bus)
		if fixed && (!all || d.readOnly) {
			continue
		}
		out = append(out, Drive{
			Path: physicalPath(n), Serial: d.serial, Size: d.size, SectorSize: d.sector,
			Fixed: fixed, WriteProtected: d.readOnly, External: d.bus == 7 && d.external,
			incompleteVolumes: true,
		})
	}
	return out, warnings, nil
}

// firstLine returns the first non-empty, trimmed line of s, capped so a huge
// error can't flood the UI.
func firstLine(s string) string {
	for _, ln := range strings.Split(s, "\n") {
		if ln = strings.TrimSpace(ln); ln != "" {
			if len([]rune(ln)) > 300 {
				ln = string([]rune(ln)[:300])
			}
			return ln
		}
	}
	return ""
}
