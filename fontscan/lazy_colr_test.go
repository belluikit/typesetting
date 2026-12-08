// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package fontscan

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/belluikit/typesetting/font"
	"github.com/belluikit/typesetting/font/opentype/tables"
	tu "github.com/belluikit/typesetting/testutils"
	td "github.com/go-text/typesetting-utils/opentype"
)

// heapKeptByFace loads the face at path through fontscan and returns it with
// the bytes it keeps on the heap after a collection.
func heapKeptByFace(t *testing.T, path string) (*font.Face, int64, error) {
	t.Helper()
	fp := Footprint{Location: Location{File: path}}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	face, err := fp.loadFromDisk()
	if err != nil {
		return nil, 0, err
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	kept := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("heap kept by the face: %.2f MB", float64(kept)/(1<<20))
	return face, kept, nil
}

// assertDrawsColour checks that face draws r from 'COLR' paints, down to a
// layer's outline.
func assertDrawsColour(t *testing.T, face *font.Face, r rune) {
	t.Helper()
	gid, ok := face.Cmap.Lookup(r)
	tu.Assert(t, ok)
	glyph, ok := face.GlyphData(gid).(font.GlyphColor)
	tu.AssertC(t, ok, "not a colour glyph")
	layers, ok := glyph.Paint.(tables.PaintColrLayers)
	tu.AssertC(t, ok, "not a PaintColrLayers")
	resolved, err := face.COLR.LayerList.Resolve(layers)
	tu.AssertNoErr(t, err)
	tu.Assert(t, len(resolved) == int(layers.NumLayers) && len(resolved) > 0)
	for _, layer := range resolved {
		if pg, ok := layer.(tables.PaintGlyph); ok {
			outline, ok := face.GlyphDataOutline(font.GID(pg.GlyphID))
			tu.Assert(t, ok && len(outline.Segments) > 0)
			return
		}
	}
	t.Fatal("no PaintGlyph layer")
}

// A face fontscan loads for the COLRv1 build of Noto Color Emoji keeps its
// paints as the table's bytes rather than as a parsed graph four times their
// size, and its outlines on disk, and still draws an emoji (#9).
//
// This build also has a 19.4 MB 'SVG ' table, which a face still keeps whole
// (#10), so it is left out of the bound: the rest kept 20.2 MB.
func TestLoadFromDiskKeepsCOLRPaintsAsBytes(t *testing.T) {
	data, err := td.Files.ReadFile("color/NotoColorEmoji-Regular.ttf")
	tu.AssertNoErr(t, err)
	// Not t.TempDir: a face may keep the file open until a finalizer closes
	// it, and Windows refuses to delete an open file.
	dir, err := os.MkdirTemp("", "lazycolr")
	tu.AssertNoErr(t, err)
	t.Cleanup(func() { removeOnceClosed(dir) })
	path := filepath.Join(dir, "NotoColorEmoji-Regular.ttf")
	tu.AssertNoErr(t, os.WriteFile(path, data, 0o600))
	data = nil

	const svgTable = 19455183
	face, kept, err := heapKeptByFace(t, path)
	tu.AssertNoErr(t, err)
	t.Logf("without the 'SVG ' table: %.2f MB", float64(kept-svgTable)/(1<<20))
	tu.Assert(t, kept-svgTable < 4<<20)
	assertDrawsColour(t, face, 0x1F600) // 😀
	runtime.KeepAlive(face)
}

// The same for Windows 11's emoji font, Segoe UI Emoji, where it exists: a
// COLRv1 font of 12.9 MB whose face kept 51 MB (#9). SEGOE_UI_EMOJI names a
// copy of the file elsewhere.
func TestLoadFromDiskSegoeUIEmoji(t *testing.T) {
	path := os.Getenv("SEGOE_UI_EMOJI")
	if path == "" {
		path = filepath.Join(os.Getenv("WINDIR"), "Fonts", "seguiemj.ttf")
	}
	face, kept, err := heapKeptByFace(t, path)
	if err != nil {
		t.Skipf("no Segoe UI Emoji here: %s", err)
	}
	tu.Assert(t, kept < 10<<20)
	assertDrawsColour(t, face, 0x1F600) // 😀
	runtime.KeepAlive(face)
}
