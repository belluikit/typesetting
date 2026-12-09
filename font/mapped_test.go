// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package font

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"testing"
	"unsafe"

	ot "github.com/belluikit/typesetting/font/opentype"
	tu "github.com/belluikit/typesetting/testutils"
	td "github.com/go-text/typesetting-utils/opentype"
)

// mappedDigestGlyphs is the most glyphs digestGlyphData reads in a face. The
// largest test fonts have 65,535 glyphs in each of 10 faces, which would take
// minutes; a larger face is read at an even stride, from its first glyph to
// its last.
const mappedDigestGlyphs = 4096

// digestGlyphData hashes, for the glyphs of face (see mappedDigestGlyphs),
// what digestGlyphs hashes and the glyph's data: its SVG document or bitmap
// image, or its paint.
func digestGlyphData(face *Face) string {
	h := sha256.New()
	step := max(1, face.nGlyphs/mappedDigestGlyphs)
	for g := 0; g < face.nGlyphs; g += step {
		gid := GID(g)
		if g+step >= face.nGlyphs {
			gid = GID(face.nGlyphs - 1)
		}
		digestGlyph(h, face, gid)
		switch data := face.GlyphData(gid).(type) {
		case GlyphOutline:
			// hashed by digestGlyph
		case GlyphSVG:
			fmt.Fprintf(h, "svg %x %v\n", sha256.Sum256(data.Source), data.Outline.Segments)
		case GlyphBitmap:
			fmt.Fprintf(h, "bitmap %x %d %d %d", sha256.Sum256(data.Data), data.Format, data.Width, data.Height)
			if data.Outline != nil {
				fmt.Fprintf(h, " %v", data.Outline.Segments)
			}
			fmt.Fprintln(h)
		case GlyphColor:
			fmt.Fprintf(h, "colour %#v\n", data.Paint)
		case nil:
			fmt.Fprintln(h, "none")
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)[:8])
}

// Every face of every test font, read from a read-only mapping of its file
// as fontscan reads it, gives for its glyphs (see digestGlyphData) what it
// gives when its tables are copied, through both constructors (#22).
// Writing into a table of the mapping would stop the test binary, so this
// also checks that loading a font and reading its glyphs write into none of
// its tables.
func TestMappedFontsMatchCopied(t *testing.T) {
	var faces, cffAliased int
	err := fs.WalkDir(td.Files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := td.Files.ReadFile(path)
		if err != nil {
			return err
		}
		copiedLds, err := ot.NewLoaders(bytes.NewReader(raw))
		if err != nil {
			return nil // not a font
		}
		mapped := tu.MapReadOnly(t, raw)
		mappedLds, err := ot.NewLoaders(ot.NewSlicedResource(mapped))
		tu.AssertNoErr(t, err)
		tu.AssertC(t, len(mappedLds) == len(copiedLds), path)

		for i := range copiedLds {
			for _, load := range []struct {
				name string
				fn   func(*ot.Loader) (*Font, error)
			}{{"NewFont", NewFont}, {"NewFontLazy", NewFontLazy}} {
				context := fmt.Sprintf("%s face %d, %s", path, i, load.name)
				copied, err := load.fn(copiedLds[i])
				fromMapping, err2 := load.fn(mappedLds[i])
				tu.AssertC(t, (err == nil) == (err2 == nil), context)
				if err != nil {
					continue
				}
				faces++
				want, got := digestGlyphData(NewFace(copied)), digestGlyphData(NewFace(fromMapping))
				if got != want {
					t.Errorf("%s: %s from the mapping, %s copied", context, got, want)
				}
				// that the mapped face really reads the mapping: its charstrings
				// are slices of it, where it has a 'CFF ' table
				if cff := fromMapping.cff; cff != nil && len(cff.Charstrings[0]) != 0 {
					p := uintptr(unsafe.Pointer(&cff.Charstrings[0][0]))
					start := uintptr(unsafe.Pointer(&mapped[0]))
					tu.AssertC(t, start <= p && p < start+uintptr(len(mapped)), context)
					cffAliased++
				}
			}
		}
		return nil
	})
	tu.AssertNoErr(t, err)
	t.Logf("%d faces compared, %d of them reading CFF charstrings from the mapping", faces, cffAliased)
	tu.Assert(t, faces > 300 && cffAliased > 0)
}
