// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

//go:build !unix || tinygo

package fontscan

import "errors"

// mapFile does not map files here: faces read their file instead (#22). On
// Windows a mapped file can not be deleted or replaced, which would block
// installing a new version of a font the process has used.
func mapFile(string) ([]byte, error) {
	return nil, errors.New("font files are not mapped on this platform")
}
