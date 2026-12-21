package platform

import (
	"encoding/binary"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestWindowsRecovery(t *testing.T) {
	const base = `{"disks":[{"number":0,"system":true},{"number":1,"boot":true},{"number":3,"bus":7,"size":1500000000,"read_only":true,"drive":{"sector_size":512,"name":"reader","serial":" 42 "}}],"errors":[{"number":2,"message":"อ่านไม่ได้\r\nmore"}]}`
	probes := 0
	get := func(n int) (nativeDisk, error) {
		probes++
		if n == 0 || n == 1 || n == 4 {
			t.Fatal("probed protected disk", n)
		}
		if n == 2 || n == 3 {
			return nativeDisk{size: 1 << 35, sector: 512, bus: 7, removable: true}, nil
		}
		return nativeDisk{}, nil
	}
	disks, w, err := mergeWindows([]byte(base), false, 4, nil, get)
	if err != nil || len(w) != 1 || w[0] != "Disk 2 could not be read: อ่านไม่ได้" || len(disks) != 2 || probes != 29 {
		t.Fatal(disks, w, err, probes)
	}
	if disks[0].Serial != "42" || !disks[0].WriteProtected || disks[0].Size != 1500000000 || disks[1].Path != `\\.\PhysicalDrive2` || !disks[1].incompleteVolumes {
		t.Fatal(disks)
	}
}

func TestWindowsNoUnsafeRecovery(t *testing.T) {
	probe := func(n int) (nativeDisk, error) {
		switch n {
		case 0, 1, 2:
			t.Fatalf("protected or excluded disk %d", n)
		case 3:
			return nativeDisk{size: 1 << 30, sector: 512, bus: 7}, nil
		case 4:
			return nativeDisk{size: 1<<30 - 1, sector: 512, bus: 7, removable: true}, nil
		case 5:
			return nativeDisk{size: 1 << 31, sector: 512, bus: 11, removable: true}, nil
		case 6:
			return nativeDisk{size: 1 << 31, sector: 512, bus: 11, removable: true, readOnly: true}, nil
		case 7:
			return nativeDisk{size: 1 << 31, sector: 4096, bus: 12, removable: true, readOnly: true}, nil
		case 8:
			return nativeDisk{}, errors.New("provider denied access")
		}
		return nativeDisk{}, nil
	}
	const data = `{"disks":[{"number":1,"system":true},{"number":2,"blocked":true}]}`
	for _, all := range []bool{false, true} {
		d, w, e := mergeWindows([]byte(data), all, 0, nil, probe)
		if e != nil || len(w) != 1 || !strings.HasPrefix(w[0], "Disk 8") || len(d) == 0 {
			t.Fatal(d, w, e)
		}
		if all {
			if len(d) != 2 || !d[0].Fixed {
				t.Fatal(d)
			}
		} else if len(d) != 1 {
			t.Fatal(d)
		}
		if last := d[len(d)-1]; last.SectorSize != 4096 || !last.WriteProtected || last.Fixed {
			t.Fatal(last)
		}
	}
}

func TestWindowsGeometry(t *testing.T) {
	b := make([]byte, 32)
	for _, media := range []uint32{0, 11, 12} {
		binary.LittleEndian.PutUint32(b[8:], media)
		binary.LittleEndian.PutUint32(b[20:], 512)
		binary.LittleEndian.PutUint64(b[24:], 64000000000)
		d, err := readGeometry(b)
		if err != nil || d.sector != 512 || d.size != 64000000000 || d.removable != (media == 11) {
			t.Fatal(d, err)
		}
	}
	if _, err := readGeometry(b[:31]); err == nil {
		t.Fatal("short geometry")
	}
}

// Captured from disks.ps1 under PowerShell 7 with simulated storage cmdlets.
// The Thai exception, trailing serial spaces and singleton volume arrays
// exercise actual ConvertTo-Json output without needing a card reader.
func inventory(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/disks-" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestWindowsRecordedListings(t *testing.T) {
	probe := func(n int) (nativeDisk, error) {
		if n < 2 || n >= 32 {
			t.Fatal("protected or out of range", n)
		}
		if n == 2 {
			return nativeDisk{size: 31914983424, sector: 512, bus: 7, removable: true}, nil
		}
		return nativeDisk{}, nil
	}
	for _, all := range []bool{false, true} {
		for _, c := range []string{"good", "mixed", "bad", "empty", "provider"} {
			t.Run(c, func(t *testing.T) {
				count := 0
				volume := func(v string) (int, error) {
					if !strings.HasPrefix(v, "\\\\?\\Volume{") {
						t.Fatal(v)
					}
					return 1, nil
				}
				ds, w, err := mergeWindows(inventory(t, c), all, 0, volume, func(n int) (nativeDisk, error) {
					if n == 2 {
						count++
					}
					return probe(n)
				})
				if err != nil || len(ds) == 0 || count != 1 {
					t.Fatal(ds, w, err, count)
				}
				if c == "bad" || c == "mixed" {
					if len(w) != 1 || w[0] != "Disk 2 could not be read: ไม่สามารถอ่านการ์ดได้" {
						t.Fatal(w)
					}
				} else if c == "provider" {
					if len(w) != 1 || w[0] != "provider offline" {
						t.Fatal(w)
					}
				} else if len(w) != 0 {
					t.Fatal(w)
				}
				card := ds[len(ds)-1]
				if card.Path != physicalPath(2) || card.Size != 31914983424 || card.SectorSize != 512 || card.incompleteVolumes != (c != "good") {
					t.Fatal(card)
				}
				if c == "good" && (len(card.Volumes) != 1 || card.Serial != "000000000820" || card.Name != "Generic STORAGE DEVICE") {
					t.Fatal(card)
				}
				if c == "mixed" {
					if ds[0].Name != "การ์ด" || !ds[0].WriteProtected || ds[0].Serial != "000123" {
						t.Fatal(ds)
					}
					if all {
						if len(ds) != 3 || ds[1].Path != physicalPath(6) || !ds[1].Fixed {
							t.Fatal(ds)
						}
					} else if len(ds) != 2 {
						t.Fatal(ds)
					}
				} else if len(ds) != 1 {
					t.Fatal(ds)
				}
			})
		}
	}
}

func TestWindowsProtectUnknownSystemAndMalformedData(t *testing.T) {
	never := func(n int) (nativeDisk, error) {
		t.Fatalf("probed %d without a system disk", n)
		return nativeDisk{}, nil
	}
	unresolved := func(string) (int, error) { return -1, errors.New("unavailable") }
	ds, w, e := mergeWindows(inventory(t, "empty"), true, 0, unresolved, never)
	if len(ds) != 0 || len(w) == 0 || e != nil {
		t.Fatal(ds, w, e)
	}
	for _, raw := range []string{"", "null", "{}", "{\"disks\":[{}]}", "{\"disks\":[{\"number\":-1}]}"} {
		if ds, _, e := mergeWindows([]byte(raw), true, 1, nil, never); e == nil || len(ds) != 0 {
			t.Fatal(raw)
		}
	}
	if _, _, e := mergeWindows(inventory(t, "mixed"), true, -1, nil, never); e == nil {
		t.Fatal("missing Windows disk")
	}
}

func TestWindowsFailedDetailsAndExternal(t *testing.T) {
	card := nativeDisk{size: 31914983424, sector: 512, bus: 7, removable: true}
	get := func(n int) (nativeDisk, error) {
		if n == 2 {
			return card, nil
		}
		return nativeDisk{}, nil
	}
	card.readOnly = true
	ds, _, _ := mergeWindows(inventory(t, "bad"), true, 0, nil, get)
	if len(ds) != 1 || !ds[0].WriteProtected {
		t.Fatal(ds)
	}
	card.external = true
	ds, _, _ = mergeWindows(inventory(t, "good"), false, 0, nil, get)
	if len(ds) != 1 || !ds[0].Large() || !ds[0].WriteProtected {
		t.Fatal(ds)
	}
	card.size++
	ds, w, _ := mergeWindows(inventory(t, "bad"), true, 0, nil, get)
	if len(ds) != 0 || len(w) != 2 {
		t.Fatal(ds, w)
	}
	if l := firstLine("\r\n  " + strings.Repeat("ส", 301)); len([]rune(l)) != 300 {
		t.Fatal("truncated error")
	}
}

func TestWindowsDescriptor(t *testing.T) {
	b := make([]byte, 64)
	b[10] = 1
	binary.LittleEndian.PutUint32(b[28:], 7)
	copy(b[40:], "  ABC123  \x00ignored")
	for _, offset := range []uint32{0, 3, 40, 64, 0xffffffff} {
		binary.LittleEndian.PutUint32(b[24:], offset)
		var d nativeDisk
		d.descriptor(b)
		if d.bus != 7 || d.external || (offset == 40 && d.serial != "ABC123") || (offset != 40 && d.serial != "") {
			t.Fatal(offset, d)
		}
	}
}

func TestWindowsPartialVolumeList(t *testing.T) {
	probe := func(int) (nativeDisk, error) { return nativeDisk{}, nil }
	ds, w, e := mergeWindows(inventory(t, "partial"), false, 1, nil, probe)
	if e != nil || len(w) != 1 || w[0] != "Disk 2 could not be read: volume lookup failed" || len(ds) != 1 || !ds[0].incompleteVolumes || len(ds[0].Volumes) != 0 || ds[0].Serial != "000000000820" {
		t.Fatal(ds, w, e)
	}
}

func TestWindowsOnlyExcludedAndDuplicateDisks(t *testing.T) {
	data := []byte(`{"disks":[{"number":0,"system":true},{"number":1,"boot":true},{"number":2,"size":1500000000,"bus":7,"drive":{}},{"number":2,"blocked":true},{"number":3,"bus":7,"size":1500000000,"drive":{}}]}`)
	ds, w, e := mergeWindows(data, true, 3, nil, func(n int) (nativeDisk, error) {
		if n < 4 {
			t.Fatalf("protected disk %d", n)
		}
		return nativeDisk{}, nil
	})
	if e != nil || len(w) != 1 || len(ds) != 0 {
		t.Fatal(ds, w, e)
	}
}
