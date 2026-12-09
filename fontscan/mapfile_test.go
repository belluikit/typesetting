// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package fontscan

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/belluikit/typesetting/font"
	ot "github.com/belluikit/typesetting/font/opentype"
	tu "github.com/belluikit/typesetting/testutils"
	td "github.com/go-text/typesetting-utils/opentype"
)

// writeTestFont copies the test font at name to a new file and returns its
// path. Not t.TempDir: a face may keep the file open until a finalizer
// closes it, and Windows refuses to delete an open file.
func writeTestFont(t *testing.T, name string) string {
	t.Helper()
	data, err := td.Files.ReadFile(name)
	tu.AssertNoErr(t, err)
	dir, err := os.MkdirTemp("", "mapfile")
	tu.AssertNoErr(t, err)
	t.Cleanup(func() { removeOnceClosed(dir) })
	path := filepath.Join(dir, filepath.Base(name))
	tu.AssertNoErr(t, os.WriteFile(path, data, 0o600))
	return path
}

// A face fontscan loads keeps its tables as slices of the mapped file rather
// than copies (#22). Noto Sans CJK JP's variable font is mostly a 30 MB
// 'CFF2' table: its face kept 34.1 MB, and keeps 5.8 MB of parsed tables.
func TestLoadFromDiskMapsTables(t *testing.T) {
	if !tu.MapsFiles {
		t.Skip("font files are not mapped on this platform")
	}
	path := writeTestFont(t, "common/NotoSansCJKjp-VF.otf")
	face, kept, err := heapKeptByFace(t, path)
	tu.AssertNoErr(t, err)
	tu.Assert(t, kept < 8<<20)

	gid, ok := face.Cmap.Lookup('語')
	tu.Assert(t, ok)
	outline, ok := face.GlyphData(gid).(font.GlyphOutline)
	tu.Assert(t, ok && len(outline.Segments) > 0)
	runtime.KeepAlive(face)
}

// The system CJK font of macOS, where it exists: Hiragino Sans W3 kept
// 8.4 MB, 6.4 MB of it its 'CFF ' table (#22, belluikit/bellui#1804).
func TestLoadFromDiskHiraginoSans(t *testing.T) {
	face, kept, err := heapKeptByFace(t, "/System/Library/Fonts/ヒラギノ角ゴシック W3.ttc")
	if err != nil {
		t.Skipf("no Hiragino Sans here: %s", err)
	}
	if tu.MapsFiles {
		tu.Assert(t, kept < 3<<20)
	}
	gid, ok := face.Cmap.Lookup('語')
	tu.Assert(t, ok)
	outline, ok := face.GlyphData(gid).(font.GlyphOutline)
	tu.Assert(t, ok && len(outline.Segments) > 0)
	runtime.KeepAlive(face)
}

// openFiles returns the number of files the process has open, or -1 where
// that can not be listed.
func openFiles() int {
	entries, err := os.ReadDir("/dev/fd")
	if err != nil {
		return -1
	}
	return len(entries)
}

// A face that reads glyph data after loading, a colour font's, reads it from
// the mapping where files are mapped, and so keeps no file open (#22). Its
// file was open for as long as the FontMap kept the face.
func TestLoadFromDiskKeepsNoFileOpen(t *testing.T) {
	if !tu.MapsFiles {
		t.Skip("font files are not mapped on this platform")
	}
	path := writeTestFont(t, "color/NotoColorEmoji-Regular.ttf")
	before := openFiles()
	if before < 0 {
		t.Skip("open files can not be listed here")
	}
	fp := Footprint{Location: Location{File: path}}
	face, err := fp.loadFromDisk()
	tu.AssertNoErr(t, err)
	tu.Assert(t, face.Font.RetainsResource())
	tu.Assert(t, openFiles() == before)
	assertDrawsColour(t, face, 0x1F600) // 😀
	runtime.KeepAlive(face)
}

// A file is mapped once, and mapped again when it changed on disk. The old
// mapping stays readable: a face may still read it.
func TestMapFile(t *testing.T) {
	if !tu.MapsFiles {
		t.Skip("font files are not mapped on this platform")
	}
	path := writeTestFont(t, "common/Roboto-BoldItalic.ttf")
	first, err := mapFile(path)
	tu.AssertNoErr(t, err)
	again, err := mapFile(path)
	tu.AssertNoErr(t, err)
	tu.Assert(t, &first[0] == &again[0])
	want := bytes.Clone(first)

	// replace the file as an installer does: write a new one, rename it over
	replacement, err := td.Files.ReadFile("common/DejaVuSans.ttf")
	tu.AssertNoErr(t, err)
	tu.AssertNoErr(t, os.WriteFile(path+".new", replacement, 0o600))
	tu.AssertNoErr(t, os.Rename(path+".new", path))

	second, err := mapFile(path)
	tu.AssertNoErr(t, err)
	tu.Assert(t, bytes.Equal(second, replacement))
	tu.Assert(t, bytes.Equal(first, want))

	lds, err := ot.NewLoaders(ot.NewSlicedResource(first))
	tu.AssertNoErr(t, err)
	_, err = font.NewFont(lds[0])
	tu.AssertNoErr(t, err)
}
