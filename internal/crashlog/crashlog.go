// Package crashlog keeps diagnostics available even for a Windows GUI executable
// with no stderr. It has no dependency on the graphical or text interfaces.
package crashlog

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
)

const Name = "andr36oid-sdflasher-crash.txt"

var path string

// Start sends standard (including Fyne) logs and unhandled runtime crashes to a
// file beside the executable, or to the temporary directory if that is read-only.
// Keep the log handle open for log.Print; SetCrashOutput retains its own handle.
func Start() error {
	exe, _ := os.Executable()
	return start(filepath.Dir(exe), os.TempDir())
}

func start(exeDir, tempDir string) error {
	var last error
	for _, dir := range []string{exeDir, tempDir} {
		p := filepath.Join(dir, Name)
		f, e := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if e != nil {
			last = e
			continue
		}
		if e = debug.SetCrashOutput(f, debug.CrashOptions{}); e != nil {
			f.Close()
			last = e
			continue
		}
		path = p
		log.SetOutput(f)
		return nil
	}
	return fmt.Errorf("could not open the crash file: %w", last)
}

func Path() string { return path }
