// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package font

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	ot "github.com/belluikit/typesetting/font/opentype"
	"github.com/belluikit/typesetting/font/opentype/tables"
	tu "github.com/belluikit/typesetting/testutils"
	td "github.com/go-text/typesetting-utils/opentype"
)

// sbixFonts are the test fonts with an 'sbix' table.
func sbixFonts() []string {
	out := []string{"toys/Feat.ttf"}
	for _, f := range td.WithSbix {
		out = append(out, f.Path)
	}
	return out
}

// oracleStrikeGlyph is the lookup sbix used before it was read lazily,
// over the records [tables.ParseSbix] parses: the reference loadSbix is
// checked against.
func oracleStrikeGlyph(st *tables.Strike, glyph gID, recursionLevel int) tables.BitmapGlyphData {
	if int(glyph) >= len(st.GlyphDatas) {
		return tables.BitmapGlyphData{}
	}
	out := st.GlyphDatas[glyph]
	if out.GraphicType == dupe {
		if len(out.Data) < 2 || recursionLevel > 8 {
			return tables.BitmapGlyphData{}
		}
		return oracleStrikeGlyph(st, gID(binary.BigEndian.Uint16(out.Data)), recursionLevel+1)
	}
	return out
}

// assertSbixMatchesOracle checks every glyph record of every strike of [sb]
// against [tables.ParseSbix] on [raw], the whole table.
func assertSbixMatchesOracle(t *testing.T, name string, sb sbix, raw []byte, numGlyphs int) {
	t.Helper()
	oracle, _, err := tables.ParseSbix(raw, numGlyphs)
	tu.AssertNoErr(t, err)
	tu.AssertC(t, len(sb.strikes) == len(oracle.Strikes), name)
	nonEmpty := 0
	for i := range oracle.Strikes {
		want, got := &oracle.Strikes[i], &sb.strikes[i]
		tu.AssertC(t, got.ppem == want.Ppem && got.ppi == want.Ppi, name)
		for g := range numGlyphs {
			w := oracleStrikeGlyph(want, gID(g), 0)
			gl := sb.glyph(got, gID(g), 0)
			if !reflect.DeepEqual(w, gl) {
				t.Fatalf("%s: strike %d, glyph %d: got %+v, want %+v", name, i, g, gl, w)
			}
			if w.GraphicType != 0 {
				nonEmpty++
			}
		}
	}
	tu.AssertC(t, nonEmpty > 0, name+": no glyph with data, the comparison checked nothing")
	t.Logf("%s: %d strikes, %d glyph records with data compared", name, len(oracle.Strikes), nonEmpty)
}

func TestSbixMatchesParseSbix(t *testing.T) {
	for _, path := range sbixFonts() {
		file, err := td.Files.ReadFile(path)
		tu.AssertNoErr(t, err)
		ld, err := ot.NewLoader(bytes.NewReader(file))
		tu.AssertNoErr(t, err)
		raw := readTable(t, ld, "sbix")

		eager, err := NewFont(ld)
		tu.AssertNoErr(t, err)
		tu.AssertC(t, !eager.RetainsResource(), path)
		assertSbixMatchesOracle(t, path+" (eager)", eager.sbix, raw, eager.nGlyphs)

		lazy, err := NewFontLazy(ld)
		tu.AssertNoErr(t, err)
		tu.AssertC(t, lazy.RetainsResource(), path)
		assertSbixMatchesOracle(t, path+" (lazy)", lazy.sbix, raw, lazy.nGlyphs)
	}
}

// writeTestFont copies the test font [path] to a file on disk, opens it
// and returns its loader.
func writeTestFont(t *testing.T, path string) (*os.File, *ot.Loader) {
	t.Helper()
	data, err := td.Files.ReadFile(path)
	tu.AssertNoErr(t, err)
	name := filepath.Join(t.TempDir(), filepath.Base(path))
	tu.AssertNoErr(t, os.WriteFile(name, data, 0o600))
	f, err := os.Open(name)
	tu.AssertNoErr(t, err)
	t.Cleanup(func() { f.Close() })
	ld, err := ot.NewLoader(f)
	tu.AssertNoErr(t, err)
	return f, ld
}

// The eager and lazy fonts read from a file draw and measure every glyph of
// every strike the same, and the eager one does so once the file is closed:
// the contract of NewFont is unchanged.
func TestSbixLazyFileMatchesEager(t *testing.T) {
	for _, path := range sbixFonts() {
		f, ld := writeTestFont(t, path)
		eager, err := NewFont(ld)
		tu.AssertNoErr(t, err)
		lazy, err := NewFontLazy(ld)
		tu.AssertNoErr(t, err)
		tu.AssertC(t, lazy.RetainsResource(), path)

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
		for _, st := range eager.sbix.strikes {
			want := measure(eager, st.ppem)
			got := measure(lazy, st.ppem)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s at %d ppem: the lazy font differs from the eager one", path, st.ppem)
			}
			for _, r := range want {
				if _, ok := r.data.(GlyphBitmap); ok {
					bitmaps++
				}
			}
		}
		tu.AssertC(t, bitmaps > 0, path+": no bitmap glyph, the comparison checked nothing")

		// closing the file leaves the eager font whole
		before := measure(eager, eager.sbix.strikes[0].ppem)
		tu.AssertNoErr(t, f.Close())
		after := measure(eager, eager.sbix.strikes[0].ppem)
		tu.AssertC(t, reflect.DeepEqual(before, after), path+": NewFont read from its resource after loading")
	}
}

// A lazy font holds on to its resource only for the glyph data of a colour
// font: the images of sbix (above) and CBDT/EBDT, and the outlines of a
// 'COLR' font, which are its colour glyphs' layers (#9). Never for the
// outlines of a text font, so that a text font loaded lazily needs no open
// file.
func TestNewFontLazyRetainsOnlyForColourGlyphs(t *testing.T) {
	for _, tc := range []struct {
		path    string
		retains bool
	}{
		{"common/Roboto-BoldItalic.ttf", false},    // glyf
		{"common/NotoSansArabic.ttf", false},       // glyf, gvar
		{"bitmap/NotoColorEmoji.ttf", true},        // CBDT
		{"color/NotoColorEmoji-Regular.ttf", true}, // COLRv1 and glyf
		{"color/CoralPixels-Regular.ttf", true},    // COLRv0 and glyf
		{"toys/chromacheck-svg.ttf", false},        // SVG and glyf
	} {
		ld := readFontFile(t, tc.path)
		ft, err := NewFontLazy(ld)
		tu.AssertNoErr(t, err)
		tu.AssertC(t, ft.RetainsResource() == tc.retains, tc.path)
		ft, err = NewFont(ld)
		tu.AssertNoErr(t, err)
		tu.AssertC(t, !ft.RetainsResource(), tc.path)
	}
}

// buildSbix returns an 'sbix' table with one strike at offset
// [strikeOffset], of glyph offsets [offsets], padded to [size] bytes.
func buildSbix(numStrikes uint32, strikeOffset uint32, offsets []uint32, size int) []byte {
	out := make([]byte, size)
	binary.BigEndian.PutUint16(out[0:], 1)
	binary.BigEndian.PutUint32(out[4:], numStrikes)
	if numStrikes == 0 || 8+4 > size {
		return out
	}
	binary.BigEndian.PutUint32(out[8:], strikeOffset)
	if int(strikeOffset)+4+4*len(offsets) > size {
		return out
	}
	binary.BigEndian.PutUint16(out[strikeOffset:], 72)
	for i, o := range offsets {
		binary.BigEndian.PutUint32(out[int(strikeOffset)+4+4*i:], o)
	}
	return out
}

func TestLoadSbixRejectsBadOffsets(t *testing.T) {
	const numGlyphs = 2
	for _, test := range []struct {
		name  string
		table []byte
	}{
		{"more strikes than the table holds", buildSbix(1<<24, 12, nil, 64)},
		{"strike past the table", buildSbix(1, 60, nil, 64)},
		{"glyph past the table", buildSbix(1, 12, []uint32{16, 16, 1 << 20}, 64)},
		{"decreasing glyph offsets", buildSbix(1, 12, []uint32{40, 30, 30}, 64)},
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := loadSbix(bytes.NewReader(test.table), int64(len(test.table)), numGlyphs)
		runtime.ReadMemStats(&after)
		tu.AssertC(t, err != nil, test.name)
		// a lying count or offset does not size an allocation
		tu.AssertC(t, after.TotalAlloc-before.TotalAlloc < 1<<20, test.name)
	}

	// the shape the bad cases are built from is valid
	ok := buildSbix(1, 12, []uint32{16, 16, 16}, 64)
	sb, err := loadSbix(bytes.NewReader(ok), int64(len(ok)), numGlyphs)
	tu.AssertNoErr(t, err)
	tu.Assert(t, len(sb.strikes) == 1 && sb.strikes[0].ppem == 72)
}

// A glyph record too short to hold its header is a missing glyph.
func TestSbixShortGlyphRecord(t *testing.T) {
	table := buildSbix(1, 12, []uint32{16, 20, 20}, 64)
	sb, err := loadSbix(bytes.NewReader(table), int64(len(table)), 2)
	tu.AssertNoErr(t, err)
	tu.Assert(t, sb.glyph(&sb.strikes[0], 0, 0).GraphicType == 0)
}

// appleColorEmoji is the macOS system emoji font: an 'sbix' collection of
// about 190 MB, the font this lazy reading exists for (#7).
const appleColorEmoji = "/System/Library/Fonts/Apple Color Emoji.ttc"

// Every glyph record of every strike of the real Apple Color Emoji reads the
// same lazily as [tables.ParseSbix] parses it.
func TestSbixAppleColorEmojiMatchesParseSbix(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the whole 190 MB table for the reference")
	}
	f, err := os.Open(appleColorEmoji)
	if err != nil {
		t.Skipf("no Apple Color Emoji here: %s", err)
	}
	defer f.Close()
	lds, err := ot.NewLoaders(f)
	tu.AssertNoErr(t, err)
	lazy, err := NewFontLazy(lds[0])
	tu.AssertNoErr(t, err)
	tu.Assert(t, lazy.RetainsResource())
	raw := readTable(t, lds[0], "sbix")
	assertSbixMatchesOracle(t, appleColorEmoji, lazy.sbix, raw, lazy.nGlyphs)
}

// sbixRecord encodes a glyph record of graphic type [tag] and [data].
func sbixRecord(tag string, data []byte) []byte {
	out := make([]byte, 8, 8+len(data))
	copy(out[4:], tag)
	return append(out, data...)
}

// A 'dupe' record draws the glyph it names, as tables.ParseSbix reads it,
// and a chain of dupes that loops is a missing glyph.
func TestSbixDupeRecords(t *testing.T) {
	selfDupe := make([]byte, 2)
	binary.BigEndian.PutUint16(selfDupe, 2)
	toPNG := make([]byte, 2) // glyph 1 duplicates glyph 0
	records := [][]byte{
		sbixRecord("png ", []byte("not really a png")),
		sbixRecord("dupe", toPNG),
		sbixRecord("dupe", selfDupe),
	}
	const numGlyphs = 3
	strikeStart := uint32(12)
	offsets := make([]uint32, numGlyphs+1)
	offsets[0] = 4 + 4*(numGlyphs+1)
	for i, r := range records {
		offsets[i+1] = offsets[i] + uint32(len(r))
	}
	table := buildSbix(1, strikeStart, offsets, int(strikeStart+offsets[numGlyphs]))
	pos := int(strikeStart + offsets[0])
	for _, r := range records {
		pos += copy(table[pos:], r)
	}

	sb, err := loadSbix(bytes.NewReader(table), int64(len(table)), numGlyphs)
	tu.AssertNoErr(t, err)
	st := &sb.strikes[0]
	tu.Assert(t, reflect.DeepEqual(sb.glyph(st, 1, 0), sb.glyph(st, 0, 0)))
	tu.Assert(t, sb.glyph(st, 0, 0).GraphicType == tagPNG)
	tu.Assert(t, sb.glyph(st, 2, 0).GraphicType == 0)
	assertSbixMatchesOracle(t, "dupe records", sb, table, numGlyphs)
}

// An 'emjc' record, Apple Color Emoji's format on iOS, is a bitmap glyph of
// format EMJC with its size from the record's header, and a record whose
// header is not emjc is no glyph (#18).
func TestSbixEmjcRecord(t *testing.T) {
	emjcHeader := func(magic string, w, h uint16) []byte {
		b := make([]byte, 16)
		copy(b, magic)
		binary.LittleEndian.PutUint16(b[8:], w)
		binary.LittleEndian.PutUint16(b[10:], h)
		return b
	}
	records := [][]byte{
		sbixRecord("emjc", emjcHeader("emj1", 3, 2)),
		sbixRecord("emjc", emjcHeader("emj0", 3, 2)),
		sbixRecord("emjc", emjcHeader("emj1", 0, 2)),
		sbixRecord("emjc", []byte("emj1")),
	}
	numGlyphs := len(records)
	strikeStart := uint32(12)
	offsets := make([]uint32, numGlyphs+1)
	offsets[0] = 4 + 4*uint32(numGlyphs+1)
	for i, r := range records {
		offsets[i+1] = offsets[i] + uint32(len(r))
	}
	table := buildSbix(1, strikeStart, offsets, int(strikeStart+offsets[numGlyphs]))
	pos := int(strikeStart + offsets[0])
	for _, r := range records {
		pos += copy(table[pos:], r)
	}
	sb, err := loadSbix(bytes.NewReader(table), int64(len(table)), numGlyphs)
	tu.AssertNoErr(t, err)

	got, err := sb.glyphData(0, 0, 0)
	tu.AssertNoErr(t, err)
	tu.Assert(t, got.Format == EMJC && got.Width == 3 && got.Height == 2)
	tu.Assert(t, bytes.Equal(got.Data, records[0][8:]))
	ext, ok := bitmapGlyphExtents(sb.glyph(&sb.strikes[0], 0, 0))
	tu.Assert(t, ok && ext.Width == 3 && ext.Height == -2)

	for gid := 1; gid < numGlyphs; gid++ {
		_, err := sb.glyphData(gID(gid), 0, 0)
		tu.Assert(t, err != nil)
	}
}
