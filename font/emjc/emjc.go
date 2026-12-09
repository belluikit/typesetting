// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

// Package emjc decodes emjc images, Apple's compressed bitmap format for the
// glyphs of an OpenType sbix table. Apple Color Emoji uses it on iOS and
// iPadOS in place of PNG.
//
// The data this package reads is the image data of one sbix glyph record: it
// starts with the four bytes "emj1", after the record's origin offsets and
// graphic type tag have been stripped. It is a 16-byte header followed by one
// LZFSE stream. Decompressed, the stream holds an alpha plane, one predictor
// byte per row, three residual bytes per pixel and a short list of biases that
// widen selected residuals. Each pixel's three components are predicted from
// its left and upper neighbours and then turned into red, green and blue by a
// reversible lifting transform.
//
// Font files may be hostile, so the decoder checks every size before it
// allocates anything, caps images at [MaxSide] pixels on each side, never
// decompresses more bytes than the header accounts for, and reports malformed
// data as an error rather than panicking.
//
// Importing the package registers the format with the image package under the
// name "emjc", so [image.Decode] recognises it.
package emjc

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"

	"github.com/belluikit/typesetting/internal/lzfse"
)

const (
	// magic is the first four bytes of every emjc image.
	magic = "emj1"

	// headerSize is the length of the fixed header before the LZFSE stream.
	headerSize = 16

	// MaxSide is the largest width or height Decode and DecodeConfig accept.
	// Emoji bitmaps are a few hundred pixels per side; the cap keeps a
	// hostile header from requesting gigabytes.
	MaxSide = 4096
)

// Errors returned by Decode and DecodeConfig. Decode wraps them with detail,
// so compare with errors.Is.
var (
	// ErrFormat reports data that does not start with the emj1 magic or is
	// shorter than the header.
	ErrFormat = errors.New("emjc: not an emjc image")

	// ErrSize reports a width or height of zero or above MaxSide.
	ErrSize = errors.New("emjc: unsupported image size")

	// ErrData reports a payload that does not decompress to exactly the
	// size the header implies, or whose bias list is malformed.
	ErrData = errors.New("emjc: corrupt image data")
)

func init() {
	image.RegisterFormat("emjc", magic, Decode, DecodeConfig)
}

// header holds the fields of the 16-byte header that decoding uses. The
// fields at offsets 4, 6 and 14 have no known meaning and are ignored.
type header struct {
	width, height int
	biasLen       int // length E of the bias list at the end of the buffer
}

// pixels returns N, the number of pixels.
func (h header) pixels() int { return h.width * h.height }

// decompressedSize returns D = 4N + H + E, the exact size the LZFSE stream
// must produce. parseHeader has bounded width and height, so this fits an int
// even on a 32-bit platform; it is computed in uint64 regardless.
func (h header) decompressedSize() uint64 {
	n := uint64(h.width) * uint64(h.height)
	return 4*n + uint64(h.height) + uint64(h.biasLen)
}

// parseHeader validates the magic and the dimensions of a header of at least
// headerSize bytes.
func parseHeader(b []byte) (header, error) {
	if len(b) < headerSize {
		return header{}, fmt.Errorf("%w: %d bytes, the header alone is %d", ErrFormat, len(b), headerSize)
	}
	if string(b[:4]) != magic {
		return header{}, fmt.Errorf("%w: magic %q", ErrFormat, b[:4])
	}
	h := header{
		width:   int(binary.LittleEndian.Uint16(b[8:])),
		height:  int(binary.LittleEndian.Uint16(b[10:])),
		biasLen: int(binary.LittleEndian.Uint16(b[12:])),
	}
	if h.width == 0 || h.height == 0 || h.width > MaxSide || h.height > MaxSide {
		return header{}, fmt.Errorf("%w: %d×%d (each side must be 1 to %d)", ErrSize, h.width, h.height, MaxSide)
	}
	return h, nil
}

// readHeader reads and validates the header from r.
func readHeader(r io.Reader) (header, error) {
	var b [headerSize]byte
	n, err := io.ReadFull(r, b[:])
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		return header{}, fmt.Errorf("%w: %d bytes, the header alone is %d", ErrFormat, n, headerSize)
	}
	if err != nil {
		return header{}, err
	}
	return parseHeader(b[:])
}

// DecodeConfig returns the dimensions and colour model of an emjc image,
// reading only its 16-byte header.
func DecodeConfig(r io.Reader) (image.Config, error) {
	h, err := readHeader(r)
	if err != nil {
		return image.Config{}, err
	}
	return image.Config{ColorModel: color.NRGBAModel, Width: h.width, Height: h.height}, nil
}

// Decode decodes an emjc image. The result is an *image.NRGBA: emjc stores
// colour that is not premultiplied by alpha.
func Decode(r io.Reader) (image.Image, error) {
	h, err := readHeader(r)
	if err != nil {
		return nil, err
	}
	// The LZFSE stream has no length field of its own and runs to the end
	// of the record. Read at most a generous bound past the decompressed
	// size: no sane stream for D bytes is larger, and bytes after the
	// stream's end marker are ignored anyway, so a reader that never ends
	// cannot make Decode buffer without limit.
	d := h.decompressedSize()
	limit := int64(2*d + 1<<20)
	payload, err := io.ReadAll(io.LimitReader(r, limit))
	if err != nil {
		return nil, err
	}
	img, err := decode(h, payload)
	if err != nil {
		return nil, err // not img: a nil *image.NRGBA is a non-nil image.Image
	}
	return img, nil
}

// decode decompresses payload and reconstructs the image h describes.
func decode(h header, payload []byte) (*image.NRGBA, error) {
	d := h.decompressedSize()
	// The limit is exactly D: a stream that would expand further fails
	// inside the decompressor before it produces more than D bytes.
	buf, err := lzfse.DecompressLimit(payload, int(d))
	if errors.Is(err, lzfse.ErrTooLarge) {
		return nil, fmt.Errorf("%w: payload decompresses to more than the %d bytes the header implies", ErrData, d)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrData, err)
	}
	if uint64(len(buf)) != d {
		return nil, fmt.Errorf("%w: payload decompresses to %d bytes, the header implies %d", ErrData, len(buf), d)
	}

	img := image.NewNRGBA(image.Rect(0, 0, h.width, h.height))
	alpha := buf[:h.pixels()]
	err = reconstruct(h, buf, func(x, y int, v [3]int32) {
		r, g, b := toRGB(v[0], v[1], v[2])
		o := y*img.Stride + 4*x
		img.Pix[o+0] = toByte(r)
		img.Pix[o+1] = toByte(g)
		img.Pix[o+2] = toByte(b)
		img.Pix[o+3] = alpha[y*h.width+x]
	})
	if err != nil {
		return nil, err
	}
	return img, nil
}

// reconstruct undoes the prediction over buf, the decompressed buffer of
// exactly h.decompressedSize() bytes, calling pixel with the reconstructed
// (Y, P, Q) triple of every pixel in raster order.
func reconstruct(h header, buf []byte, pixel func(x, y int, v [3]int32)) error {
	n := h.pixels()
	predictors := buf[n : n+h.height]
	residuals := buf[n+h.height : 4*n+h.height]
	bias := newBiasReader(buf[4*n+h.height:], 3*n)
	if err := bias.check(); err != nil {
		return err
	}

	// Prediction reads only the current and the previous row of
	// reconstructed values, three per pixel.
	stride := 3 * h.width
	prev := make([]int32, stride)
	cur := make([]int32, stride)
	sample := 0
	for y := 0; y < h.height; y++ {
		method := predictors[y]
		for x := 0; x < h.width; x++ {
			i := 3 * x
			pred := predict(method, x, y, cur, prev, i)
			var v [3]int32
			for c := range v {
				v[c] = pred[c] + residual(residuals[sample], bias.next(sample))
				sample++
			}
			copy(cur[i:i+3], v[:])
			pixel(x, y, v)
		}
		prev, cur = cur, prev
	}
	return nil
}

// biasReader walks the bias list alongside the samples. The list assigns a
// bias to selected samples by skips from a position that only increases, so
// it can be consumed in step with the samples, in raster order, without a
// per-sample table.
type biasReader struct {
	list    []byte
	samples int // 3N, the number of samples
	pos     int // sample the next list byte's skip counts from
	at      int // sample the pending entry applies to, or -1 when none
	level   int32
	overran bool // an entry pointed at or past sample 3N
}

func newBiasReader(list []byte, samples int) *biasReader {
	b := &biasReader{list: list, samples: samples, at: -1}
	b.advance()
	return b
}

// advance loads the next list entry. An entry whose position falls at or past
// the last sample ends the list.
func (b *biasReader) advance() {
	b.at = -1
	if len(b.list) == 0 {
		return
	}
	v := b.list[0]
	b.list = b.list[1:]
	p := b.pos + int(v>>2)
	if p >= b.samples {
		b.list = nil
		b.overran = true
		return
	}
	b.at, b.level = p, int32(v&3)
	b.pos = p + 1
}

// next returns the bias of sample s. Samples must be asked for in increasing
// order.
func (b *biasReader) next(s int) int32 {
	if b.at != s {
		return 0
	}
	k := 128 * b.level
	b.advance()
	return k
}

// check rejects a bias list with an entry that points at or past sample 3N,
// a sample that does not exist.
func (b *biasReader) check() error {
	// Walk a copy, so the reader itself stays at the start.
	c := *b
	for c.at >= 0 {
		c.advance()
	}
	if c.overran {
		return fmt.Errorf("%w: bias list points past the last of %d samples", ErrData, b.samples)
	}
	return nil
}

// residual decodes a residual byte v with bias k: the low bit is the sign and
// the upper seven bits plus the bias are the magnitude.
func residual(v byte, k int32) int32 {
	m := int32(v>>1) + k
	if v&1 != 0 {
		return -m
	}
	return m
}

// predict returns the predicted triple of pixel (x, y) under the row's
// method. cur and prev hold the reconstructed values of the current and the
// previous row; i is the pixel's offset in them.
//
// Methods 1 (select) and 4 (average) fall back to the one available neighbour
// at the image's edges; methods 2 (left) and 3 (up) predict zero when their
// neighbour is missing. Method 0 and every unknown method predict zero.
func predict(method byte, x, y int, cur, prev []int32, i int) [3]int32 {
	var p [3]int32
	hasL, hasU := x > 0, y > 0
	switch method {
	case 1, 4:
		switch {
		case hasL && hasU:
			l, u, ul := cur[i-3:i], prev[i:i+3], prev[i-3:i]
			if method == 1 {
				src := l
				if abs(l[0]-ul[0]) < abs(u[0]-ul[0]) {
					src = u
				}
				copy(p[:], src)
			} else {
				for c := range p {
					p[c] = (l[c] + u[c] + 1) / 2 // Go's / truncates toward zero
				}
			}
		case hasL:
			copy(p[:], cur[i-3:i])
		case hasU:
			copy(p[:], prev[i:i+3])
		}
	case 2:
		if hasL {
			copy(p[:], cur[i-3:i])
		}
	case 3:
		if hasU {
			copy(p[:], prev[i:i+3])
		}
	}
	return p
}

func abs(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// toRGB turns a reconstructed triple (Y, P, Q) into red, green and blue. It
// is the inverse of the lossless YCoCg-R transform, with P the orange
// chroma (red minus blue) and Q the green chroma, and every halving
// rounding toward zero:
//
//	t = Y − Q/2,  G = Q + t,  B = t − P/2,  R = B + P
//
// Decoded this way, the visible pixels of real Apple Color Emoji glyphs match
// the PNG versions of the same glyphs exactly. Halvings that round negative
// values any other way leave many pixels one level off.
func toRGB(y, p, q int32) (r, g, b int32) {
	t := y - q/2 // Go's / truncates toward zero
	g = q + t
	b = t - p/2
	r = b + p
	return r, g, b
}

// toByte clamps a colour value to 0..255. Well-formed images stay in that
// range; only malformed data reaches outside it.
func toByte(v int32) uint8 {
	return uint8(min(max(v, 0), 255))
}
