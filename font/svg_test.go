// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package font

import (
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
