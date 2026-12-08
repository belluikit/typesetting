// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package font

import (
	"io"

	ot "github.com/belluikit/typesetting/font/opentype"
	"github.com/belluikit/typesetting/font/opentype/tables"
)

// glyf is the 'glyf' table with its 'loca' offsets. A glyph is parsed when it
// is drawn or measured, rather than all of them when the font is loaded: the
// parsed outlines of a font are about three times the size of its table
// (#9).
//
// The table is either in memory, in data, or read from the font's resource
// through src.
type glyf struct {
	loca []uint32 // [numGlyphs+1], offsets of the glyphs in the table
	data []byte
	src  io.ReaderAt
	size int64 // of the table
}

// numGlyphs returns the number of glyphs the table has offsets for, 0 for an
// absent table.
func (g glyf) numGlyphs() int {
	if len(g.loca) == 0 {
		return 0
	}
	return len(g.loca) - 1
}

// glyph parses [gid]. A glyph without an outline has loca[gid] ==
// loca[gid+1], and gives a zero Glyph. It returns false if gid is out of
// range, or if its offsets are outside the table, its record can't be read
// or doesn't parse: from a table [loadGlyf] checked, only for a font read
// lazily.
func (g glyf) glyph(gid gID) (tables.Glyph, bool) {
	if int(gid) >= g.numGlyphs() {
		return tables.Glyph{}, false
	}
	start, end := g.loca[gid], g.loca[gid+1]
	if start == end { // no outline
		return tables.Glyph{}, true
	}
	if start > end || int64(end) > g.size {
		return tables.Glyph{}, false
	}
	raw := g.data
	if g.src != nil {
		raw = make([]byte, end-start)
		if err := readFull(g.src, raw, int64(start)); err != nil {
			return tables.Glyph{}, false
		}
		start, end = 0, end-start
	}
	out, _, err := tables.ParseGlyph(raw[start:end])
	if err != nil {
		return tables.Glyph{}, false
	}
	return out, true
}

var (
	tagGlyf = ot.MustNewTag("glyf")
	tagLoca = ot.MustNewTag("loca")
	tagCOLR = ot.MustNewTag("COLR")
)

// loadGlyf loads the 'glyf' table of [ld] with its 'loca' offsets, if both
// are present and valid.
//
// Unless lazy, every glyph is parsed once here, and one that doesn't parse
// rejects the whole table, as when they were all kept parsed. With lazy, a
// glyph that doesn't parse is only missing.
//
// The table is kept in memory, except for a lazy colour font, one with a
// 'COLR' table: its glyphs are read from the loader's resource when they are
// used, and the second result is true. Their outlines are the layers of its
// colour glyphs, 4.7 MB of Segoe UI Emoji's 12.9 MB, while a text font then
// needs no open file. A compressed table is read into memory either way.
func loadGlyf(ld *ot.Loader, numGlyphs int, longLoca, lazy bool) (glyf, bool) {
	if !ld.HasTable(tagGlyf) {
		return glyf{}, false
	}
	locaRaw, _ := ld.RawTable(tagLoca)
	loca, err := tables.ParseLoca(locaRaw, numGlyphs, longLoca)
	if err != nil || len(loca) == 0 {
		return glyf{}, false
	}
	if lazy && ld.HasTable(tagCOLR) {
		if r, err := ld.TableReader(tagGlyf); err == nil {
			return glyf{loca: loca, src: r, size: r.Size()}, true
		}
	}
	raw, err := ld.RawTable(tagGlyf)
	if err != nil {
		return glyf{}, false
	}
	out := glyf{loca: loca, data: raw, size: int64(len(raw))}
	if !lazy {
		for gid := range out.numGlyphs() {
			if _, ok := out.glyph(gID(gid)); !ok {
				return glyf{}, false
			}
		}
	}
	return out, false
}

// inMemory returns g with its table in memory, reading it from [ld] if g
// reads it from the resource.
func (g glyf) inMemory(ld *ot.Loader) glyf {
	if g.src == nil {
		return g
	}
	raw, err := ld.RawTable(tagGlyf)
	if err != nil {
		return glyf{}
	}
	return glyf{loca: g.loca, data: raw, size: int64(len(raw))}
}
