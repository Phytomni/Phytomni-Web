package log

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestReinitClosesPreviousFiles(t *testing.T) {
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "one.log"), filepath.Join(dir, "two.log")}
	configureLog(t, paths...)
	Logger().Info("open both files")
	Flush()

	checkOpen := func(want int) {
		t.Helper()
		fds, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join("/proc/self/fd", fd.Name()))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			if slices.Contains(paths, target) {
				count++
			}
		}
		if count != want {
			t.Fatalf("open log descriptors = %d, want %d", count, want)
		}
	}
	checkOpen(2)
	if err := InitFromViper(); err != nil {
		t.Fatal(err)
	}
	checkOpen(0)
}
