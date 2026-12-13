package flash

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/andr36oid/andr36oid-sdflasher/internal/firmware"
)

const personalManifest = "personal.json"

type personalBackup struct {
	Size    int64         `json:"size"`
	Entries []backupEntry `json:"entries"`
}

func personalRanges(p *Plan) ([]Range, error) {
	if p.Mode != "update" {
		return nil, errors.New("personal backups require an update plan")
	}
	var ranges []Range
	for _, r := range p.Protected {
		if r.Name == "userdata" || r.Name == "EASYROMS" {
			ranges = append(ranges, r)
		}
	}
	if len(ranges) == 0 || len(ranges) > 2 {
		return nil, errors.New("invalid personal backup partitions")
	}
	if _, e := identityRanges(p.Size, ranges); e != nil {
		return nil, e
	}
	return ranges, nil
}

func personalArchive(index int) string {
	return fmt.Sprintf("personal-%03d.img.gz", index)
}

// savePersonal preserves the filesystems that hold saves and app settings in their
// native format, including devices whose userdata is F2FS. The archives live with
// the system recovery backup on the computer or phone.
func savePersonal(ctx context.Context, card io.ReaderAt, p *Plan, dir string, notify func(Progress)) (*personalBackup, error) {
	ranges, e := personalRanges(p)
	if e != nil {
		return nil, e
	}
	b := &personalBackup{Size: p.Size}
	var created []string
	complete := false
	defer func() {
		if !complete {
			for _, name := range created {
				os.Remove(name)
			}
		}
	}()
	for i, r := range ranges {
		name := personalArchive(i)
		path := filepath.Join(dir, name)
		out, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return nil, e
		}
		created = append(created, path)
		sum, e := compressPersonal(ctx, out, card, r, notify)
		e = errors.Join(e, out.Close())
		if e != nil {
			return nil, e
		}
		b.Entries = append(b.Entries, backupEntry{Range: r, File: name, SHA256: sum})
	}
	manifest, e := json.Marshal(b)
	if e != nil {
		return nil, e
	}
	path := filepath.Join(dir, personalManifest)
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return nil, e
	}
	created = append(created, path)
	_, e = f.Write(manifest)
	if e == nil {
		e = f.Sync()
	}
	if e = errors.Join(e, f.Close()); e != nil {
		return nil, e
	}
	complete = true
	return b, nil
}

func compressPersonal(ctx context.Context, file *os.File, card io.ReaderAt, r Range, notify func(Progress)) (string, error) {
	f, e := gzip.NewWriterLevel(file, gzip.BestSpeed)
	if e != nil {
		return "", e
	}
	sum := sha256.New()
	e = streamPersonal(ctx, io.MultiWriter(f, sum), io.NewSectionReader(card, r.Offset, r.Length), r.Length, func(n int64) {
		notify(Progress{Phase: "backup", Name: "Backing up saves and settings", Done: n, Total: r.Length})
	})
	e = errors.Join(e, f.Close())
	if e == nil {
		e = file.Sync()
	}
	return hex.EncodeToString(sum.Sum(nil)), e
}

// restorePersonal verifies all archives before the first repair and restores
// only partitions whose contents differ from the saved copy.
func restorePersonal(ctx context.Context, raw Device, plan *Plan, dir string, backup *personalBackup, notify func(Progress)) error {
	ranges, e := personalRanges(plan)
	if e != nil {
		return e
	}
	if backup.Size != plan.Size || len(backup.Entries) != len(ranges) {
		return errors.New("personal backup does not match the card")
	}
	var changed []backupEntry
	for i, ent := range backup.Entries {
		if ent.Range != ranges[i] || ent.File != personalArchive(i) {
			return errors.New("personal backup does not match the card")
		}
		forgetCached(raw, ent.Offset, ent.Length)
		onCard, e := firmware.Hash(ctx, io.NewSectionReader(raw, ent.Offset, ent.Length), ent.Length, func(n, total int64) {
			notify(Progress{Phase: "verifying", Name: "Checking saved games and settings", Done: n, Total: total})
		})
		if e != nil {
			return e
		}
		if onCard != ent.SHA256 {
			changed = append(changed, ent)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	for _, ent := range backup.Entries {
		if e := readPersonal(ctx, dir, ent, io.Discard, nil); e != nil {
			return e
		}
	}
	repair := &Plan{Size: plan.Size}
	for _, r := range plan.Protected {
		if r.Name != "userdata" && r.Name != "EASYROMS" {
			repair.Protected = append(repair.Protected, r)
		}
	}
	for _, ent := range changed {
		repair.Writes = append(repair.Writes, Write{Range: ent.Range})
	}
	if e := repair.Validate(); e != nil {
		return e
	}
	disk := &guardedDevice{Device: deviceErrors{raw}, plan: repair}
	for _, ent := range changed {
		if e := readPersonal(ctx, dir, ent, io.NewOffsetWriter(disk, ent.Offset), func(n int64) {
			notify(Progress{Phase: "verifying", Name: "Restoring saves and settings", Done: n, Total: ent.Length})
		}); e != nil {
			return e
		}
		if e := disk.Sync(); e != nil {
			return e
		}
		forgetCached(raw, ent.Offset, ent.Length)
		sum, e := firmware.Hash(ctx, io.NewSectionReader(raw, ent.Offset, ent.Length), ent.Length, nil)
		if e != nil {
			return e
		}
		if sum != ent.SHA256 {
			return errors.New("personal backup restore did not verify")
		}
	}
	return nil
}

func readPersonal(ctx context.Context, dir string, ent backupEntry, target io.Writer, progress func(int64)) error {
	f, e := os.Open(filepath.Join(dir, ent.File))
	if e != nil {
		return e
	}
	defer f.Close()
	reader, e := gzip.NewReader(f)
	if e != nil {
		return e
	}
	defer reader.Close()
	sum := sha256.New()
	if e := streamPersonal(ctx, io.MultiWriter(target, sum), reader, ent.Length, progress); e != nil {
		return e
	}
	var tail [1]byte
	n, e := reader.Read(tail[:])
	if n != 0 || e != io.EOF || hex.EncodeToString(sum.Sum(nil)) != ent.SHA256 {
		return errors.New("personal backup checksum mismatch")
	}
	return nil
}

func streamPersonal(ctx context.Context, out io.Writer, in io.Reader, length int64, progress func(int64)) error {
	buffer := make([]byte, 4<<20)
	for done := int64(0); done < length; {
		if e := ctx.Err(); e != nil {
			return e
		}
		bytes := buffer[:min(int64(len(buffer)), length-done)]
		if _, e := io.ReadFull(in, bytes); e != nil {
			return e
		}
		n, e := out.Write(bytes)
		if e != nil {
			return e
		}
		if n != len(bytes) {
			return io.ErrShortWrite
		}
		done += int64(n)
		if progress != nil {
			progress(done)
		}
	}
	return nil
}
