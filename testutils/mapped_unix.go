// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

//go:build unix && !tinygo

package testutils

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// MapsFiles reports whether [MapReadOnly] maps files on this platform, as
// fontscan maps font files there.
const MapsFiles = true

// MapReadOnly writes data to a file and returns the file mapped read-only, as
// fontscan maps font files. Writing into the result stops the process
// (SIGBUS or SIGSEGV), so a test reading a font from it also checks that
// nothing writes into the font's tables. The mapping is removed when the test
// ends.
func MapReadOnly(t testing.TB, data []byte) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "font")
	AssertNoErr(t, os.WriteFile(path, data, 0o600))
	file, err := os.Open(path)
	AssertNoErr(t, err)
	defer file.Close()
	mapped, err := syscall.Mmap(int(file.Fd()), 0, len(data), syscall.PROT_READ, syscall.MAP_SHARED)
	AssertNoErr(t, err)
	t.Cleanup(func() { syscall.Munmap(mapped) })
	return mapped
}
