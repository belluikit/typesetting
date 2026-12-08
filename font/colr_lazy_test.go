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

// notoCOLR locates, in a copy of the COLRv1 build of Noto Color Emoji, the
// paint records of 😀's first layer and of 😁's base glyph.
type notoCOLR struct {
	raw         []byte
	layers      tables.PaintColrLayers // of 😀
	beaming     GID                    // 😁
	layerOffset int                    // of 😀's first layer's Offset32 in raw
	layerList   int                    // start of the LayerList in raw
	basePaint   int                    // start of 😁's Paint table in raw
	reference   *Font
}

func newNotoCOLR(t *testing.T) notoCOLR {
	t.Helper()
	raw, err := td.Files.ReadFile("color/NotoColorEmoji-Regular.ttf")
	tu.AssertNoErr(t, err)
	reference, err := NewFont(readFontFile(t, "color/NotoColorEmoji-Regular.ttf"))
	tu.AssertNoErr(t, err)
	grinning, _ := reference.Cmap.Lookup(0x1F600) // 😀
	beaming, _ := reference.Cmap.Lookup(0x1F601)  // 😁
	paint, ok := reference.COLR.Search(tables.GlyphID(grinning))
	tu.Assert(t, ok)

	out := notoCOLR{raw: bytes.Clone(raw), layers: paint.(tables.PaintColrLayers), beaming: beaming, reference: reference}
	colr := tableStart(t, raw, "COLR")
	baseList := colr + int(binary.BigEndian.Uint32(raw[colr+14:]))
	out.layerList = colr + int(binary.BigEndian.Uint32(raw[colr+18:]))
	out.layerOffset = out.layerList + 4 + 4*int(out.layers.FirstLayerIndex)
	for i := range int(binary.BigEndian.Uint32(raw[baseList:])) {
		record := raw[baseList+4+6*i:]
		if binary.BigEndian.Uint16(record) == uint16(beaming) {
			out.basePaint = baseList + int(binary.BigEndian.Uint32(record[2:]))
		}
	}
	tu.Assert(t, out.basePaint != 0)
	return out
}

func (n notoCOLR) load(t *testing.T) (eager, lazy *Font) {
	t.Helper()
	ld, err := ot.NewLoader(bytes.NewReader(n.raw))
	tu.AssertNoErr(t, err)
	eager, err = NewFont(ld)
	tu.AssertNoErr(t, err)
	lazy, err = NewFontLazy(ld)
	tu.AssertNoErr(t, err)
	return eager, lazy
}

// A COLR paint that does not parse refuses the whole table in NewFont, as
// when every paint was parsed at load, whether it is a layer's or a base
// glyph's. In NewFontLazy it only leaves the glyphs that use it without
// colour data (#9).
func TestCOLRMalformedPaint(t *testing.T) {
	// an unknown format for the first layer of 😀, for the paint of 😁, or both
	for _, tc := range []struct {
		name        string
		layer, base bool
	}{{"layer", true, false}, {"base glyph", false, true}, {"both", true, true}} {
		n := newNotoCOLR(t)
		if tc.layer {
			n.raw[n.layerList+int(binary.BigEndian.Uint32(n.raw[n.layerOffset:]))] = 0xFF
		}
		if tc.base {
			n.raw[n.basePaint] = 0xFF
		}
		eager, lazy := n.load(t)
		tu.AssertC(t, eager.COLR == nil, tc.name+": NewFont kept a COLR table with a malformed paint")
		tu.AssertC(t, lazy.COLR != nil, tc.name)
		_, ok := lazy.COLR.Search(tables.GlyphID(n.beaming))
		tu.AssertC(t, ok != tc.base, tc.name)
		_, err := lazy.COLR.LayerList.Resolve(n.layers)
		tu.AssertC(t, (err != nil) == tc.layer, tc.name)
		if !(tc.layer && tc.base) {
			continue
		}

		// every other colour glyph draws: count those that don't
		broken := 0
		for g := range lazy.nGlyphs {
			want, ok := n.reference.COLR.Search(tables.GlyphID(g))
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
}

// A null offset to a layer's paint is a nil layer, in both constructors, as
// when the layer list was parsed at load.
func TestCOLRNullLayerOffset(t *testing.T) {
	n := newNotoCOLR(t)
	binary.BigEndian.PutUint32(n.raw[n.layerOffset:], 0)
	eager, lazy := n.load(t)
	for _, ft := range []*Font{eager, lazy} {
		tu.Assert(t, ft.COLR != nil)
		layers, err := ft.COLR.LayerList.Resolve(n.layers)
		tu.AssertNoErr(t, err)
		tu.Assert(t, len(layers) == int(n.layers.NumLayers) && layers[0] == nil && layers[1] != nil)
	}
}
