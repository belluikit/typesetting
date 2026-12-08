// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package font

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"testing"

	ot "github.com/belluikit/typesetting/font/opentype"
	"github.com/belluikit/typesetting/font/opentype/tables"
	tu "github.com/belluikit/typesetting/testutils"
	td "github.com/go-text/typesetting-utils/opentype"
)

// tableStart returns the offset of the table tag in the single font raw.
func tableStart(t *testing.T, raw []byte, tag string) int {
	t.Helper()
	numTables := int(binary.BigEndian.Uint16(raw[4:]))
	for i := range numTables {
		record := raw[12+16*i:]
		if string(record[:4]) == tag {
			return int(binary.BigEndian.Uint32(record[8:]))
		}
	}
	t.Fatalf("no %s table", tag)
	return 0
}

// A COLR paint that does not parse refuses the whole table in NewFont, as
// when every paint was parsed at load. In NewFontLazy it only leaves the
// glyphs that use it without colour data (#9).
func TestCOLRMalformedPaint(t *testing.T) {
	raw, err := td.Files.ReadFile("color/NotoColorEmoji-Regular.ttf")
	tu.AssertNoErr(t, err)
	reference, err := NewFont(readFontFile(t, "color/NotoColorEmoji-Regular.ttf"))
	tu.AssertNoErr(t, err)
	grinning, _ := reference.Cmap.Lookup(0x1F600) // 😀
	beaming, _ := reference.Cmap.Lookup(0x1F601)  // 😁
	paint, ok := reference.COLR.Search(tables.GlyphID(grinning))
	tu.Assert(t, ok)
	layers := paint.(tables.PaintColrLayers)

	// give an unknown format to the first layer of 😀 and to the paint of 😁
	raw = bytes.Clone(raw)
	colr := tableStart(t, raw, "COLR")
	baseList := colr + int(binary.BigEndian.Uint32(raw[colr+14:]))
	layerList := colr + int(binary.BigEndian.Uint32(raw[colr+18:]))
	layer := layerList + int(binary.BigEndian.Uint32(raw[layerList+4+4*int(layers.FirstLayerIndex):]))
	raw[layer] = 0xFF
	patchedBase := false
	for i := range int(binary.BigEndian.Uint32(raw[baseList:])) {
		record := raw[baseList+4+6*i:]
		if binary.BigEndian.Uint16(record) == uint16(beaming) {
			raw[baseList+int(binary.BigEndian.Uint32(record[2:]))] = 0xFF
			patchedBase = true
		}
	}
	tu.Assert(t, patchedBase)

	ld, err := ot.NewLoader(bytes.NewReader(raw))
	tu.AssertNoErr(t, err)
	eager, err := NewFont(ld)
	tu.AssertNoErr(t, err)
	tu.AssertC(t, eager.COLR == nil, "NewFont kept a COLR table with a malformed paint")

	lazy, err := NewFontLazy(ld)
	tu.AssertNoErr(t, err)
	tu.Assert(t, lazy.COLR != nil)
	_, ok = lazy.COLR.Search(tables.GlyphID(beaming))
	tu.Assert(t, !ok)
	_, err = lazy.COLR.LayerList.Resolve(layers)
	tu.Assert(t, err != nil)

	// every other colour glyph draws: count those that don't
	broken := 0
	for g := range lazy.nGlyphs {
		want, ok := reference.COLR.Search(tables.GlyphID(g))
		if !ok {
			continue
		}
		got, ok := lazy.COLR.Search(tables.GlyphID(g))
		if !ok {
			broken++
			continue
		}
		tu.Assert(t, reflect.DeepEqual(got, want))
		if pl, ok := got.(tables.PaintColrLayers); ok {
			if _, err := lazy.COLR.LayerList.Resolve(pl); err != nil {
				broken++
			}
		}
	}
	t.Logf("%d colour glyphs without colour data", broken)
	tu.Assert(t, broken >= 2 && broken < 20)
}
