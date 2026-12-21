package platform

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

//go:embed disks.ps1
var windowsDiskScript string

func list(all bool) ([]Drive, error) {
	if !all {
		return legacyList(false)
	}
	ds, warnings, err := ListWithWarnings(true)
	if err == nil && len(ds) == 0 && len(warnings) > 0 {
		err = errors.New(strings.Join(warnings, "\n"))
	}
	return ds, err
}

// legacyList is the listing as shipped in v1.0.4, unchanged. It is the only
// path used while "Show all drives" is off (main #35 must not change
// anything for anyone who doesn't tick it).
func legacyList(all bool) ([]Drive, error) {
	// fixed: any bus but USB, SD and MMC; only listed with all
	removable := ` -and $_.BusType -in @('USB','SD','MMC')`
	if all {
		removable = ""
	}
	// Enumerate each disk in its own try/catch so one disk that errors (a reader
	// with no card, a provider hiccup) can't abort the whole list, and always
	// emit a JSON array so a single match still unmarshals. Get-Disk itself stays
	// under Stop, so a real storage-provider failure still surfaces (with its
	// message, captured from stderr below) instead of a bare "exit status 1".
	script := `$ErrorActionPreference='Stop'; $d=@(); foreach ($k in @(Get-Disk | Where-Object { -not $_.IsBoot -and -not $_.IsSystem -and $_.Size -ge 1GB` + removable + ` })) { try { $m=''; try { $m=(Get-CimInstance Win32_DiskDrive -Filter ('Index=' + $k.Number) -ErrorAction SilentlyContinue).MediaType } catch {}; $v=@(Get-Partition -DiskNumber $k.Number -ErrorAction SilentlyContinue | ForEach-Object { $p=$_; $g=$p | Get-Volume -ErrorAction SilentlyContinue; if ($g -and $g.Path) { $g.Path }; $p.AccessPaths | Where-Object { $_ -and $_.StartsWith('\\?\Volume{') } } | ForEach-Object { $_.TrimEnd('\') } | Where-Object { $_ } | Select-Object -Unique); $d += @{ path=('\\.\PhysicalDrive'+$k.Number); name=$k.FriendlyName; serial=$k.SerialNumber; size=[long]$k.Size; sector_size=[long]$k.LogicalSectorSize; volumes=$v; fixed=($k.BusType -notin @('USB','SD','MMC')); write_protected=[bool]$k.IsReadOnly; external=(($k.BusType -eq 'USB') -and ("$m" -like 'External*' -or "$m" -like 'Fixed*')) } } catch {} }; ConvertTo-Json -InputObject @($d) -Compress -Depth 4`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	hide(cmd)
	b, e := cmd.Output()
	if e != nil {
		// cmd.Stderr is nil, so ExitError carries PowerShell's own message; pass it
		// through instead of just "exit status 1".
		if ee, ok := e.(*exec.ExitError); ok {
			if msg := firstLine(string(ee.Stderr)); msg != "" {
				return nil, fmt.Errorf("%w: %s", e, msg)
			}
		}
		return nil, e
	}
	// ConvertTo-Json unwraps a one-element array to a lone object on some
	// PowerShell versions; accept either shape.
	var ds []Drive
	if trimmed := strings.TrimSpace(string(b)); trimmed == "" {
		return nil, nil
	} else if strings.HasPrefix(trimmed, "{") {
		var one Drive
		if e = json.Unmarshal(b, &one); e == nil {
			ds = []Drive{one}
		}
	} else {
		e = json.Unmarshal(b, &ds)
	}
	// a write-protected card is listed (not usable), a read-only fixed disk is not
	out := ds[:0]
	for _, d := range ds {
		d.Serial = strings.TrimSpace(d.Serial)
		if !(d.Fixed && d.WriteProtected) {
			out = append(out, d)
		}
	}
	return out, e
}

// ListWithWarnings keeps usable cards even if another disk could not be read.
// Without all it is exactly the old listing. With all, the extended search
// (main #35) runs, and every drive the old all-drives listing would have shown
// is kept as well, so ticking the box never shows less than before.
func ListWithWarnings(all bool) ([]Drive, []string, error) {
	if !all {
		ds, err := legacyList(false)
		return ds, nil, err
	}
	old, oldErr := legacyList(true)
	ds, warnings, err := listExtended()
	if err != nil {
		if oldErr != nil {
			return nil, nil, err
		}
		return old, []string{err.Error()}, nil
	}
	seen := map[string]bool{}
	for _, d := range ds {
		seen[strings.ToLower(d.Path)] = true
	}
	for _, d := range old {
		if !seen[strings.ToLower(d.Path)] {
			ds = append(ds, d)
		}
	}
	return ds, warnings, nil
}

func listExtended() ([]Drive, []string, error) {
	osDisk, err := windowsVolumeDisk()
	if err != nil {
		return nil, nil, fmt.Errorf("identifying Windows disk: %w", err)
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", windowsDiskScript)
	hide(cmd)
	b, e := cmd.Output()
	if e != nil {
		// cmd.Stderr is nil, so ExitError carries PowerShell's own message; pass it
		// through instead of just "exit status 1".
		if ee, ok := e.(*exec.ExitError); ok {
			if msg := firstLine(string(ee.Stderr)); msg != "" {
				return nil, nil, fmt.Errorf("%w: %s", e, msg)
			}
		}
		return nil, nil, e
	}
	return mergeWindows(b, true, osDisk, volumeDisk, probeDisk)
}

// Disk IOCTLs and the SET_DISK_ATTRIBUTES layout (ntdddisk.h). Taking the disk
// offline force-dismounts every volume and, unlike per-volume locking, stops
// Windows from auto-mounting any partition for as long as it stays offline,
// including partitions this write creates. Version/Persist/Attributes offsets
// line up on both amd64 and 386 (Version 4 + Persist 4 puts Attributes at 8).
const (
	ioctlSetDiskAttributes = 0x0007C0F4 // IOCTL_DISK_SET_DISK_ATTRIBUTES
	ioctlUpdateProperties  = 0x00070140 // IOCTL_DISK_UPDATE_PROPERTIES
	diskAttributeOffline   = 0x0000000000000001
)

type setDiskAttributes struct {
	Version        uint32
	Persist        uint32 // BOOLEAN Persist + BYTE Reserved1[3]; left 0 so it never persists across reboot
	Attributes     uint64
	AttributesMask uint64
	Reserved2      [4]uint32
}

// setDiskOffline marks the physical disk offline (or back online) and makes
// Windows re-read it so the change takes effect (dismount on offline, remount on
// online). The handle must be opened for read and write.
func setDiskOffline(h windows.Handle, offline bool) error {
	attr := setDiskAttributes{Version: uint32(unsafe.Sizeof(setDiskAttributes{})), AttributesMask: diskAttributeOffline}
	if offline {
		attr.Attributes = diskAttributeOffline
	}
	var n uint32
	e := windows.DeviceIoControl(h, ioctlSetDiskAttributes, (*byte)(unsafe.Pointer(&attr)), uint32(unsafe.Sizeof(attr)), nil, 0, &n, nil)
	if e != nil {
		return e
	}
	// Best effort: a reader that took the attribute should also accept the re-read.
	windows.DeviceIoControl(h, ioctlUpdateProperties, nil, 0, nil, 0, &n, nil)
	return nil
}

func Open(d Drive, write bool) (*Handle, error) {
	d, e := Revalidate(d)
	if e != nil {
		return nil, e
	}
	if write && d.WriteProtected {
		return nil, errWriteProtected
	}
	var volumes []windows.Handle
	offlined := false
	path := d.Path
	cleanup := func() {
		for _, h := range volumes {
			windows.CloseHandle(h)
		}
		// Bring the disk back online so Windows re-reads the new table and mounts
		// the card for the user. Done on a fresh handle because the write handle
		// is closed first by Handle.Close.
		if offlined {
			if p, e := windows.UTF16PtrFromString(path); e == nil {
				if rh, e := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0); e == nil {
					setDiskOffline(rh, false)
					windows.CloseHandle(rh)
				}
			}
		}
	}
	p, e := windows.UTF16PtrFromString(d.Path)
	if e != nil {
		cleanup()
		return nil, e
	}
	access := uint32(windows.GENERIC_READ)
	if write {
		access |= windows.GENERIC_WRITE
	}
	h, e := windows.CreateFile(p, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_WRITE_THROUGH, 0)
	if e != nil {
		cleanup()
		return nil, e
	}
	// Validate capacity while the disk is still online; geometry queries are most
	// reliable before any offline/dismount below.
	var n uint32
	var size int64
	if e = windows.DeviceIoControl(h, 0x7405c, nil, 0, (*byte)(unsafe.Pointer(&size)), 8, &n, nil); e != nil || size != d.Size {
		windows.CloseHandle(h)
		cleanup()
		return nil, errCapacityChanged
	}
	if write {
		// Preferred path: take the whole disk offline. This clears every mounted
		// volume at once and keeps Windows from re-mounting a partition mid-write
		// (the raw image and the raw FAT writes to BOOT would otherwise be denied,
		// especially when adding hotfixes after a fresh install re-creates the
		// partitions). Fall back to per-volume lock and dismount for a reader whose
		// driver rejects SET_DISK_ATTRIBUTES.
		if err := setDiskOffline(h, true); err == nil {
			offlined = true
		} else if d.incompleteVolumes {
			// A failed query can leave an incomplete list. Never interpret
			// an empty Volumes slice as proof that no mounted volume needs locking.
			windows.CloseHandle(h)
			cleanup()
			return nil, fmt.Errorf("%s%s (%w)", BusyPrefix, d.Path, err)
		} else {
			for _, v := range d.Volumes {
				vp, e := windows.UTF16PtrFromString(v)
				if e != nil {
					windows.CloseHandle(h)
					cleanup()
					return nil, e
				}
				vh, e := windows.CreateFile(vp, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
				if e != nil {
					windows.CloseHandle(h)
					cleanup()
					return nil, e
				}
				volumes = append(volumes, vh)
				var n uint32
				for _, op := range []uint32{0x90018, 0x90020} { // FSCTL_LOCK_VOLUME, FSCTL_DISMOUNT_VOLUME
					if e = windows.DeviceIoControl(vh, op, nil, 0, nil, 0, &n, nil); e != nil {
						windows.CloseHandle(h)
						cleanup()
						return nil, fmt.Errorf("%s%s (%w)", BusyPrefix, v, e)
					}
				}
			}
		}
	}
	f := os.NewFile(uintptr(h), d.Path)
	return &Handle{File: f, Cleanup: cleanup}, nil
}
