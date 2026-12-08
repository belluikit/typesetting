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

// A CBDT or EBDT font read lazily from a file draws and measures every glyph
// of every strike as the font read up front does, and closing the file
// leaves the font read up front whole (#7, belluikit/bellui#1802).
func TestBitmapLazyFileMatchesEager(t *testing.T) {
	for _, path := range []string{
		"bitmap/NotoColorEmoji.ttf", // CBLC index 1, PNG format 17
		"toys/CBLC1.ttf",            // CBLC index 1, PNG format 17
		"bitmap/cherry-10-r.otb",    // EBLC index 2 and 3, formats 5 and 2
		"toys/KacstQurn.ttf",        // EBLC index 1, format 2, two strikes
		"bitmap/IBM3161-bitmap.otb", // EBLC index 1 and 2
	} {
		f, ld := writeTestFont(t, path)
		eager, err := NewFont(ld)
		tu.AssertNoErr(t, err)
		lazy, err := NewFontLazy(ld)
		tu.AssertNoErr(t, err)
		tu.AssertC(t, lazy.RetainsResource(), path)
		tu.AssertC(t, len(eager.bitmap) > 0, path+": no bitmap table")

		type result struct {
			data    GlyphData
			extents GlyphExtents
			ok      bool
		}
		measure := func(ft *Font, ppem uint16) []result {
			face := NewFace(ft)
			face.SetPpem(ppem, ppem)
			out := make([]result, ft.nGlyphs)
			for g := range out {
				out[g].data = face.GlyphData(GID(g))
				out[g].extents, out[g].ok = face.GlyphExtents(GID(g))
			}
			return out
		}

		bitmaps := 0
		for _, st := range eager.bitmap {
			want := measure(eager, st.ppemY)
			got := measure(lazy, st.ppemY)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s at %d ppem: the lazy font differs from the eager one", path, st.ppemY)
			}
			for _, r := range want {
				if _, ok := r.data.(GlyphBitmap); ok {
					bitmaps++
				}
			}
		}
		tu.AssertC(t, bitmaps > 0, path+": no bitmap glyph, the comparison checked nothing")

		before := measure(eager, eager.bitmap[0].ppemY)
		tu.AssertNoErr(t, f.Close())
		after := measure(eager, eager.bitmap[0].ppemY)
		tu.AssertC(t, reflect.DeepEqual(before, after), path+": NewFont read from its resource after loading")
	}
}

// What the table read up front rejected at load, it still rejects: a record
// that doesn't parse, here a PNG longer than its record. Read lazily, the
// table loads, as no record is read at load, and only that glyph is missing.
func TestBitmapCorruptRecord(t *testing.T) {
	ld := readFontFile(t, "toys/CBLC1.ttf")
	cblc, _, err := tables.ParseCBLC(readTable(t, ld, "CBLC"))
	tu.AssertNoErr(t, err)
	cbdt := append([]byte(nil), readTable(t, ld, "CBDT")...)

	bt, err := newBitmap(cblc, cbdt)
	tu.AssertNoErr(t, err)
	sub := &bt[0].subTables[0]
	first := sub.first
	for sub.image(first) == nil || len(sub.image(first).image) == 0 {
		first++
	}
	// another glyph with an image, in any subtable of the strike
	other, otherSub := gID(0), -1
	for j := range bt[0].subTables {
		for g := bt[0].subTables[j].first; g <= bt[0].subTables[j].last && otherSub < 0; g++ {
			if img := bt[0].subTables[j].image(g); g != first && img != nil && len(img.image) > 0 {
				other, otherSub = g, j
			}
		}
	}
	tu.Assert(t, otherSub >= 0)
	start, _, _, _ := sub.index.record(first, sub.first)
	tu.Assert(t, sub.imageFormat == 17)
	binary.BigEndian.PutUint32(cbdt[start+5:], 0xFFFFFF) // format 17: 5 bytes of metrics, then the PNG length

	_, err = newBitmap(cblc, cbdt)
	tu.Assert(t, err != nil)

	lazy, err := newBitmapData(cblc, bitmapData{src: bytes.NewReader(cbdt), len: uint32(len(cbdt))}, false)
	tu.AssertNoErr(t, err)
	tu.Assert(t, lazy[0].subTables[0].image(first) == nil)
	img := lazy[0].subTables[otherSub].image(other)
	tu.AssertC(t, img != nil && len(img.image) > 0, "the other glyphs still draw")
}

// A record past the end of the data table is refused at load, read up front
// or lazily.
func TestBitmapRecordPastTheTable(t *testing.T) {
	ld := readFontFile(t, "bitmap/NotoColorEmoji.ttf")
	cblc, _, err := tables.ParseCBLC(readTable(t, ld, "CBLC"))
	tu.AssertNoErr(t, err)
	cbdt := readTable(t, ld, "CBDT")
	short := cbdt[:len(cbdt)/2]

	_, err = newBitmap(cblc, short)
	tu.Assert(t, err != nil)
	_, err = newBitmapData(cblc, bitmapData{src: bytes.NewReader(short), len: uint32(len(short))}, false)
	tu.Assert(t, err != nil)
}

// A table with an image format this package doesn't read is left out, read
// up front or lazily: MS Gothic's EBLC mixes in format 7.
func TestBitmapUnsupportedImageFormat(t *testing.T) {
	data, err := td.Files.ReadFile("collections/msgothic.ttc")
	tu.AssertNoErr(t, err)
	lds, err := ot.NewLoaders(bytes.NewReader(data))
	tu.AssertNoErr(t, err)
	tu.Assert(t, lds[0].HasTable(ot.MustNewTag("EBLC")))
	for _, load := range []func(*ot.Loader) (*Font, error){NewFont, NewFontLazy} {
		ft, err := load(lds[0])
		tu.AssertNoErr(t, err)
		tu.Assert(t, ft.bitmap == nil)
		tu.Assert(t, !ft.RetainsResource())
	}
}
