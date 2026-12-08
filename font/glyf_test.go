// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package font

import (
	"bytes"
	"encoding/binary"
	"testing"

	ot "github.com/belluikit/typesetting/font/opentype"
	"github.com/belluikit/typesetting/font/opentype/tables"
	tu "github.com/belluikit/typesetting/testutils"
	td "github.com/go-text/typesetting-utils/opentype"
)

// locaEntry gives access to the 'loca' offset i of raw, whose table starts
// at loca, in long (32-bit) format.
type locaEntry struct {
	raw  []byte
	loca int
}

func (l locaEntry) get(i int) int {
	return int(binary.BigEndian.Uint32(l.raw[l.loca+4*i:]))
}

func (l locaEntry) set(i, v int) { binary.BigEndian.PutUint32(l.raw[l.loca+4*i:], uint32(v)) }

// patchGlyf returns Roboto with the glyph of 'A' or the 'loca' offsets
// changed by patch, given the font, the start of 'glyf', the 'loca' offsets
// and the glyph's index, and the glyphs of 'A' and 'z'.
func patchGlyf(t *testing.T, patch func(raw []byte, glyf int, loca locaEntry, gid GID)) (*ot.Loader, GID, GID) {
	t.Helper()
	const path = "common/Roboto-BoldItalic.ttf"
	raw, err := td.Files.ReadFile(path)
	tu.AssertNoErr(t, err)
	reference, err := NewFont(readFontFile(t, path))
	tu.AssertNoErr(t, err)
	tu.Assert(t, reference.head.IndexToLocFormat == 1) // long offsets
	a, ok := reference.Cmap.Lookup('A')
	tu.Assert(t, ok)
	b, ok := reference.Cmap.Lookup('z') // not next to 'A', whose end offset is the next glyph's start
	tu.Assert(t, ok)

	raw = bytes.Clone(raw)
	patch(raw, tableStart(t, raw, "glyf"), locaEntry{raw, tableStart(t, raw, "loca")}, a)
	ld, err := ot.NewLoader(bytes.NewReader(raw))
	tu.AssertNoErr(t, err)
	return ld, a, b
}

// A glyph that does not parse refuses the whole 'glyf' table in NewFont, as
// when every glyph was parsed at load. In NewFontLazy it is only missing
// (#9). So is a glyph whose 'loca' offsets lie outside the table.
func TestGlyfMalformedGlyph(t *testing.T) {
	for _, tc := range []struct {
		name  string
		patch func(raw []byte, glyf int, loca locaEntry, gid GID)
	}{
		{"contour count past the record", func(raw []byte, glyf int, loca locaEntry, a GID) {
			binary.BigEndian.PutUint16(raw[glyf+loca.get(int(a)):], 0x7FFF)
		}},
		{"offset past the table", func(raw []byte, glyf int, loca locaEntry, a GID) {
			loca.set(int(a)+1, 1<<30)
		}},
		{"offsets in decreasing order", func(raw []byte, glyf int, loca locaEntry, a GID) {
			loca.set(int(a)+1, loca.get(int(a))-2)
		}},
	} {
		ld, a, b := patchGlyf(t, tc.patch)

		eager, err := NewFont(ld)
		tu.AssertNoErr(t, err)
		tu.AssertC(t, eager.glyf.numGlyphs() == 0, tc.name+": NewFont kept a malformed 'glyf' table")

		lazy, err := NewFontLazy(ld)
		tu.AssertNoErr(t, err)
		face := NewFace(lazy)
		_, ok := face.GlyphDataOutline(a)
		tu.AssertC(t, !ok, tc.name+": the malformed glyph has an outline")
		_, ok = face.GlyphExtents(a)
		tu.AssertC(t, !ok, tc.name+": the malformed glyph has extents")
		outline, ok := face.GlyphDataOutline(b)
		tu.AssertC(t, ok && len(outline.Segments) > 0, tc.name+": another glyph has no outline")
	}
}

// A COLRv1 font read lazily from a file draws and measures every glyph as
// the font read up front does. The lazy font reads its outlines from the
// file; the font read up front reads nothing from it after loading (#9).
func TestCOLRLazyFileMatchesEager(t *testing.T) {
	f, ld := writeTestFont(t, "color/NotoColorEmoji-Regular.ttf")
	eager, err := NewFont(ld)
	tu.AssertNoErr(t, err)
	lazy, err := NewFontLazy(ld)
	tu.AssertNoErr(t, err)
	tu.Assert(t, !eager.RetainsResource() && lazy.RetainsResource())
	tu.Assert(t, eager.COLR != nil && lazy.COLR != nil)

	n, outlines, colour, want := digestGlyphs(NewFace(eager))
	tu.Assert(t, n == 39775 && outlines == n && colour == 3845)
	_, _, _, got := digestGlyphs(NewFace(lazy))
	tu.Assert(t, got == want)

	tu.AssertNoErr(t, f.Close())
	_, _, _, after := digestGlyphs(NewFace(eager))
	tu.AssertC(t, after == want, "NewFont read from its resource after loading")
	// and the lazy font did read from it: a layer of 😀 has lost its outline
	gid, ok := lazy.Cmap.Lookup(0x1F600)
	tu.Assert(t, ok)
	paint, ok := lazy.COLR.Search(tables.GlyphID(gid))
	tu.Assert(t, ok)
	layers, err := lazy.COLR.LayerList.Resolve(paint.(tables.PaintColrLayers))
	tu.AssertNoErr(t, err)
	layer, ok := layers[0].(tables.PaintGlyph)
	tu.Assert(t, ok)
	outline, ok := NewFace(eager).GlyphDataOutline(GID(layer.GlyphID))
	tu.Assert(t, ok && len(outline.Segments) > 0)
	_, ok = NewFace(lazy).GlyphDataOutline(GID(layer.GlyphID))
	tu.AssertC(t, !ok, "NewFontLazy read a colour font's outline from memory")
}
