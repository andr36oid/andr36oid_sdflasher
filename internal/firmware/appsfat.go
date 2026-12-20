package firmware

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"

	"github.com/diskfs/go-diskfs/filesystem/fat32"
)

// go-diskfs v1.9.4 leaves the input FSInfo count unchanged, uses the
// root cluster instead of zero for ".." and gives .andr36oid a blank
// 8.3 stem. Finish the private FAT copy after its last library write.
// Only directory slots and FSInfo hints change, never file data or chains.
func finishAppsFAT(f *os.File, vol *fat32.FileSystem, size int64) error {
	bad := errors.New("invalid AUTOAPK FAT32 metadata")
	le := binary.LittleEndian
	var boot [512]byte
	if _, err := f.ReadAt(boot[:], 0); err != nil {
		return err
	}
	sector := func(i int) int64 { return 512 * int64(le.Uint16(boot[i:])) }
	data, unit := int64(vol.DataStart()), int64(vol.BytesPerCluster())
	// mkfs.fat can round the volume down to a whole track inside its partition.
	volumeSize := int64(le.Uint32(boot[32:])) * 512
	if le.Uint16(boot[11:]) != 512 || unit < 512 || unit > 65536 || data >= volumeSize || volumeSize > size {
		return bad
	}
	count := (volumeSize-data)/unit + 2
	if count > 1<<23 || count > int64(le.Uint32(boot[36:]))*128 {
		return bad
	}
	fat := make([]byte, count*4)
	if _, err := f.ReadAt(fat, sector(14)); err != nil {
		return err
	}
	next := func(c uint32) uint32 { return le.Uint32(fat[c*4:]) & 0x0fffffff }
	valid := func(c uint32) bool { return c >= 2 && int64(c) < count }
	offset := func(c uint32) int64 { return data + int64(c-2)*unit }
	root := le.Uint32(boot[44:])
	dirs := []uint32{root}
	seen := map[uint32]bool{}
	buf := make([]byte, unit)
	for len(dirs) > 0 {
		dir := dirs[0]
		dirs = dirs[1:]
		aliases := map[string]bool{}
		var lfn []int64
		for c := dir; c < 0xffffff8; c = next(c) {
			if !valid(c) || seen[c] {
				return bad
			}
			seen[c] = true
			if _, err := f.ReadAt(buf, offset(c)); err != nil {
				return err
			}
			for i := 0; i < len(buf); i += 32 {
				slot := buf[i : i+32]
				if slot[0] == 0 {
					break
				}
				pos := offset(c) + int64(i)
				if slot[11] == 0xf {
					lfn = append(lfn, pos+13)
					continue
				}
				first := uint32(le.Uint16(slot[20:]))<<16 | uint32(le.Uint16(slot[26:]))
				if slot[0] == ' ' {
					if len(lfn) == 0 {
						return bad
					}
					// Give the long name a nonempty alias and refresh all LFN checksums.
					copy(slot[:8], fmt.Sprintf("~%07X", first))
					if _, err := f.WriteAt(slot[:8], pos); err != nil {
						return err
					}
					var sum byte
					for _, b := range slot[:11] {
						sum = (sum>>1 | sum<<7) + b
					}
					for _, p := range lfn {
						if _, err := f.WriteAt([]byte{sum}, p); err != nil {
							return err
						}
					}
				}
				lfn = lfn[:0]
				key := string(slot[:11])
				if aliases[key] {
					return errors.New("duplicate AUTOAPK short name")
				}
				aliases[key] = true
				if slot[11]&0x10 == 0 || slot[0] == '.' {
					continue
				}
				if !valid(first) {
					return bad
				}
				dirs = append(dirs, first)
				if dir == root {
					var parent [32]byte
					p := offset(first) + 32
					if _, err := f.ReadAt(parent[:], p); err != nil {
						return err
					}
					if string(parent[:11]) != "..         " {
						return bad
					}
					le.PutUint16(parent[20:], 0)
					le.PutUint16(parent[26:], 0)
					if _, err := f.WriteAt(parent[:], p); err != nil {
						return err
					}
				}
			}
		}
	}
	var free uint32
	for c := uint32(2); valid(c); c++ {
		if next(c) == 0 {
			free++
		}
	}
	var hints [8]byte
	le.PutUint32(hints[:], free)
	le.PutUint32(hints[4:], 0xffffffff) // no cached next-free cluster
	for _, p := range []int64{sector(48), sector(50) + sector(48)} {
		if p < 512 || p >= sector(14) {
			return bad
		}
		if _, err := f.WriteAt(hints[:], p+488); err != nil {
			return err
		}
	}
	return nil
}
