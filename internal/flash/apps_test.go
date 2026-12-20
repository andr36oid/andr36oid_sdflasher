package flash

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/andr36oid/andr36oid-sdflasher/internal/firmware"
	"github.com/andr36oid/andr36oid-sdflasher/internal/layout"
	"github.com/diskfs/go-diskfs/backend/file"
	"github.com/diskfs/go-diskfs/filesystem/fat32"
)

const appsBuild = "eng.kenny.20261220.142354"
const appsJSON = "andr36oid-apps.json"

func appsFixture(t *testing.T, im *firmware.Image, names []string, fault string) {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	hash := sha256.New()
	var records []map[string]any
	add := func(name string, b []byte, link bool) {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if link {
			h.SetMode(os.ModeSymlink | 0777)
		}
		w, e := z.CreateHeader(h)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write(b); e != nil {
			t.Fatal(e)
		}
	}
	for _, name := range names {
		data := []byte("file " + name + "\n")
		if name == "Example.apk" {
			data = bytes.Repeat([]byte("abcd"), (2<<20)+1)
		}
		sum := fmt.Sprintf("%x", sha256.Sum256(data))
		n := len(data)
		if fault == "size" {
			n++
		}
		fmt.Fprintf(hash, "%s\t%d\t%s\n", sum, n, name)
		records = append(records, map[string]any{"name": name, "size": n, "sha256": sum})
		if fault == "tamper" {
			data[0] ^= 1
		}
		if fault != "missing" {
			add(name, data, fault == "link")
		}
	}
	digest := fmt.Sprintf("%x", hash.Sum(nil))
	im.Facts["autoapk"] = "zip"
	im.Facts["apps_build"] = appsBuild
	im.Facts["apps_set_sha256"] = digest
	if fault == "pin" {
		im.Facts["apps_set_sha256"] = Digest([]byte("different set"))
	}
	if fault == "build" {
		im.Facts["apps_build"] = "another"
	}
	if fault == "set" {
		digest = Digest([]byte("other"))
	}
	b, _ := json.Marshal(map[string]any{"format": 1, "build": appsBuild, "files": records, "sha256": digest})
	if fault == "extra" {
		add("extra", nil, false)
	}
	add(appsJSON, b, false)
	if fault == "order" {
		add("late", nil, false)
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	im.AppsPath = filepath.Join(t.TempDir(), "local-apps.zip")
	if e := os.WriteFile(im.AppsPath, buf.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
}

func TestAppsArchiveRejected(t *testing.T) {
	for _, test := range []struct {
		fault string
		names []string
	}{
		{"tamper", nil}, {"size", nil}, {"pin", nil}, {"build", nil}, {"set", nil}, {"missing", nil}, {"extra", nil}, {"order", nil}, {"link", nil},
		{"traversal", []string{"../outside"}}, {"absolute", []string{"/file"}}, {"slash", []string{"a\\b"}},
		{"case", []string{"A", "a"}}, {"duplicate", []string{"a", "a"}}, {"unsorted", []string{"z", "a"}},
		{"path-conflict", []string{"a", "a/b"}}, {"control", []string{"a\tb"}}, {"dot", []string{"dir/./b"}},
		{"fat", []string{"file."}}, {"reserved", []string{appsJSON}},
	} {
		t.Run(test.fault, func(t *testing.T) {
			im := &firmware.Image{Facts: map[string]string{}, Table: layout.Table{GPT: true, Parts: []layout.Partition{{Name: AutoAPK, Start: 1, End: 131072}}}}
			appsFixture(t, im, []string{"a.apk"}, "")
			if e := firmware.CheckApps(t.Context(), im, nil); e != nil {
				t.Fatal(e)
			}
			if test.names == nil {
				test.names = []string{"a.apk"}
			}
			appsFixture(t, im, test.names, test.fault)
			if e := firmware.CheckApps(context.Background(), im, nil); e == nil {
				t.Fatal("accepted invalid apps ZIP")
			}
		})
	}
}

func TestAppsInstall(t *testing.T) {
	for _, prepared := range []bool{false, true} {
		t.Run(fmt.Sprint(prepared), func(t *testing.T) {
			im, card, dst, boot, _ := preparedSample(t)
			if !prepared {
				delete(im.Facts, "layout")
			}
			part := &im.Table.Parts[len(im.Table.Parts)-1]
			part.End = part.Start + (96<<20)/512 - 1
			im.Size = part.Offset() + part.Size() + 34*512
			im.Table.Size = im.Size
			src, e := os.OpenFile(im.Path, os.O_RDWR, 0)
			if e != nil {
				t.Fatal(e)
			}
			defer src.Close()
			if e = src.Truncate(part.Offset()); e != nil {
				t.Fatal(e)
			}
			if e = src.Truncate(im.Size); e != nil {
				t.Fatal(e)
			}
			if _, e = fat32.Create(file.New(src, false), part.Size(), part.Offset(), 512, AutoAPK, true); e != nil {
				t.Fatal(e)
			}
			im.SHA256, e = firmware.Hash(t.Context(), src, im.Size, nil)
			if e != nil {
				t.Fatal(e)
			}
			names := []string{".andr36oid/firstrun/settings.yml", "Example.apk", "Example.yml", "Example2.yml"}
			appsFixture(t, im, names, "")
			if e = firmware.CheckApps(t.Context(), im, nil); e != nil {
				t.Fatal(e)
			}
			p, e := Build(im, card, card.Table.Size, "install", "Panels/Panel4", prepared, 0)
			if e != nil {
				t.Fatal(e)
			}
			if p.Prepared != prepared {
				t.Fatalf("prepared=%v", p.Prepared)
			}
			good := im.AppsPath
			im.AppsPath = ""
			if e = Execute(t.Context(), dst, im, p, boot, t.TempDir(), nil); e == nil {
				t.Fatal("missing ZIP was accepted")
			}
			im.AppsPath = good
			cancelled, cancel := context.WithCancel(t.Context())
			cancel()
			if e = firmware.CheckApps(cancelled, im, nil); !errors.Is(e, context.Canceled) {
				t.Fatalf("cancel returned %v", e)
			}
			appsFixture(t, im, names, "tamper")
			var wrote bool
			if e = Execute(t.Context(), dst, im, p, boot, t.TempDir(), func(pr Progress) { wrote = wrote || pr.Writing() }); e == nil || wrote {
				t.Fatalf("tamper before write: %v wrote=%v", e, wrote)
			}
			im.AppsPath = good
			if e = Execute(t.Context(), dst, im, p, boot, t.TempDir(), nil); e != nil {
				t.Fatal(e)
			}
			tab, e := layout.Read(dst, p.Size)
			if e != nil {
				t.Fatal(e)
			}
			out, ok := tab.Find(AutoAPK)
			if !ok || out.Size() < part.Size() {
				t.Fatal("missing AUTOAPK")
			}
			fs, e := fat32.Read(file.New(dst, true), out.Size(), out.Offset(), 512)
			if e != nil {
				t.Fatal(e)
			}
			for _, n := range append(names, appsJSON) {
				b, e := firmware.ReadFile(fs, "/"+n, 9<<20)
				if e != nil || len(b) == 0 {
					t.Fatalf("read %s: %v", n, e)
				}
				if n == "Example.apk" && Digest(b) != Digest(bytes.Repeat([]byte("abcd"), (2<<20)+1)) {
					t.Fatal("wrong APK")
				}
			}
		})
	}
}

func TestAppsUpdatePreservesCard(t *testing.T) {
	im, card, dst, boot := sample(t)
	im.Facts = map[string]string{"autoapk": "zip", "apps_build": appsBuild, "apps_set_sha256": Digest([]byte("set"))}
	// Updates do not install bundled apps and must not require a separate ZIP.
	p, e := Build(im, card, card.Table.Size, "update", "Panels/Panel4", false, 0)
	if e != nil {
		t.Fatal(e)
	}
	for _, w := range p.Writes {
		if w.Apps {
			t.Fatal("update would copy apps over userdata")
		}
	}
	if e = Execute(t.Context(), dst, im, p, boot, t.TempDir(), nil); e != nil {
		t.Fatal(e)
	}
}

// Reading back file contents alone misses invalid aliases, parent links and
// stale free space. Check the same mkfs.fat format used by the image builder.
func TestAppsFATMetadata(t *testing.T) {
	tool := func(name string) string {
		for _, path := range []string{name, "/usr/sbin/" + name, "/sbin/" + name} {
			if p, err := exec.LookPath(path); err == nil {
				return p
			}
		}
		t.Skipf("no %s on this host", name)
		return ""
	}
	mkfs, fsck := tool("mkfs.fat"), tool("fsck.fat")
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.fat")
	if b, err := exec.Command(mkfs, "-F", "32", "-n", AutoAPK, "-C", path, "98304").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	// Like the real 2 GiB image, leave 16 padding sectors after the FAT.
	const partSize = (96 << 20) + 16*512
	if err := os.Truncate(path, partSize); err != nil {
		t.Fatal(err)
	}
	src, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	im := &firmware.Image{Facts: map[string]string{}, Table: layout.Table{GPT: true, Parts: []layout.Partition{{Name: AutoAPK, End: partSize/512 - 1}}}}
	appsFixture(t, im, []string{".andr36oid/firstrun/settings.yml", "examplemusic/song.mp3"}, "")
	out, err := firmware.PrepareApps(t.Context(), im, src, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if b, err := exec.Command(fsck, "-n", out.Name()).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
}
