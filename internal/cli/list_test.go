package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/andr36oid/andr36oid-sdflasher/internal/platform"
)

func TestListDiskWarnings(t *testing.T) {
	const msg = "Disk 2 could not be read: ไม่สามารถอ่านการ์ดได้"
	var out, diagnostics bytes.Buffer
	rc := printDrives(&out, &diagnostics, nil, []string{msg}, nil)
	if rc != 1 || out.Len() != 0 || !strings.Contains(diagnostics.String(), msg) {
		t.Fatal(rc, out.String(), diagnostics.String())
	}
	diagnostics.Reset()
	rc = printDrives(&out, &diagnostics, []platform.Drive{{Path: "card", Name: "reader"}}, []string{msg}, nil)
	if rc != 0 || !strings.Contains(out.String(), "reader") || strings.Contains(out.String(), msg) || !strings.Contains(diagnostics.String(), msg) {
		t.Fatal(rc, out.String(), diagnostics.String())
	}
}
