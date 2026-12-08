// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package fontscan

import (
	"runtime"
	"testing"

	"github.com/belluikit/typesetting/font"
	tu "github.com/belluikit/typesetting/testutils"
)

// A face fontscan loads for Apple Color Emoji keeps a few megabytes on the
// heap rather than its 182 MB 'sbix' table, and still draws an emoji newer
// than most bundled emoji fonts (#7, belluikit/bellui#1802).
func TestLoadFromDiskKeepsSbixOnDisk(t *testing.T) {
	const path = "/System/Library/Fonts/Apple Color Emoji.ttc"
	fp := Footprint{Location: Location{File: path}}

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	face, err := fp.loadFromDisk()
	if err != nil {
		t.Skipf("no Apple Color Emoji here: %s", err)
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	kept := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("heap kept by the face: %.1f MB", float64(kept)/(1<<20))
	tu.Assert(t, kept < 15<<20)

	gid, ok := face.Cmap.Lookup(0x1FAE0) // 🫠, Unicode 14
	tu.Assert(t, ok)
	bm, ok := face.GlyphData(gid).(font.GlyphBitmap)
	tu.Assert(t, ok && bm.Format == font.PNG && bm.Width > 0)
	runtime.KeepAlive(face)
}
