// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

//go:build !unix || tinygo

package testutils

import "testing"

// MapsFiles reports whether [MapReadOnly] maps files on this platform, as
// fontscan maps font files there.
const MapsFiles = false

// MapReadOnly skips the test: files are not mapped on this platform.
func MapReadOnly(t testing.TB, data []byte) []byte {
	t.Helper()
	t.Skip("font files are not mapped on this platform")
	return nil
}
