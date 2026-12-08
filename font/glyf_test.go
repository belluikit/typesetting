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

// locaEntry gives access to the 'loca' offsets of raw, whose table starts
// at loca.
type locaEntry struct {
	raw  []byte
	loca int
	long bool // 32-bit offsets, else 16-bit halved offsets
}

func (l locaEntry) get(i int) int {
	if l.long {
		return int(binary.BigEndian.Uint32(l.raw[l.loca+4*i:]))
	}
	return 2 * int(binary.BigEndian.Uint16(l.raw[l.loca+2*i:]))
}

func (l locaEntry) set(i, v int) {
	if l.long {
		binary.BigEndian.PutUint32(l.raw[l.loca+4*i:], uint32(v))
	} else {
		binary.BigEndian.PutUint16(l.raw[l.loca+2*i:], uint16(min(v/2, 0xFFFF)))
	}
}

// patchGlyf returns the font at path with the glyph of 'A' or the 'loca'
// offsets changed by patch, given the font, the start of 'glyf', the 'loca'
// offsets and the glyph's index, and the glyphs of 'A' and 'z'.
func patchGlyf(t *testing.T, path string, patch func(raw []byte, glyf int, loca locaEntry, gid GID)) (*ot.Loader, GID, GID) {
	t.Helper()
	raw, err := td.Files.ReadFile(path)
	tu.AssertNoErr(t, err)
	reference, err := NewFont(readFontFile(t, path))
	tu.AssertNoErr(t, err)
	long := reference.head.IndexToLocFormat == 1
	a, ok := reference.Cmap.Lookup('A')
	tu.Assert(t, ok)
	b, ok := reference.Cmap.Lookup('z') // not next to 'A', whose end offset is the next glyph's start
	tu.Assert(t, ok)

	raw = bytes.Clone(raw)
	patch(raw, tableStart(t, raw, "glyf"), locaEntry{raw, tableStart(t, raw, "loca"), long}, a)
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
			loca.set(int(a)+1, 1<<30) // 0x1FFFE in a short 'loca'
		}},
		{"offsets in decreasing order", func(raw []byte, glyf int, loca locaEntry, a GID) {
			loca.set(int(a)+1, loca.get(int(a))-2)
		}},
	} {
		ld, a, b := patchGlyf(t, "common/Roboto-BoldItalic.ttf", tc.patch)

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

// The advance of a variable font without HVAR is computed from its glyph's
// outline. A glyph NewFontLazy can't read has no outline, extents or
// vertical origin, and a zero advance (#9).
func TestGlyfMalformedGlyphVariable(t *testing.T) {
	const path = "common/Mada-VF.ttf" // gvar, no HVAR
	ld, a, b := patchGlyf(t, path, func(raw []byte, glyf int, loca locaEntry, a GID) {
		binary.BigEndian.PutUint16(raw[glyf+loca.get(int(a)):], 0x7FFF)
	})
	lazy, err := NewFontLazy(ld)
	tu.AssertNoErr(t, err)
	tu.Assert(t, lazy.hvar == nil && len(lazy.fvar) != 0)
	face := NewFace(lazy)
	face.SetCoords([]VarCoord{1 << 14})
	tu.Assert(t, face.isVar())

	tu.Assert(t, face.HorizontalAdvance(a) == 0 && face.HorizontalAdvance(b) > 0)
	_, ok := face.GlyphDataOutline(a)
	tu.Assert(t, !ok)
	_, ok = face.GlyphExtents(a)
	tu.Assert(t, !ok)
	face.GlyphVOrigin(a) // does not panic
}

// A composite glyph whose component NewFontLazy can't read has no outline,
// even when the components before it gave fewer points than the phantom
// points the outline code drops (#9).
func TestGlyfCompositeWithUnreadableComponent(t *testing.T) {
	const path = "common/Roboto-BoldItalic.ttf"
	reference, err := NewFont(readFontFile(t, path))
	tu.AssertNoErr(t, err)
	// a composite of two components or more, all different glyphs
	var composite, first, second GID
	for g := range reference.nGlyphs {
		glyph, _ := reference.glyf.glyph(gID(g))
		if c, ok := glyph.Data.(tables.CompositeGlyph); ok && len(c.Glyphs) >= 2 &&
			c.Glyphs[0].GlyphIndex != c.Glyphs[1].GlyphIndex {
			composite, first, second = GID(g), GID(c.Glyphs[0].GlyphIndex), GID(c.Glyphs[1].GlyphIndex)
			break
		}
	}
	tu.Assert(t, composite != 0)
	outline, ok := NewFace(reference).GlyphDataOutline(composite)
	tu.Assert(t, ok && len(outline.Segments) > 0)

	ld, _, _ := patchGlyf(t, path, func(raw []byte, glyf int, loca locaEntry, _ GID) {
		// the first component becomes one point: one contour ending at
		// point 0, no instructions, and a flag for an on-curve point at
		// (0, 0) with no coordinate bytes
		start := glyf + loca.get(int(first))
		tu.Assert(t, loca.get(int(first)+1)-loca.get(int(first)) >= 15)
		copy(raw[start:], []byte{0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x31})
		// the second does not parse
		binary.BigEndian.PutUint16(raw[glyf+loca.get(int(second)):], 0x7FFF)
	})
	lazy, err := NewFontLazy(ld)
	tu.AssertNoErr(t, err)
	face := NewFace(lazy)
	points := face.getPointsForGlyph(gID(composite))
	tu.Assert(t, len(points) == 1) // the case this test is for
	_, ok = face.GlyphDataOutline(composite)
	tu.Assert(t, !ok)
}
