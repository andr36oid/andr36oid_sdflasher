package firmware

import (
	"bytes"
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andr36oid/andr36oid-sdflasher/internal/dtbconv"
	"github.com/andr36oid/andr36oid-sdflasher/internal/layout"
	"github.com/diskfs/go-diskfs/backend/file"
	"github.com/diskfs/go-diskfs/filesystem/fat32"
)

func TestIdentifyReadOnly(t *testing.T) {
	dir := t.TempDir()
	im := fakeImage(t, dir)
	input := filepath.Join(dir, "own.dtb")
	original := dtbconv.EmbeddedBases().EE
	if e := os.WriteFile(input, original, 0600); e != nil {
		t.Fatal(e)
	}
	imageBefore, e := os.ReadFile(im.Path)
	if e != nil {
		t.Fatal(e)
	}
	hash := sha256.Sum256(imageBefore)
	entries, _ := os.ReadDir(dir)
	for _, image := range []*Image{nil, im} {
		id, e := IdentifyCustom(image, input)
		if e != nil {
			t.Fatal(e)
		}
		if image == nil {
			if !strings.Contains(id.Report(), "Choose a release") {
				t.Fatal("missing release guidance")
			}
		} else if len(id.Matches) != 1 || id.Matches[0].Kind != "exact" || id.Matches[0].ID != "Experimental/EE-G80-Panel8" {
			t.Fatalf("matches %+v", id.Matches)
		}
	}
	after, _ := os.ReadFile(input)
	if !bytes.Equal(after, original) {
		t.Fatal("input changed")
	}
	imageAfter, _ := os.ReadFile(im.Path)
	if sha256.Sum256(imageAfter) != hash {
		t.Fatal("image changed")
	}
	newEntries, _ := os.ReadDir(dir)
	if len(newEntries) != len(entries) {
		t.Fatal("identification created files")
	}
}

func TestConversionFindsNonBaseProfile(t *testing.T) {
	dir := t.TempDir()
	im := fakeImage(t, dir)
	stock, e := os.ReadFile("../dtbconv/testdata/kinhank-k36-emuelec.dtb")
	if e != nil {
		t.Fatal(e)
	}
	kernel, e := os.ReadFile("../dtbconv/testdata/andr36oid-k36-panel1.dtb")
	if e != nil {
		t.Fatal(e)
	}
	f, e := os.OpenFile(im.Path, os.O_RDWR, 0)
	if e != nil {
		t.Fatal(e)
	}
	p, _ := im.Table.Find("BOOT")
	fs, e := fat32.Read(file.New(f, false), p.Size(), p.Offset(), 512)
	if e != nil {
		t.Fatal(e)
	}
	id := "Experimental/K36"
	if e = fs.Mkdir(id); e != nil {
		t.Fatal(e)
	}
	name := id + "/rk3326-r36s-android.dtb"
	w, e := fs.OpenFile(name, os.O_CREATE|os.O_RDWR)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = w.Write(kernel); e != nil {
		t.Fatal(e)
	}
	w.Close()
	f.Close()
	im.Profiles = append(im.Profiles, Profile{ID: id, Name: "K36 — Panel 1", Kernel: name, BootFiles: im.Profiles[1].BootFiles})
	custom := filepath.Join(dir, "stock.dtb")
	os.WriteFile(custom, stock, 0600)
	c, e := ConvertCustom(im, custom)
	if e != nil {
		t.Fatal(e)
	}
	if len(c.Matches) == 0 || c.Matches[0].ID != id {
		t.Fatalf("did not scan all profiles: %+v", c.Matches)
	}
	if !strings.Contains(c.Report(), "K36 — Panel 1") || !strings.Contains(c.Report(), "hardware match") {
		t.Fatal("report lacks comparison")
	}
	// Selecting the suggestion must use the shipped kernel and boot files.
	out, e := PrepareBoot(im, id, false, false, "", dir)
	if e != nil {
		t.Fatal(e)
	}
	boot, e := os.Open(out)
	if e != nil {
		t.Fatal(e)
	}
	defer boot.Close()
	st, _ := boot.Stat()
	ready, e := fat32.Read(file.New(boot, true), st.Size(), 0, 512)
	if e != nil {
		t.Fatal(e)
	}
	got, e := ReadFile(ready, "rk3326-r36s-android.dtb", 4<<20)
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(got, kernel) {
		t.Fatal("suggested profile was converted instead")
	}
}

// Run against a local release without copying the large image into the repo.
func TestIdentifyReleaseProfiles(t *testing.T) {
	image := os.Getenv("DTB_IDENTIFY_IMAGE")
	if image == "" {
		t.Skip("set DTB_IDENTIFY_IMAGE to a release .img")
	}
	f, e := os.Open(image)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	st, _ := f.Stat()
	table, e := layout.Read(f, st.Size())
	if e != nil {
		t.Fatal(e)
	}
	fs, e := OpenBoot(f, table, true)
	if e != nil {
		t.Fatal(e)
	}
	profiles, e := Profiles(fs)
	if e != nil {
		t.Fatal(e)
	}
	im := &Image{Path: image, Table: table, Profiles: profiles}
	for _, p := range profiles {
		t.Run(p.ID, func(t *testing.T) {
			input, e := ReadFile(fs, p.Kernel, 4<<20)
			if e != nil {
				t.Fatal(e)
			}
			id, _, e := identifyWith(fs, im, input)
			if e != nil {
				t.Fatal(e)
			}
			found := false
			for _, m := range id.Matches {
				if m.ID == p.ID && m.Kind == "exact" && m.Score == 100 {
					found = true
				}
			}
			if !found {
				t.Fatalf("profile cannot identify itself: %+v", id.Matches)
			}
		})
	}
	t.Logf("%d release profiles", len(profiles))
}

func TestNoMatchStillConverts(t *testing.T) {
	dir := t.TempDir()
	im := fakeImage(t, dir)
	input := arkosLike(t, dtbconv.EmbeddedBases().EE)
	tr, e := dtbconv.Parse(input)
	if e != nil {
		t.Fatal(e)
	}
	panel := tr.Node("/dsi@ff450000/panel@0")
	init, _ := panel.Get("panel-init-sequence")
	changed := append([]byte(nil), init...)
	changed[len(changed)-1] ^= 0x80
	panel.Set("panel-init-sequence", changed)
	custom := filepath.Join(dir, "different-panel.dtb")
	if e := os.WriteFile(custom, tr.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	c, e := ConvertCustom(im, custom)
	if e != nil {
		t.Fatal(e)
	}
	if len(c.Matches) != 0 || len(c.Kernel) == 0 || len(c.UBoot) == 0 || !strings.Contains(c.Report(), "No matching profile") {
		t.Fatalf("no-match conversion %+v", c)
	}
}

func TestAlreadyAndroidCanChooseItsProfile(t *testing.T) {
	dir := t.TempDir()
	im := fakeImage(t, dir)
	custom := filepath.Join(dir, "android.dtb")
	if e := os.WriteFile(custom, dtbconv.EmbeddedBases().EE, 0600); e != nil {
		t.Fatal(e)
	}
	c, e := ConvertCustom(im, custom)
	if e != nil {
		t.Fatal(e)
	}
	if len(c.Matches) != 1 || c.Matches[0].Kind != "exact" || c.Refusal == "" || len(c.Kernel) != 0 || c.Profile != "Experimental/EE-G80-Panel8" {
		t.Fatalf("preview %+v", c)
	}
	if !strings.Contains(c.Report(), "Conversion unavailable") {
		t.Fatal("missing refusal in report")
	}
	// Requesting an actual conversion must retain the original refusal.
	if _, e = PrepareBoot(im, c.Profile, false, false, custom, dir, BootOptions{ConvertDTB: true}); e == nil || !dtbconv.IsRefusal(e) {
		t.Fatalf("converted an Android DTB: %v", e)
	}
}
