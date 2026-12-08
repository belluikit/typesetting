// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package font

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	ot "github.com/belluikit/typesetting/font/opentype"
	td "github.com/go-text/typesetting-utils/opentype"
)

// bitmapDigests is the reference for every glyph of the CBLC/EBLC test
// fonts: one line per font, face, table and strike, with the number of
// glyphs that have an image and a digest over them. fontTools 4.69.1 wrote
// it, from its own parse of the tables, with the script in the comment at
// the end of this file. testdata/cherry-index5.otb is cherry-10-r.otb with
// its format-2 index subtables rewritten as format 5, by the same glyphs:
// its digest is cherry's.
const bitmapDigests = `
toys/CBLC1.ttf 0 CBLC 0 6 0384522fea6cd888
toys/CBLC2.ttf 0 CBLC 0 1 4d97dc47b041a3fd
toys/KacstQurn.ttf 0 EBLC 0 960 0493c572e58755c9
toys/KacstQurn.ttf 0 EBLC 1 960 afcb7ae6e7db1ab1
bitmap/IBM3161-bitmap.otb 0 EBLC 0 57095 5cecd37a458aa461
bitmap/NotoColorEmoji.ttf 0 CBLC 0 3670 fe46b1e9ae33c8f9
bitmap/cherry-10-r.otb 0 EBLC 0 190 c6c7544649be4e09
bitmap/simsun.ttc 0 EBLC 0 28421 496e1df3c41e9766
bitmap/simsun.ttc 0 EBLC 1 28421 c9fcb417a601ce24
bitmap/simsun.ttc 0 EBLC 2 28421 dd12ce5fd553eecd
bitmap/simsun.ttc 0 EBLC 3 28421 f6c0c1790aca1460
bitmap/simsun.ttc 0 EBLC 4 28418 6b66a73ece69401a
bitmap/simsun.ttc 0 EBLC 5 28418 26cad46d007a5b30
bitmap/simsun.ttc 1 EBLC 0 28421 496e1df3c41e9766
bitmap/simsun.ttc 1 EBLC 1 28421 c9fcb417a601ce24
bitmap/simsun.ttc 1 EBLC 2 28421 dd12ce5fd553eecd
bitmap/simsun.ttc 1 EBLC 3 28421 f6c0c1790aca1460
bitmap/simsun.ttc 1 EBLC 4 28418 6b66a73ece69401a
bitmap/simsun.ttc 1 EBLC 5 28418 26cad46d007a5b30
testdata/cherry-index5.otb 0 EBLC 0 190 c6c7544649be4e09
`

// strikeDigests computes the lines of bitmapDigests for the selected bitmap
// table of each face of the font at path.
func strikeDigests(t *testing.T, path string, load func(*ot.Loader) (*Font, error)) []string {
	t.Helper()
	var raw []byte
	var err error
	if rel, ok := strings.CutPrefix(path, "testdata/"); ok {
		raw, err = os.ReadFile("testdata/" + rel)
	} else {
		raw, err = td.Files.ReadFile(path)
	}
	if err != nil {
		t.Fatal(err)
	}
	lds, err := ot.NewLoaders(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for face, ld := range lds {
		f, err := load(ld)
		if err != nil {
			t.Fatal(err)
		}
		table := "EBLC"
		if ld.HasTable(ot.MustNewTag("CBLC")) {
			table = "CBLC"
		}
		for si := range f.bitmap {
			type row struct {
				gid gID
				img *bitmapImage
			}
			var rows []row
			for _, sub := range f.bitmap[si].subTables {
				for gid := sub.first; gid <= sub.last && gid >= sub.first; gid++ {
					img := sub.image(gid)
					if img != nil && len(img.image) > 0 {
						rows = append(rows, row{gid, img})
					}
					// Extents read only a record's metrics: they must agree.
					if m, ok := sub.metrics(gid); img != nil && (!ok || m != img.metrics) {
						t.Errorf("%s face %d strike %d glyph %d: metrics %v, %v; the record has %v", path, face, si, gid, m, ok, img.metrics)
					}
					if gid == ^gID(0) {
						break
					}
				}
			}
			sort.Slice(rows, func(i, j int) bool { return rows[i].gid < rows[j].gid })
			h := sha256.New()
			for _, r := range rows {
				m := r.img.metrics
				_ = binary.Write(h, binary.BigEndian, uint16(r.gid))
				h.Write([]byte{m.Height, m.Width, byte(m.BearingX), byte(m.BearingY), m.Advance})
				h.Write(r.img.image)
			}
			out = append(out, fmt.Sprintf("%s %d %s %d %d %x", path, face, table, si, len(rows), h.Sum(nil)[:8]))
		}
	}
	return out
}

func TestBitmapGlyphsMatchFontTools(t *testing.T) {
	byFont := map[string][]string{}
	var fonts []string
	for _, line := range strings.Split(strings.TrimSpace(bitmapDigests), "\n") {
		path := strings.Fields(line)[0]
		if _, ok := byFont[path]; !ok {
			fonts = append(fonts, path)
		}
		byFont[path] = append(byFont[path], line)
	}
	for _, load := range []struct {
		name string
		fn   func(*ot.Loader) (*Font, error)
	}{{"NewFont", NewFont}, {"NewFontLazy", NewFontLazy}} {
		for _, path := range fonts {
			got := strikeDigests(t, path, load.fn)
			if strings.Join(got, "\n") != strings.Join(byFont[path], "\n") {
				t.Errorf("%s %s:\ngot\n%s\nwant\n%s", load.name, path, strings.Join(got, "\n"), strings.Join(byFont[path], "\n"))
			}
		}
	}
}

/*
bitmapdigest.py, run with fontTools 4.69.1 as

	python bitmapdigest.py <typesetting-utils>/opentype <path>...

# Usage: bitmapdigest.py <typesetting-utils opentype dir> <relpath>...
# One line per (font, face, table, strike): a sha256 over every glyph with a
# non-empty image, in glyph order, of gid (u16), height, width, bearingX,
# bearingY, advance (signed bytes as stored), then the image bytes.
import sys, os, hashlib, struct
from fontTools.ttLib import TTFont, TTCollection
root = sys.argv[1]
for rel in sys.argv[2:]:
    p = os.path.join(root, rel)
    n = len(TTCollection(p).fonts) if p.lower().endswith('.ttc') else 1
    for face in range(n):
        t = TTFont(p, fontNumber=face)
        order = t.getGlyphOrder()
        gid = {name: i for i, name in enumerate(order)}
        for loc, dat in (('CBLC', 'CBDT'), ('EBLC', 'EBDT'), ('bloc', 'bdat')):
            if loc not in t:
                continue
            strikes = t[loc].strikes
            data = t[dat].strikeData
            for si, strike in enumerate(strikes):
                rows = []
                for ist in strike.indexSubTables:
                    fmt = ist.imageFormat
                    if fmt in (4, 6, 7, 8, 9):
                        rows = None
                        break
                    for name in ist.names:
                        g = data[si][name]
                        g.decompile() if hasattr(g, 'decompile') and getattr(g, 'data', None) is not None else None
                        img = g.imageData
                        if not img:
                            continue
                        if fmt in (5, 19):
                            m = ist.metrics
                            met = (m.height, m.width, m.horiBearingX, m.horiBearingY, m.horiAdvance)
                        else:
                            m = g.metrics
                            if hasattr(m, 'horiBearingX'):
                                met = (m.height, m.width, m.horiBearingX, m.horiBearingY, m.horiAdvance)
                            else:
                                met = (m.height, m.width, m.BearingX, m.BearingY, m.Advance)
                        rows.append((gid[name], met, img))
                if rows is None:
                    print(f"{rel} {face} {loc} {si} unsupported")
                    continue
                rows.sort(key=lambda r: r[0])
                h = hashlib.sha256()
                for g, met, img in rows:
                    h.update(struct.pack('>H', g))
                    h.update(bytes(v & 0xFF for v in met))
                    h.update(img)
                print(f"{rel} {face} {loc} {si} {len(rows)} {h.hexdigest()[:16]}")

mkindex5.py, which made testdata/cherry-index5.otb:

	python mkindex5.py <typesetting-utils>/opentype/bitmap/cherry-10-r.otb testdata/cherry-index5.otb

# Rewrite every format-2 EBLC index subtable of a font as format 5 (the same
# glyphs, listed by ID), so the format-5 index path has a test font.
import sys
from fontTools.ttLib import TTFont
from fontTools.ttLib.tables.E_B_L_C_ import eblc_index_sub_table_5
t = TTFont(sys.argv[1])
t["EBDT"].strikeData  # load EBDT, so it is recompiled and gives the new index its locations
n = 0
for strike in t['EBLC'].strikes:
    for i, ist in enumerate(strike.indexSubTables):
        if ist.indexFormat != 2:
            continue
        new = eblc_index_sub_table_5(None, t)
        new.indexFormat, new.imageFormat = 5, ist.imageFormat
        new.imageSize, new.metrics = ist.imageSize, ist.metrics
        new.names = list(ist.names)
        new.firstGlyphIndex, new.lastGlyphIndex = ist.firstGlyphIndex, ist.lastGlyphIndex
        strike.indexSubTables[i] = new
        n += 1
t.save(sys.argv[2])
print("rewrote", n, "subtables")
*/
