// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package font

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"

	ot "github.com/belluikit/typesetting/font/opentype"
	"github.com/belluikit/typesetting/font/opentype/tables"
)

// sbix is the 'sbix' table: a list of strikes, each one indexing the glyph
// records (origin, graphic type and image) of one bitmap size.
//
// Only the strike headers and their glyph offsets are read when the table is
// loaded. A glyph's record is read from src when it is asked for, so a font
// whose images are not in memory (see [NewFontLazy]) costs a few kilobytes per
// strike rather than the size of the table: 182 MB for Apple Color Emoji.
type sbix struct {
	src     io.ReaderAt // the table; strike offsets are relative to its start
	strikes []sbixStrike
}

type sbixStrike struct {
	ppem, ppi uint16
	start     int64    // offset of the strike in the table
	offsets   []uint32 // [numGlyphs+1], from the start of the strike
}

// loadSbix reads the strike headers and glyph offsets of the 'sbix' table of
// [size] bytes in [src]. A table whose offsets point outside of it is
// rejected as a whole, as [tables.ParseSbix] does.
func loadSbix(src io.ReaderAt, size int64, numGlyphs int) (sbix, error) {
	var header [8]byte
	if err := readFull(src, header[:], 0); err != nil {
		return sbix{}, fmt.Errorf("reading sbix header: %s", err)
	}
	numStrikes := int64(binary.BigEndian.Uint32(header[4:]))
	// checked before allocating, so a lying count can't size a buffer
	if 8+4*numStrikes > size {
		return sbix{}, fmt.Errorf("reading sbix: %d strikes overflow the table (%d bytes)", numStrikes, size)
	}
	strikeOffsets := make([]byte, 4*numStrikes)
	if err := readFull(src, strikeOffsets, 8); err != nil {
		return sbix{}, fmt.Errorf("reading sbix strike offsets: %s", err)
	}

	out := sbix{src: src, strikes: make([]sbixStrike, numStrikes)}
	glyphOffsetsSize := 4 * int64(numGlyphs+1)
	for i := range out.strikes {
		start := int64(binary.BigEndian.Uint32(strikeOffsets[4*i:]))
		if start == 0 { // a null offset, kept as an empty strike
			continue
		}
		if start+4+glyphOffsetsSize > size {
			return sbix{}, fmt.Errorf("reading sbix: strike %d overflows the table", i)
		}
		raw := make([]byte, 4+glyphOffsetsSize)
		if err := readFull(src, raw, start); err != nil {
			return sbix{}, fmt.Errorf("reading sbix strike %d: %s", i, err)
		}
		offsets, err := tables.ParseLoca(raw[4:], numGlyphs, true)
		if err != nil {
			return sbix{}, fmt.Errorf("reading sbix strike %d: %s", i, err)
		}
		for g := range numGlyphs {
			glyphStart, glyphEnd := offsets[g], offsets[g+1]
			if glyphStart == glyphEnd { // no data
				continue
			}
			if glyphStart > glyphEnd {
				return sbix{}, fmt.Errorf("reading sbix strike %d: invalid offsets %d > %d", i, glyphStart, glyphEnd)
			}
			if start+int64(glyphEnd) > size {
				return sbix{}, fmt.Errorf("reading sbix strike %d: glyph %d ends past the table", i, g)
			}
		}
		out.strikes[i] = sbixStrike{
			ppem:    binary.BigEndian.Uint16(raw[0:]),
			ppi:     binary.BigEndian.Uint16(raw[2:]),
			start:   start,
			offsets: offsets,
		}
	}
	return out, nil
}

// readFull reads len(dst) bytes of src at offset.
func readFull(src io.ReaderAt, dst []byte, offset int64) error {
	n, err := src.ReadAt(dst, offset)
	if n == len(dst) {
		return nil // io.ReaderAt may report io.EOF along with a full read
	}
	if err == nil {
		err = io.ErrUnexpectedEOF
	}
	return err
}

// chooseStrike selects the best match for the given resolution.
// It returns nil only if the table is empty
func (sb sbix) chooseStrike(xPpem, yPpem uint16) *sbixStrike {
	if len(sb.strikes) == 0 {
		return nil
	}

	request := maxu16(xPpem, yPpem)
	if request == 0 {
		request = math.MaxUint16 // choose largest strike
	}

	var (
		bestIndex = 0
		bestPpem  = sb.strikes[0].ppem
	)
	for i, s := range sb.strikes {
		ppem := s.ppem
		if request <= ppem && ppem < bestPpem || request > bestPpem && ppem > bestPpem {
			bestIndex = i
			bestPpem = ppem
		}
	}
	return &sb.strikes[bestIndex]
}

func (sb sbix) availableSizes(horizontal *tables.Hhea, avgWidth, upem uint16) []BitmapSize {
	out := make([]BitmapSize, 0, len(sb.strikes))
	for _, size := range sb.strikes {
		v := strikeSizeMetrics(size.ppem, horizontal, avgWidth, upem)
		// only use strikes with valid PPEM values
		if v.XPpem == 0 || v.YPpem == 0 {
			continue
		}
		out = append(out, v)
	}
	return out
}

// glyph returns the record of [glyph] in [st], following 'dupe' records, or a
// zero value if there is none or it can't be read.
func (sb sbix) glyph(st *sbixStrike, glyph gID, recursionLevel int) tables.BitmapGlyphData {
	const maxRecursionLevel = 8

	if int(glyph)+1 >= len(st.offsets) {
		return tables.BitmapGlyphData{}
	}
	start, end := st.offsets[glyph], st.offsets[glyph+1]
	if start >= end { // no data; start > end is rejected by loadSbix
		return tables.BitmapGlyphData{}
	}
	raw := make([]byte, end-start)
	if err := readFull(sb.src, raw, st.start+int64(start)); err != nil {
		return tables.BitmapGlyphData{}
	}
	out, _, err := tables.ParseBitmapGlyphData(raw)
	if err != nil {
		return tables.BitmapGlyphData{}
	}
	if out.GraphicType == dupe {
		if len(out.Data) < 2 || recursionLevel > maxRecursionLevel {
			return tables.BitmapGlyphData{}
		}
		glyph = gID(binary.BigEndian.Uint16(out.Data))
		return sb.glyph(st, glyph, recursionLevel+1)
	}
	return out
}

var tagSbix = ot.MustNewTag("sbix")

// loadSbixTable loads the 'sbix' table of [ld], if any. With [lazy], glyph
// records are read from the loader's resource on demand, and the second
// result is true; a compressed table is read into memory either way.
func loadSbixTable(ld *ot.Loader, numGlyphs int, lazy bool) (sbix, bool) {
	if !ld.HasTable(tagSbix) {
		return sbix{}, false
	}
	if lazy {
		if r, err := ld.TableReader(tagSbix); err == nil {
			sb, err := loadSbix(r, r.Size(), numGlyphs)
			if err != nil {
				return sbix{}, false
			}
			return sb, len(sb.strikes) > 0
		}
	}
	raw, err := ld.RawTable(tagSbix)
	if err != nil {
		return sbix{}, false
	}
	sb, err := loadSbix(bytes.NewReader(raw), int64(len(raw)), numGlyphs)
	if err != nil {
		return sbix{}, false
	}
	return sb, false
}
