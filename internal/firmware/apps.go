package firmware

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/andr36oid/andr36oid-sdflasher/internal/i18n"
	"github.com/diskfs/go-diskfs/backend/file"
	"github.com/diskfs/go-diskfs/filesystem"
	"github.com/diskfs/go-diskfs/filesystem/fat32"
)

const appsManifest = "andr36oid-apps.json"
const maxManifest = 4 << 20

type appEntry struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type appsManifestV1 struct {
	Format int        `json:"format"`
	Build  string     `json:"build"`
	Files  []appEntry `json:"files"`
	SHA256 string     `json:"sha256"`
}

func appDigest(s string) bool {
	_, e := hex.DecodeString(s)
	return e == nil && len(s) == 64 && strings.ToLower(s) == s
}

var errAppsInfo = i18n.NewFormat("This image has missing or conflicting apps information on BOOT. Download the image again.")
var errAppsMode = i18n.NewFormat("Unknown AUTOAPK setting on BOOT. This flasher supports image or zip. Check for a newer flasher.")

// The choice and both pins come from BOOT, independently of the ZIP.
func checkAppsPins(raw []byte) error {
	fields := map[string]string{}
	lines := strings.Split(string(raw), "\n")
	for i, line := range lines {
		key, value, ok := strings.Cut(line, "=")
		switch strings.TrimSpace(key) {
		case "autoapk", "apps_build", "apps_set_sha256":
			if !ok || key != strings.TrimSpace(key) || i == len(lines)-1 || value == "" || fields[key] != "" ||
				strings.IndexFunc(value, func(r rune) bool { return r < '!' || r > '~' }) >= 0 {
				return errAppsInfo.New()
			}
			fields[key] = value
		}
	}
	build, digest := fields["apps_build"], fields["apps_set_sha256"]
	switch fields["autoapk"] {
	case "", "image":
		if build != "" || digest != "" {
			return errAppsInfo.New()
		}
	case "zip":
		meta, _ := ParseBuildInfo(raw)
		if meta["format"] != "2" || meta["min_installer_format"] != "3" && meta["min_installer_format"] != "4" || build == "" || !appDigest(digest) {
			return errAppsInfo.New()
		}
	default:
		return errAppsMode.New()
	}
	return nil
}

func (im *Image) NeedsApps() bool { return im.Facts["autoapk"] == "zip" }

// A directory and a file cannot share a FAT name. Different spelling of
// the same directory is ambiguous too, even if its children differ.
func registerAppName(names map[string]string, name string) bool {
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, `\:*?"<>|`) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	prefix := ""
	parts := strings.Split(name, "/")
	for i, p := range parts {
		if strings.TrimRight(p, ". ") != p || len(utf16.Encode([]rune(p))) > 255 {
			return false
		}
		prefix = path.Join(prefix, p)
		key := strings.ToUpper(prefix)
		dir := i+1 < len(parts)
		if old, ok := names[key]; ok && (!dir || old != prefix+"/") {
			return false
		}
		if dir {
			names[key] = prefix + "/"
		} else {
			names[key] = prefix
		}
	}
	return true
}

func manifest(z *zip.Reader, im *Image) (appsManifestV1, []byte, error) {
	var m appsManifestV1
	bad := errors.New("invalid apps ZIP. Choose the apps ZIP from the same release as the image")
	if len(z.File) < 2 || len(z.File) > 65536 {
		return m, nil, bad
	}
	entries := make(map[string]*zip.File)
	for _, f := range z.File {
		if !f.Mode().IsRegular() || !utf8.ValidString(f.Name) || entries[f.Name] != nil {
			return m, nil, bad
		}
		entries[f.Name] = f
	}
	last := z.File[len(z.File)-1]
	if last.Name != appsManifest || last.UncompressedSize64 > maxManifest {
		return m, nil, bad
	}
	r, e := last.Open()
	if e != nil {
		return m, nil, e
	}
	defer r.Close()
	raw, e := io.ReadAll(io.LimitReader(r, maxManifest+1))
	if e != nil || len(raw) > maxManifest || !utf8.Valid(raw) || json.Unmarshal(raw, &m) != nil || m.Format != 1 || len(m.Files) != len(entries)-1 {
		return m, nil, bad
	}
	if m.Build == "" || m.Build != im.Facts["apps_build"] || !appDigest(m.SHA256) || m.SHA256 != im.Facts["apps_set_sha256"] {
		return m, nil, errors.New("the apps ZIP does not match this image. Choose both files from the same release")
	}
	names := map[string]string{strings.ToUpper(appsManifest): appsManifest}
	set := sha256.New()
	previous := ""
	for _, a := range m.Files {
		f := entries[a.Name]
		if a.Name <= previous || !registerAppName(names, a.Name) || f == nil || a.Size < 0 || a.Size >= 1<<32 || uint64(a.Size) != f.UncompressedSize64 || !appDigest(a.SHA256) {
			return m, nil, bad
		}
		fmt.Fprintf(set, "%s\t%d\t%s\n", a.SHA256, a.Size, a.Name)
		previous = a.Name
	}
	if hex.EncodeToString(set.Sum(nil)) != m.SHA256 {
		return m, nil, bad
	}
	return m, raw, nil
}

// CheckApps checks the selection in the UI. PrepareApps repeats the checks
// while writing the private FAT copy, in case the inputs changed.
func CheckApps(ctx context.Context, im *Image, progress func(int64, int64)) error {
	return unpackApps(ctx, im, nil, progress)
}

// Stream in bounded chunks. A large APK need not fit in the phone's memory.
func unpackApps(ctx context.Context, im *Image, dst filesystem.FileSystem, progress func(int64, int64)) error {
	f, e := os.Open(im.AppsPath)
	if e != nil {
		return e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return e
	}
	if !st.Mode().IsRegular() || st.Size() >= 2<<30 {
		return errors.New("choose a release apps ZIP smaller than 2 GiB")
	}
	z, e := zip.NewReader(f, st.Size())
	if e != nil {
		return e
	}
	m, raw, e := manifest(z, im)
	if e != nil {
		return e
	}
	part, ok := im.Table.Find("AUTOAPK")
	if !ok {
		return errors.New("AUTOAPK partition missing")
	}
	total := int64(len(raw))
	entries := make(map[string]*zip.File)
	for _, f := range z.File {
		entries[f.Name] = f
	}
	for _, a := range m.Files {
		total += a.Size
	}
	if total > part.Size() {
		return errors.New("the bundled apps do not fit in AUTOAPK")
	}
	buf := make([]byte, 4<<20)
	var done int64
	for _, a := range m.Files {
		if e = ctx.Err(); e != nil {
			return e
		}
		input, err := entries[a.Name].Open()
		if err != nil {
			return err
		}
		err = copyApp(ctx, dst, a, input, buf, func(n int64) {
			done += n
			if progress != nil {
				progress(done, total)
			}
		})
		input.Close()
		if err != nil {
			return fmt.Errorf("checking apps ZIP entry %s: %w", a.Name, err)
		}
	}
	// The console uses the manifest as its completion marker.
	if dst != nil {
		if e = writeBootFile(dst, appsManifest, raw); e != nil {
			return e
		}
		// The FAT backend can open an existing entry by its generated 8.3
		// alias even with O_EXCL. Check the actual names before committing.
		for _, a := range m.Files {
			st, err := dst.Stat(a.Name)
			if err != nil || st.IsDir() || st.Size() != a.Size {
				return fmt.Errorf("AUTOAPK could not store %q under its original name and size", a.Name)
			}
		}
	}
	if progress != nil {
		progress(total, total)
	}
	return nil
}

func copyApp(ctx context.Context, dst filesystem.FileSystem, a appEntry, r io.Reader, buf []byte, advance func(int64)) (err error) {
	h := sha256.New()
	var out io.Writer = h
	if dst != nil {
		if parent := path.Dir(a.Name); parent != "." {
			if e := dst.Mkdir(parent); e != nil {
				return e
			}
		}
		file, e := dst.OpenFile(a.Name, os.O_CREATE|os.O_RDWR|os.O_EXCL)
		if e != nil {
			return e
		}
		defer func() {
			if closeErr := file.Close(); err == nil {
				err = closeErr
			}
		}()
		out = io.MultiWriter(h, file)
	}
	for remaining := a.Size; remaining > 0; {
		if e := ctx.Err(); e != nil {
			return e
		}
		chunk := buf[:min(int64(len(buf)), remaining)]
		if _, e := io.ReadFull(r, chunk); e != nil {
			return e
		}
		if n, e := out.Write(chunk); e != nil {
			return e
		} else if n != len(chunk) {
			return io.ErrShortWrite
		}
		advance(int64(len(chunk)))
		remaining -= int64(len(chunk))
	}
	// Read through EOF to verify the ZIP CRC, including for zero-length entries.
	if n, e := r.Read(buf[:1]); n != 0 || e != io.EOF || hex.EncodeToString(h.Sum(nil)) != a.SHA256 {
		return errors.New("damaged file in apps ZIP")
	}
	return nil
}

// PrepareApps edits a private copy of the exact FAT from the source image.
// Only the normal, aligned, read-back-verified flash path touches the device.
func PrepareApps(ctx context.Context, im *Image, src io.ReaderAt, dir string, progress func(int64, int64)) (*os.File, error) {
	part, ok := im.Table.Find("AUTOAPK")
	if !ok || !im.Table.GPT {
		return nil, errors.New("AUTOAPK partition missing")
	}
	if im.AppsPath == "" {
		return nil, errors.New("choose the apps ZIP that came with this image")
	}
	if e := CheckSpace(dir, part.Size()); e != nil {
		return nil, e
	}
	out, e := os.CreateTemp(dir, "image-apps-*.fat")
	if e != nil {
		return nil, e
	}
	success := false
	defer func() {
		if !success {
			out.Close()
			os.Remove(out.Name())
		}
	}()
	if progress != nil {
		progress(0, 0)
	}
	if e = out.Truncate(part.Size()); e != nil {
		return nil, e
	}
	buf := make([]byte, 4<<20)
	zeros := make([]byte, len(buf))
	for off := int64(0); off < part.Size(); {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		n := min(part.Size()-off, int64(len(buf)))
		if _, e = src.ReadAt(buf[:n], part.Offset()+off); e != nil {
			return nil, e
		}
		if !bytes.Equal(buf[:n], zeros[:n]) {
			if _, e = out.WriteAt(buf[:n], off); e != nil {
				return nil, e
			}
		}
		off += n
	}
	volume, e := fat32.Read(file.New(out, false), part.Size(), 0, 512)
	if e != nil {
		return nil, e
	}
	existing, e := volume.ReadDir(".")
	if e != nil {
		return nil, e
	}
	if len(existing) != 0 {
		return nil, errors.New("expected an empty AUTOAPK partition in the image")
	}
	if e = unpackApps(ctx, im, volume, progress); e != nil {
		return nil, e
	}
	if e = finishAppsFAT(out, volume, part.Size()); e != nil {
		return nil, e
	}
	if e = out.Sync(); e != nil {
		return nil, e
	}
	st, e := out.Stat()
	if e != nil {
		return nil, e
	}
	if st.Size() != part.Size() {
		return nil, errors.New("bundled apps exceed the AUTOAPK partition")
	}
	success = true
	return out, nil
}
