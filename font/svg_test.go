// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package font

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"testing"

	ot "github.com/belluikit/typesetting/font/opentype"
	tu "github.com/belluikit/typesetting/testutils"
	td "github.com/go-text/typesetting-utils/opentype"
)

// svgDigests is the reference for the SVG documents of the 'SVG ' test
// fonts: the number of document records, and a digest over the document
// GlyphDataSVG gives for the first and last glyph of each. The code that
// kept the table in memory wrote it, at 37f1fa4, whose SVG code is d15f11c's
// (#10).
// TYPESETTING_PRINT_SVG_DIGESTS=1 prints the lines the current code computes.
var svgDigests = map[string]string{
	"color/NotoColorEmoji-Regular.ttf": "684 e67cc8419045e7a6",
	"toys/chromacheck-svg.ttf":         "1 14b952906554275f",
}

// svgRecords returns the glyph range of each document record of the 'SVG '
// table of the single font raw, read from the bytes.
func svgRecords(t *testing.T, raw []byte) [][2]GID {
	t.Helper()
	table := raw[tableStart(t, raw, "SVG "):]
	list := table[binary.BigEndian.Uint32(table[2:]):]
	out := make([][2]GID, binary.BigEndian.Uint16(list))
	for i := range out {
		record := list[2+12*i:]
		out[i] = [2]GID{GID(binary.BigEndian.Uint16(record)), GID(binary.BigEndian.Uint16(record[2:]))}
	}
	return out
}

// digestSVG hashes the document face gives for the first and last glyph of
// each record.
func digestSVG(t *testing.T, face *Face, records [][2]GID) string {
	t.Helper()
	h := sha256.New()
	for _, r := range records {
		for _, g := range r {
			doc, ok := face.GlyphDataSVG(g)
			tu.AssertC(t, ok, fmt.Sprintf("no SVG document for glyph %d", g))
			fmt.Fprintf(h, "%d %x\n", g, sha256.Sum256(doc.Source))
		}
	}
	return fmt.Sprintf("%d %x", len(records), h.Sum(nil)[:8])
}

// Every SVG document of the 'SVG ' test fonts is what it was when the table
// was kept in memory, through both constructors and read from a real file
// (#10).
func TestSVGMatchesInMemoryTable(t *testing.T) {
	for path, want := range svgDigests {
		raw, err := td.Files.ReadFile(path)
		tu.AssertNoErr(t, err)
		records := svgRecords(t, raw)
		_, ld := writeTestFont(t, path)
		for _, load := range []struct {
			name string
			fn   func(*ot.Loader) (*Font, error)
		}{{"NewFont", NewFont}, {"NewFontLazy", NewFontLazy}} {
			name := load.name
			ft, err := load.fn(ld)
			tu.AssertNoErr(t, err)
			got := digestSVG(t, NewFace(ft), records)
			if os.Getenv("TYPESETTING_PRINT_SVG_DIGESTS") != "" {
				fmt.Printf("%s %s %s\n", name, path, got)
			}
			if got != want {
				t.Errorf("%s: %s: %s, want %s", name, path, got, want)
			}
		}
	}
}

// A lazy colour font reads its SVG documents from its file, since it already
// reads its outlines from it; the font read up front reads nothing from it
// after loading. A font whose only colour data is an 'SVG ' table keeps it
// in memory: text fonts may carry one, and must not keep their file open
// for it (#10).
func TestSVGLazyReadsFromFileOnlyForColourFonts(t *testing.T) {
	f, ld := writeTestFont(t, "color/NotoColorEmoji-Regular.ttf")
	eager, err := NewFont(ld)
	tu.AssertNoErr(t, err)
	lazy, err := NewFontLazy(ld)
	tu.AssertNoErr(t, err)
	tu.Assert(t, lazy.svg.src != nil && eager.svg.src == nil)
	gid, ok := eager.Cmap.Lookup(0x1F600) // 😀
	tu.Assert(t, ok)
	tu.AssertNoErr(t, f.Close())
	_, ok = NewFace(eager).GlyphDataSVG(gid)
	tu.AssertC(t, ok, "NewFont read an SVG document from its resource after loading")
	_, ok = NewFace(lazy).GlyphDataSVG(gid)
	tu.AssertC(t, !ok, "NewFontLazy read a colour font's SVG document from memory")

	_, ld = writeTestFont(t, "toys/chromacheck-svg.ttf") // 'SVG ' and 'glyf', no 'COLR'
	lazy, err = NewFontLazy(ld)
	tu.AssertNoErr(t, err)
	tu.Assert(t, !lazy.RetainsResource() && lazy.svg.src == nil && len(lazy.svg.docs) == 1)
}

// A document record that runs past the table, or a null offset to the
// document list, leaves the font without SVG documents, in both
// constructors, as when the table was parsed whole.
func TestSVGMalformedIndex(t *testing.T) {
	for name, patch := range map[string]func(table []byte){
		"document past the table": func(table []byte) {
			list := table[binary.BigEndian.Uint32(table[2:]):]
			last := list[2+12*(int(binary.BigEndian.Uint16(list))-1):]
			binary.BigEndian.PutUint32(last[8:], binary.BigEndian.Uint32(last[8:])+1) // one byte too long
		},
		"null document list": func(table []byte) {
			// read from offset 0, these bytes would make one document,
			// of glyph 0, lying in the table: version 1 as the count,
			// the offset as glyphs 0 to 0, the reserved field as the
			// document's offset (0), and what follows as its length (1)
			binary.BigEndian.PutUint16(table, 1)
			binary.BigEndian.PutUint32(table[2:], 0)
			binary.BigEndian.PutUint32(table[6:], 0)
			binary.BigEndian.PutUint32(table[10:], 1)
		},
	} {
		raw, err := td.Files.ReadFile("color/NotoColorEmoji-Regular.ttf")
		tu.AssertNoErr(t, err)
		raw = bytes.Clone(raw)
		patch(raw[tableStart(t, raw, "SVG "):])
		ld, err := ot.NewLoader(bytes.NewReader(raw))
		tu.AssertNoErr(t, err)
		for _, load := range []func(*ot.Loader) (*Font, error){NewFont, NewFontLazy} {
			ft, err := load(ld)
			tu.AssertNoErr(t, err)
			tu.AssertC(t, len(ft.svg.docs) == 0, name)
		}
	}
}
