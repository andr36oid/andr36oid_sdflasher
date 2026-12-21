package firmware

import (
	"strings"
	"testing"
)

func TestAppsPins(t *testing.T) {
	const base = "format=2\n"
	build := "apps_build=eng.kenny.20261220.151833\n"
	set := "apps_set_sha256=" + strings.Repeat("a", 64) + "\n"
	zip := "autoapk=zip\nmin_installer_format=4\n"
	old := strings.Replace(zip, "format=4", "format=3", 1) // an image the updaters before the apps zip take too
	for _, s := range []string{"", "autoapk=image\n", zip + build + set, old + build + set} {
		if e := checkAppsPins([]byte(base + s)); e != nil {
			t.Errorf("%q: %v", s, e)
		}
	}
	for _, s := range []string{"autoapk=other\n", zip, build + set, "autoapk=image\n" + build + set, zip + build, zip + set, zip + build + set + build, zip + build + set + "autoapk=image\n", zip + build + strings.TrimSpace(set), zip + build + strings.Replace(set, "=", "= ", 1), zip + build + strings.Replace(set, "aa", "AB", 1), zip + build + strings.Replace(set, "aa", "0", 1)} {
		if checkAppsPins([]byte(base+s)) == nil {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestAppsBootSelection(t *testing.T) {
	for _, mode := range []string{"", "image", "zip", "other"} {
		t.Run(mode, func(t *testing.T) {
			info := strings.Replace(testBuildInfo, "format=1\r\n", "format=2\n", 1)
			if mode != "" {
				info += "autoapk=" + mode + "\n"
			}
			if mode == "zip" {
				info += "min_installer_format=4\napps_build=eng.kenny.20261018.0100\napps_set_sha256=" + strings.Repeat("a", 64) + "\n"
			}
			f, table := bootOnlyImage(t, map[string]string{BuildInfoV2File: info})
			boot, e := OpenBoot(f, table, true)
			if e != nil {
				t.Fatal(e)
			}
			props, e := releaseFacts(boot)
			if mode == "other" {
				if e == nil || !strings.Contains(e.Error(), "Unknown AUTOAPK") {
					t.Fatal(e)
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			facts, _ := ParseBuildInfo(props)
			im := Image{Facts: facts}
			if im.NeedsApps() != (mode == "zip") {
				t.Fatal("wrong selection", facts)
			}
		})
	}
}
