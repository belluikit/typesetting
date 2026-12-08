// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package fontscan

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/belluikit/typesetting/font"
	tu "github.com/belluikit/typesetting/testutils"
	td "github.com/go-text/typesetting-utils/opentype"
)

// A face fontscan loads for Google's Noto Color Emoji, the emoji font of
// Linux and Android, keeps its CBDT bitmaps on disk instead of the whole
// 10.8 MB file on the heap, and still draws an emoji (#7,
// belluikit/bellui#1802).
func TestLoadFromDiskKeepsCBDTOnDisk(t *testing.T) {
	data, err := td.Files.ReadFile("bitmap/NotoColorEmoji.ttf")
	tu.AssertNoErr(t, err)
	// Not t.TempDir: the face keeps the file open until a finalizer closes
	// it, and Windows refuses to delete an open file.
	dir, err := os.MkdirTemp("", "lazycbdt")
	tu.AssertNoErr(t, err)
	t.Cleanup(func() { removeOnceClosed(dir) })
	path := filepath.Join(dir, "NotoColorEmoji.ttf")
	tu.AssertNoErr(t, os.WriteFile(path, data, 0o600))
	data = nil
	fp := Footprint{Location: Location{File: path}}

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	face, err := fp.loadFromDisk()
	tu.AssertNoErr(t, err)
	runtime.GC()
	runtime.ReadMemStats(&after)
	kept := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("heap kept by the face: %.2f MB", float64(kept)/(1<<20))
	tu.Assert(t, kept < 2<<20)

	gid, ok := face.Cmap.Lookup(0x1F600) // 😀
	tu.Assert(t, ok)
	bm, ok := face.GlyphData(gid).(font.GlyphBitmap)
	tu.Assert(t, ok && bm.Format == font.PNG && bm.Width > 0)
	runtime.KeepAlive(face)
}

// removeOnceClosed removes dir once the files in it are closed: after a
// collection, the finalizer of a face's file closes it. It gives up after a
// second, leaving the directory to the system's temp cleanup.
func removeOnceClosed(dir string) {
	for range 50 {
		runtime.GC()
		if os.RemoveAll(dir) == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}
