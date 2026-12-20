package catalog

import (
	"bytes"
	"github.com/andr36oid/andr36oid-sdflasher/internal/firmware"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAppsFromSameRelease(t *testing.T) {
	const stem = "andr36oid-20261220-1423-rk3326"
	apps := Asset{Name: stem + "-apps.zip", Digest: "sha256:example"}
	for _, ext := range []string{".img", ".img.xz", ".img.zip", ".img.gz"} {
		image := Asset{Name: stem + ext}
		got := usable([]release{
			{Tag: "old", Published: time.Now(), Assets: []Asset{image, {Name: "another-apps.zip"}}},
			{Tag: "new", Published: time.Now(), Assets: []Asset{apps, image}},
		})
		if len(got) != 2 || got[0].Apps != nil || got[1].Apps == nil || *got[1].Apps != apps {
			t.Fatalf("%s: wrong matching: %+v", ext, got)
		}
	}
}

func TestAppsDownloadFollowsBoot(t *testing.T) {
	data := []byte("apps ZIP")
	image := testAsset([]byte("image"))
	a := testAsset(data)
	a.Name = strings.TrimSuffix(a.Name, ".img.xz") + "-apps.zip"
	a.URL = strings.TrimSuffix(a.URL, ".img.xz") + "-apps.zip"
	image.Apps = &a
	im := &firmware.Image{Facts: map[string]string{}}
	calls := 0
	withTransport(t, funcTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != a.URL {
			t.Errorf("unexpected asset %s", r.URL)
		}
		return response(r, 200, nil, bytes.NewReader(data)), nil
	}))
	for _, mode := range []string{"", "image"} {
		im.Facts["autoapk"] = mode
		if p, e := DownloadApps(t.Context(), im, image, t.TempDir(), nil); e != nil || p != "" || calls != 0 {
			t.Fatal("downloaded apps for all-in-one image", p, e)
		}
	}
	im.Facts["autoapk"] = "zip"
	if _, e := DownloadApps(t.Context(), im, Asset{}, t.TempDir(), nil); e == nil {
		t.Fatal("missing ZIP")
	}
	original := a.URL
	a.URL = strings.Replace(original, "/v1/", "/v2/", 1)
	if _, e := DownloadApps(t.Context(), im, image, t.TempDir(), nil); e == nil || calls != 0 {
		t.Fatal("wrong tag")
	}
	a.URL = original
	dir := t.TempDir()
	p, e := DownloadApps(t.Context(), im, image, dir, nil)
	if e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(p)
	if e != nil || !bytes.Equal(b, data) || calls != 1 {
		t.Fatal("apps download", e)
	}
	a.Digest = image.Digest
	if _, e = DownloadApps(t.Context(), im, image, dir, nil); e == nil {
		t.Fatal("accepted wrong release digest")
	}
}
