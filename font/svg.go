// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package font

import (
	"bytes"
	"encoding/binary"
	"io"

	ot "github.com/belluikit/typesetting/font/opentype"
)

// svg is the 'SVG ' table: an index of documents, each covering a range of
// glyphs. A document is read when one of its glyphs asks for it.
//
// The table is either in memory, in data, or read from the font's resource
// through src. Only a face that already reads glyphs from its resource reads
// its documents from it (see [loadSvgTable]).
type svg struct {
	docs []svgDocument
	data []byte
	src  io.ReaderAt
}

type svgDocument struct {
	// The SVG document of each glyph must be written in an element with
	// id=glyphXXX.
	start  int64  // of the document, in the table
	length uint32 // of the document
	first  gID    // The first glyph ID in the range described by this index entry.
	last   gID    // The last glyph ID in the range described by this index entry. Must be >= startGlyphID.
}

// loadSvg reads the document index of the 'SVG ' table of [size] bytes in
// [src]. As when the table was parsed whole, a table too short for its
// index, or with a document outside of it, gives no documents.
func loadSvg(src io.ReaderAt, size int64) []svgDocument {
	var header [10]byte // version, Offset32 to the document list, reserved
	if size < int64(len(header)) || readFull(src, header[:], 0) != nil {
		return nil
	}
	list := int64(binary.BigEndian.Uint32(header[2:]))
	if list == 0 { // a null offset
		return nil
	}
	var count [2]byte
	if readFull(src, count[:], list) != nil {
		return nil
	}
	n := int64(binary.BigEndian.Uint16(count[:]))
	records := make([]byte, 12*n) // at most 768 KB
	if readFull(src, records, list+2) != nil {
		return nil
	}
	out := make([]svgDocument, n)
	for i := range out {
		r := records[12*i:]
		doc := svgDocument{
			first:  binary.BigEndian.Uint16(r),
			last:   binary.BigEndian.Uint16(r[2:]),
			start:  list + int64(binary.BigEndian.Uint32(r[4:])),
			length: binary.BigEndian.Uint32(r[8:]),
		}
		if doc.start+int64(doc.length) > size {
			return nil
		}
		out[i] = doc
	}
	return out
}

var tagSVG = ot.MustNewTag("SVG ")

// loadSvgTable loads the 'SVG ' table of [ld], if any. Unless [fromResource],
// the table is kept in memory. Otherwise documents are read from the loader's
// resource on demand. A compressed table is read into memory either way.
//
// newFont reads from the resource only for a lazy font that already does for
// other glyph data, a colour font, so an 'SVG ' table never keeps a file open
// by itself. A text font may have one: Source Code Pro has a 7 KB one.
func loadSvgTable(ld *ot.Loader, fromResource bool) svg {
	if !ld.HasTable(tagSVG) {
		return svg{}
	}
	if fromResource {
		if r, err := ld.TableReader(tagSVG); err == nil {
			return svg{docs: loadSvg(r, r.Size()), src: r}
		}
	}
	raw, err := ld.RawTable(tagSVG)
	if err != nil {
		return svg{}
	}
	return svg{docs: loadSvg(bytes.NewReader(raw), int64(len(raw))), data: raw}
}

// rawGlyphData returns the SVG document for [gid], or false.
func (s svg) rawGlyphData(gid gID) ([]byte, bool) {
	// binary search
	for i, j := 0, len(s.docs); i < j; {
		h := i + (j-i)/2
		entry := s.docs[h]
		if gid < entry.first {
			j = h
		} else if entry.last < gid {
			i = h + 1
		} else {
			return s.document(entry)
		}
	}
	return nil, false
}

// document returns the bytes of doc: a sub-slice of the table in memory, or
// read from the resource.
func (s svg) document(doc svgDocument) ([]byte, bool) {
	if s.src == nil {
		return s.data[doc.start : doc.start+int64(doc.length)], true
	}
	out := make([]byte, doc.length)
	if readFull(s.src, out, doc.start) != nil {
		return nil, false
	}
	return out, true
}
