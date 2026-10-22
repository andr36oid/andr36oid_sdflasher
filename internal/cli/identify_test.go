package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIdentify(t *testing.T) {
	fixture := "../dtbconv/testdata/kinhank-k36-emuelec.dtb"
	for _, tc := range []struct {
		name string
		args []string
		want string
		fail bool
	}{
		{"describe", []string{fixture}, "Stock EmuELEC", false},
		{"mainline", []string{"../dtbconv/testdata/rocknix-r36s.dtb"}, "mainline Linux kernel", false},
		{"usage", nil, "", true},
		{"missing file", []string{"missing.dtb"}, "", true},
		{"missing image", []string{fixture, "--image", "missing.img"}, "", true},
		{"bad option", []string{fixture, "--write"}, "", true},
		{"extra argument", []string{fixture, "extra"}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			err := Identify(tc.args, &out, &errOut)
			if (err != nil) != tc.fail {
				t.Fatalf("error %v", err)
			}
			if !strings.Contains(out.String(), tc.want) {
				t.Fatal(out.String())
			}
		})
	}
}

func TestIdentifyInvalidFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bad.dtb")
	os.WriteFile(file, []byte("not a dtb"), 0600)
	var out bytes.Buffer
	if err := Identify([]string{file}, &out, &out); err == nil {
		t.Fatal("invalid DTB accepted")
	}
}
