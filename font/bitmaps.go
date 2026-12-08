// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package font

import (
	"errors"
	"fmt"
	"io"
	"math"
	"sort"

	ot "github.com/belluikit/typesetting/font/opentype"
	"github.com/belluikit/typesetting/font/opentype/tables"
)

// strikeSizeMetrics returns the size of an sbix strike of [ppem].
func strikeSizeMetrics(ppem uint16, hori *tables.Hhea, avgWidth, upem uint16) (out BitmapSize) {
	out.XPpem, out.YPpem = ppem, ppem
	out.Height = mulDiv(uint16(hori.Ascender-hori.Descender+hori.LineGap), ppem, upem)

	inferBitmapWidth(&out, avgWidth, upem)

	return out
}

// ---------------------------- bitmap ----------------------------

// loadBitmap loads the bitmap location and data tables. With lazy, the data
// table is read on demand from the font's resource, and retains reports so.
func loadBitmap(ld *ot.Loader, tagLoc, tagData ot.Tag, lazy bool) (_ bitmap, retains bool, _ error) {
	raw, err := ld.RawTable(tagLoc)
	if err != nil {
		return nil, false, err
	}
	loc, _, err := tables.ParseCBLC(raw)
	if err != nil {
		return nil, false, err
	}
	if lazy {
		if r, err := ld.TableReader(tagData); err == nil && r.Size() <= math.MaxUint32 {
			bt, err := newBitmapData(loc, bitmapData{src: r, len: uint32(r.Size())}, false)
			return bt, err == nil && len(bt) > 0, err
		}
	}
	imageTable, err := ld.RawTable(tagData)
	if err != nil {
		return nil, false, err
	}
	bt, err := newBitmap(loc, imageTable)
	return bt, false, err
}

// CBLC/CBDT or EBLC/EBDT or BLOC/BDAT
type bitmap []bitmapStrike

// newBitmap returns the bitmap of the location table, its glyph records read
// from imageTable, every one of them parsed now to check it.
func newBitmap(table tables.EBLC, imageTable []byte) (bitmap, error) {
	if uint64(len(imageTable)) > math.MaxUint32 {
		return nil, errors.New("bitmap data table too large")
	}
	return newBitmapData(table, bitmapData{raw: imageTable, len: uint32(len(imageTable))}, true)
}

func newBitmapData(table tables.EBLC, data bitmapData, parseAll bool) (bitmap, error) {
	out := make(bitmap, len(table.BitmapSizes))
	for i, strike := range table.BitmapSizes {
		subtables := table.IndexSubTables[i]
		out[i] = bitmapStrike{
			subTables: make([]bitmapSubtable, len(subtables)),
			hori:      strike.Hori,
			vert:      strike.Vert,
			ppemX:     uint16(strike.PpemX),
			ppemY:     uint16(strike.PpemY),
		}
		for j, subtable := range subtables {
			var err error
			out[i].subTables[j], err = newBitmapSubtable(subtable, data, parseAll)
			if err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func (t bitmap) availableSizes(avgWidth, upem uint16) []BitmapSize {
	out := make([]BitmapSize, 0, len(t))
	for _, size := range t {
		v := size.sizeMetrics(avgWidth, upem)
		// only use strikes with valid PPEM values
		if v.XPpem == 0 || v.YPpem == 0 {
			continue
		}
		out = append(out, v)
	}
	return out
}

type bitmapStrike struct {
	subTables    []bitmapSubtable
	hori, vert   tables.SbitLineMetrics
	ppemX, ppemY uint16
}

// chooseStrike selects the best match for the given resolution.
// It returns nil only if the table is empty
func (bt bitmap) chooseStrike(xPpem, yPpem uint16) *bitmapStrike {
	if len(bt) == 0 {
		return nil
	}
	request := maxu16(xPpem, yPpem)
	if request == 0 {
		request = math.MaxUint16 // choose largest strike
	}
	var (
		bestIndex = 0
		bestPpem  = maxu16(bt[0].ppemX, bt[0].ppemY)
	)
	for i, s := range bt {
		ppem := maxu16(s.ppemX, s.ppemY)
		if request <= ppem && ppem < bestPpem || request > bestPpem && ppem > bestPpem {
			bestIndex = i
			bestPpem = ppem
		}
	}
	return &bt[bestIndex]
}

func (b *bitmapStrike) sizeMetrics(avgWidth, upem uint16) (out BitmapSize) {
	out.XPpem, out.YPpem = b.ppemX, b.ppemY
	ascender := int16(b.hori.Ascender)
	descender := int16(b.hori.Descender)

	maxBeforeBl := b.hori.MaxBeforeBL
	minAfterBl := b.hori.MinAfterBL

	/* Due to fuzzy wording in the EBLC documentation, we find both */
	/* positive and negative values for `descender'.  Additionally, */
	/* many fonts have both `ascender' and `descender' set to zero  */
	/* (which is definitely wrong).  MS Windows simply ignores all  */
	/* those values...  For these reasons we apply some heuristics  */
	/* to get a reasonable, non-zero value for the height.          */

	if descender > 0 {
		if minAfterBl < 0 {
			descender = -descender
		}
	} else if descender == 0 {
		if ascender == 0 {
			/* sanitize buggy ascender and descender values */
			if maxBeforeBl != 0 || minAfterBl != 0 {
				ascender = int16(maxBeforeBl)
				descender = int16(minAfterBl)
			} else {
				ascender = int16(out.YPpem)
				descender = 0
			}
		}
	}

	if h := ascender - descender; h > 0 {
		out.Height = uint16(h)
	} else {
		out.Height = out.YPpem
	}

	inferBitmapWidth(&out, avgWidth, upem)

	return out
}

func inferBitmapWidth(size *BitmapSize, avgWidth, upem uint16) {
	size.Width = uint16((uint32(avgWidth)*uint32(size.XPpem) + uint32(upem/2)) / uint32(upem))
}

// return nil when not found
func (b *bitmapStrike) findTable(glyph gID) *bitmapSubtable {
	for i, subtable := range b.subTables {
		if subtable.first <= glyph && glyph <= subtable.last {
			return &b.subTables[i]
		}
	}
	return nil
}

type bitmapSubtable struct {
	first       gID // First glyph ID of this range.
	last        gID // Last glyph ID of this range (inclusive).
	imageFormat uint16
	data        bitmapData // the data table: CBDT, EBDT or bdat
	index       bitmapIndex
}

// bitmapData is a bitmap data table, held in memory or read on demand from
// the font's resource.
type bitmapData struct {
	raw []byte      // the whole table, when it was read up front
	src io.ReaderAt // else where it is read from
	len uint32
}

// read returns the bytes [start, end) of the table, or false.
func (d bitmapData) read(start, end uint32) ([]byte, bool) {
	if start > end || end > d.len {
		return nil, false
	}
	if d.raw != nil {
		return d.raw[start:end], true
	}
	buf := make([]byte, end-start)
	if _, err := d.src.ReadAt(buf, int64(start)); err != nil && !(errors.Is(err, io.EOF) && end == d.len) {
		return nil, false
	}
	return buf, true
}

// bitmapIndex locates glyph records in the data table.
type bitmapIndex interface {
	// record returns where the record of glyph is in the data table, and for
	// the image formats that keep it in the index (5, 19), its metrics. A
	// glyph in the range with an empty record has start == end.
	record(glyph, first gID) (start, end uint32, metrics *tables.SmallGlyphMetrics, ok bool)
	// records calls fn for every record, to check them at load.
	records(fn func(start, end uint32) error) error
}

// image returns the glyph's metrics and image, read from the data table, or
// nil if the subtable has no record of it or the record can't be read. A
// glyph with an empty record (index formats 1 and 3) has an empty image.
func (subT *bitmapSubtable) image(glyph gID) *bitmapImage {
	start, end, metrics, ok := subT.index.record(glyph, subT.first)
	if !ok || glyph < subT.first || glyph > subT.last {
		return nil
	}
	if start == end && metrics == nil {
		return &bitmapImage{}
	}
	rec, ok := subT.data.read(start, end)
	if !ok {
		return nil
	}
	img, err := parseBitmapRecord(rec, subT.imageFormat, metrics)
	if err != nil {
		return nil
	}
	return &img
}

// metrics returns the glyph's metrics, reading at most the 5 bytes of a
// record that come before its image.
func (subT *bitmapSubtable) metrics(glyph gID) (tables.SmallGlyphMetrics, bool) {
	start, end, metrics, ok := subT.index.record(glyph, subT.first)
	if !ok || glyph < subT.first || glyph > subT.last {
		return tables.SmallGlyphMetrics{}, false
	}
	if metrics != nil {
		return *metrics, true
	}
	if start == end {
		return tables.SmallGlyphMetrics{}, true
	}
	// Formats 1, 2 and 17 start with small metrics; 18 with big metrics,
	// whose first 5 bytes are the same fields.
	head, ok := subT.data.read(start, min(end, start+5))
	if !ok || len(head) < 5 {
		return tables.SmallGlyphMetrics{}, false
	}
	return tables.SmallGlyphMetrics{
		Height: head[0], Width: head[1],
		BearingX: int8(head[2]), BearingY: int8(head[3]),
		Advance: head[4],
	}, true
}

type bitmapImage struct {
	image   []byte
	metrics tables.SmallGlyphMetrics
}

func newBitmapSubtable(header tables.BitmapSubtable, data bitmapData, parseAll bool) (bitmapSubtable, error) {
	out := bitmapSubtable{
		first:       header.FirstGlyph,
		last:        header.LastGlyph,
		imageFormat: header.ImageFormat,
		data:        data,
	}
	if header.ImageDataOffset > tables.Offset32(data.len) {
		return bitmapSubtable{}, errors.New("invalid bitmap table (EOF)")
	}
	base := uint32(header.ImageDataOffset)
	n := int(header.LastGlyph) - int(header.FirstGlyph) + 1
	if n <= 0 {
		return bitmapSubtable{}, errors.New("invalid bitmap subtable range")
	}

	var withMetrics bool // the record holds the metrics
	var indexFormat int
	switch index := header.IndexData.(type) {
	case tables.IndexData1:
		indexFormat = 1
		offsets := make([]uint32, len(index.SbitOffsets))
		for i, o := range index.SbitOffsets {
			offsets[i] = uint32(o)
		}
		out.index, withMetrics = indexOffsets{base: base, offsets: offsets}, true
	case tables.IndexData3:
		indexFormat = 3
		offsets := make([]uint32, len(index.SbitOffsets))
		for i, o := range index.SbitOffsets {
			offsets[i] = uint32(o)
		}
		out.index, withMetrics = indexOffsets{base: base, offsets: offsets}, true
	case tables.IndexData4:
		indexFormat = 4
		idx := indexGlyphOffsets{base: base, glyphs: make([]gID, len(index.GlyphArray)), offsets: make([]uint32, len(index.GlyphArray))}
		for i, pair := range index.GlyphArray {
			idx.glyphs[i], idx.offsets[i] = pair.GlyphID, uint32(pair.SbitOffset)
		}
		out.index, withMetrics = idx, true
	case tables.IndexData2:
		indexFormat = 2
		out.index = indexFixedSize{base: base, size: index.ImageSize, count: uint32(n), metrics: index.BigMetrics.SmallGlyphMetrics}
	case tables.IndexData5:
		indexFormat = 5
		out.index = indexGlyphsFixedSize{base: base, size: index.ImageSize, glyphs: index.GlyphIdArray, metrics: index.BigMetrics.SmallGlyphMetrics}
	default:
		return bitmapSubtable{}, errors.New("unsupported bitmap index format")
	}

	// Check every record now, as the table was checked when it was parsed
	// up front: its place in the data table, its image format and, with
	// parseAll, its contents. Formats 1 and 3 leave a glyph out with an empty
	// record, which isn't parsed.
	err := out.index.records(func(start, end uint32) error {
		if start > end || end > data.len {
			return fmt.Errorf("invalid bitmap data table (EOF for [%d,%d])", start, end)
		}
		if withMetrics && start == end {
			if _, ok := out.index.(indexGlyphOffsets); !ok {
				return nil
			}
		}
		if err := checkImageFormat(header.ImageFormat, withMetrics); err != nil {
			return err
		}
		if !parseAll {
			return nil
		}
		rec, _ := data.read(start, end)
		var m *tables.SmallGlyphMetrics
		if !withMetrics {
			m = &tables.SmallGlyphMetrics{}
		}
		_, err := parseBitmapRecord(rec, header.ImageFormat, m)
		return err
	})
	if err != nil {
		return bitmapSubtable{}, fmt.Errorf("invalid bitmap index format %d: %s", indexFormat, err)
	}
	return out, nil
}

// checkImageFormat reports whether the image format is one this package
// reads, for an index whose records hold their metrics or not.
func checkImageFormat(format uint16, withMetrics bool) error {
	if withMetrics {
		switch format {
		case 1, 2, 17, 18:
			return nil
		case 6, 7, 8, 9:
			return fmt.Errorf("valid but currently not implemented bitmap image format: %d", format)
		}
	} else {
		switch format {
		case 5, 19:
			return nil
		case 4:
			return fmt.Errorf("valid but currently not implemented bitmap image format: %d", format)
		}
	}
	return fmt.Errorf("unsupported bitmap image format: %d", format)
}

// parseBitmapRecord parses a glyph record of the image format. metrics is
// the index's, for formats 5 and 19, whose records have none.
func parseBitmapRecord(rec []byte, format uint16, metrics *tables.SmallGlyphMetrics) (bitmapImage, error) {
	switch format {
	case 1, 2:
		data, _, err := tables.ParseBitmapData1Or2(rec)
		return bitmapImage{metrics: data.SmallGlyphMetrics, image: data.Image}, err
	case 17:
		data, _, err := tables.ParseBitmapData17(rec)
		return bitmapImage{metrics: data.SmallGlyphMetrics, image: data.Image}, err
	case 18:
		data, _, err := tables.ParseBitmapData18(rec)
		return bitmapImage{metrics: data.SmallGlyphMetrics, image: data.Image}, err
	case 5:
		data, _, err := tables.ParseBitmapData5(rec)
		return bitmapImage{metrics: *metrics, image: data.Image}, err
	case 19:
		data, _, err := tables.ParseBitmapData19(rec)
		return bitmapImage{metrics: *metrics, image: data.Image}, err
	}
	return bitmapImage{}, fmt.Errorf("unsupported bitmap image format: %d", format)
}

// indexOffsets is index formats 1 and 3: an offset per glyph of the range,
// and one past the last.
type indexOffsets struct {
	base    uint32
	offsets []uint32
}

func (idx indexOffsets) record(gid, first gID) (uint32, uint32, *tables.SmallGlyphMetrics, bool) {
	i := int(gid) - int(first)
	if i < 0 || i+1 >= len(idx.offsets) {
		return 0, 0, nil, false
	}
	return idx.base + idx.offsets[i], idx.base + idx.offsets[i+1], nil, true
}

func (idx indexOffsets) records(fn func(start, end uint32) error) error {
	for i := 0; i+1 < len(idx.offsets); i++ {
		if err := fn(idx.base+idx.offsets[i], idx.base+idx.offsets[i+1]); err != nil {
			return err
		}
	}
	return nil
}

// indexGlyphOffsets is index format 4: the glyphs present, each with its
// offset, and one past the last.
type indexGlyphOffsets struct {
	base    uint32
	glyphs  []gID
	offsets []uint32
}

func (idx indexGlyphOffsets) record(gid, _ gID) (uint32, uint32, *tables.SmallGlyphMetrics, bool) {
	for i := 0; i+1 < len(idx.glyphs); i++ {
		if idx.glyphs[i] == gid {
			return idx.base + idx.offsets[i], idx.base + idx.offsets[i+1], nil, true
		}
	}
	return 0, 0, nil, false
}

func (idx indexGlyphOffsets) records(fn func(start, end uint32) error) error {
	for i := 0; i+1 < len(idx.offsets); i++ {
		if err := fn(idx.base+idx.offsets[i], idx.base+idx.offsets[i+1]); err != nil {
			return err
		}
	}
	return nil
}

// indexFixedSize is index format 2: every glyph of the range, records of
// one size and one set of metrics.
type indexFixedSize struct {
	base, size, count uint32
	metrics           tables.SmallGlyphMetrics
}

func (idx indexFixedSize) record(gid, first gID) (uint32, uint32, *tables.SmallGlyphMetrics, bool) {
	i := uint32(gid) - uint32(first)
	if gid < first || i >= idx.count {
		return 0, 0, nil, false
	}
	return idx.base + idx.size*i, idx.base + idx.size*(i+1), &idx.metrics, true
}

func (idx indexFixedSize) records(fn func(start, end uint32) error) error {
	for i := range idx.count {
		if err := fn(idx.base+idx.size*i, idx.base+idx.size*(i+1)); err != nil {
			return err
		}
	}
	return nil
}

// indexGlyphsFixedSize is index format 5: the glyphs present, sorted, with
// records of one size and one set of metrics.
type indexGlyphsFixedSize struct {
	base, size uint32
	glyphs     []gID
	metrics    tables.SmallGlyphMetrics
}

func (idx indexGlyphsFixedSize) record(gid, _ gID) (uint32, uint32, *tables.SmallGlyphMetrics, bool) {
	i, found := sort.Find(len(idx.glyphs), func(i int) int { return int(gid) - int(idx.glyphs[i]) })
	if !found {
		return 0, 0, nil, false
	}
	return idx.base + idx.size*uint32(i), idx.base + idx.size*uint32(i+1), &idx.metrics, true
}

func (idx indexGlyphsFixedSize) records(fn func(start, end uint32) error) error {
	for i := range uint32(len(idx.glyphs)) {
		if err := fn(idx.base+idx.size*i, idx.base+idx.size*(i+1)); err != nil {
			return err
		}
	}
	return nil
}

func maxu16(a, b uint16) uint16 {
	if a > b {
		return a
	}
	return b
}

func mulDiv(a, b, c uint16) uint16 {
	return uint16(uint32(a) * uint32(b) / uint32(c))
}
