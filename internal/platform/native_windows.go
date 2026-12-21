package platform

import (
	"encoding/binary"
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// Read-only discovery. All four queries use FILE_ANY_ACCESS (winioctl.h).
const (
	ioctlStorageGetDeviceNumber = 0x2d1080
	ioctlStorageQueryProperty   = 0x2d1400
	ioctlDiskGetDriveGeometryEx = 0x700a0
	ioctlDiskIsWritable         = 0x70024
)

func metadataHandle(path string) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
}

func volumeDisk(path string) (int, error) {
	h, err := metadataHandle(strings.TrimSuffix(path, "\\"))
	if err != nil {
		return -1, err
	}
	defer windows.CloseHandle(h)
	var b [12]byte // STORAGE_DEVICE_NUMBER
	var count uint32
	err = windows.DeviceIoControl(h, ioctlStorageGetDeviceNumber, nil, 0, &b[0], uint32(len(b)), &count, nil)
	if err != nil {
		return -1, err
	}
	n := binary.LittleEndian.Uint32(b[4:])
	if count != 12 || binary.LittleEndian.Uint32(b[:]) != 7 || n == 0xffffffff {
		return -1, fmt.Errorf("unknown disk for %s", path)
	}
	return int(n), nil
}

func windowsVolumeDisk() (int, error) {
	dir, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return -1, err
	}
	drive := filepath.VolumeName(dir)
	if len(drive) != 2 || drive[1] != ':' {
		return -1, fmt.Errorf("unexpected Windows directory %q", dir)
	}
	return volumeDisk("\\\\.\\" + drive)
}

func probeDisk(n int) (nativeDisk, error) {
	h, err := metadataHandle(physicalPath(n))
	if err == windows.ERROR_FILE_NOT_FOUND || err == windows.ERROR_PATH_NOT_FOUND || err == windows.ERROR_NOT_READY || err == windows.ERROR_NO_MEDIA_IN_DRIVE {
		return nativeDisk{}, nil
	}
	if err != nil {
		return nativeDisk{}, err
	}
	defer windows.CloseHandle(h)
	var b [4096]byte
	var count uint32
	err = windows.DeviceIoControl(h, ioctlDiskGetDriveGeometryEx, nil, 0, &b[0], uint32(len(b)), &count, nil)
	if err == windows.ERROR_NOT_READY || err == windows.ERROR_NO_MEDIA_IN_DRIVE {
		return nativeDisk{}, nil
	}
	if err != nil {
		return nativeDisk{}, err
	}
	d, err := readGeometry(b[:count])
	if err != nil || !d.removable {
		return d, err
	}
	// STORAGE_PROPERTY_QUERY for StorageDeviceProperty, PropertyStandardQuery.
	// A missing bus type requires Show all drives, as with a non-card bus.
	d.external = true // Treat unknown USB media conservatively.
	var query [12]byte
	if windows.DeviceIoControl(h, ioctlStorageQueryProperty, &query[0], uint32(len(query)), &b[0], uint32(len(b)), &count, nil) == nil && count >= 32 {
		d.descriptor(b[:count])
	}
	switch err := windows.DeviceIoControl(h, ioctlDiskIsWritable, nil, 0, nil, 0, &count, nil); err {
	case nil:
	case windows.ERROR_WRITE_PROTECT:
		d.readOnly = true
	default:
		return nativeDisk{}, fmt.Errorf("checking write protection: %w", err)
	}
	return d, nil
}
