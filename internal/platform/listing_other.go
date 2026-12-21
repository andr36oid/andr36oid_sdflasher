//go:build !windows

package platform

// ListWithWarnings also returns non-fatal per-disk diagnostics on Windows.
func ListWithWarnings(all bool) ([]Drive, []string, error) {
	drives, err := list(all)
	return drives, nil, err
}
