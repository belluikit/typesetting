// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package emjc

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math/rand/v2"
	"testing"

	"github.com/belluikit/typesetting/internal/lzfse"
)

// record builds an emjc record: the 16-byte header, then payload. The fields
// at offsets 4 and 6 carry the values real records have.
func record(w, h, e int, payload []byte) []byte {
	b := make([]byte, headerSize, headerSize+len(payload))
	copy(b, magic)
	binary.LittleEndian.PutUint16(b[4:], 0x0100)
	binary.LittleEndian.PutUint16(b[6:], 0xA101)
	binary.LittleEndian.PutUint16(b[8:], uint16(w))
	binary.LittleEndian.PutUint16(b[10:], uint16(h))
	binary.LittleEndian.PutUint16(b[12:], uint16(e))
	return append(b, payload...)
}

// compressed builds a record whose payload is buf compressed with LZFSE.
func compressed(t testing.TB, w, h, e int, buf []byte) []byte {
	t.Helper()
	c, err := lzfse.Compress(buf)
	if err != nil {
		t.Fatal(err)
	}
	return record(w, h, e, c)
}

// workedExample is the decompressed buffer of a 2×3 image with a one-byte
// bias list, worked through by hand.
var workedExample = []byte{
	10, 20, 30, 40, 50, 60, // alpha
	2, 1, 4, // row predictors: left, select, average
	200, 3, 20, 60, 0, 7, 41, 4, 2, 6, 9, 0, 0, 248, 31, 241, 180, 40, // residuals
	5, // bias list: skip 1, level 1
}

func TestWorkedExample(t *testing.T) {
	h := header{width: 2, height: 3, biasLen: 1}
	if d := h.decompressedSize(); d != uint64(len(workedExample)) {
		t.Fatalf("D = %d, want %d", d, len(workedExample))
	}

	// The reconstructed (Y, P, Q) triples, as worked out by hand.
	wantV := [][3]int32{
		{100, -129, 10}, {130, -129, 7},
		{80, -127, 11}, {133, -133, 7},
		{80, -3, -4}, {-13, 23, 22},
	}
	var gotV [][3]int32
	err := reconstruct(h, workedExample, func(x, y int, v [3]int32) { gotV = append(gotV, v) })
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(gotV) != fmt.Sprint(wantV) {
		t.Fatalf("reconstructed triples\n got %v\nwant %v", gotV, wantV)
	}

	// Rounding the halves of negative values another way, which real
	// glyphs ruled out (see toRGB), would give
	// (31,105,159) (63,134,191) (12,86,138) (64,137,196) (80,78,82) and the
	// wrapped (245,255,222).
	want := []uint8{
		30, 105, 159, 10, 62, 134, 191, 20,
		11, 86, 138, 30, 63, 137, 196, 40,
		80, 78, 83, 50, 0, 0, 0, 60, // the last pixel is out of range and clamps
	}
	img, err := Decode(bytes.NewReader(compressed(t, 2, 3, 1, workedExample)))
	if err != nil {
		t.Fatal(err)
	}
	if got := img.(*image.NRGBA).Pix; !bytes.Equal(got, want) {
		t.Fatalf("pixels\n got %v\nwant %v", got, want)
	}
}

// TestSelectTieAndUp covers what the worked example leaves out: the up
// predictor on the first row (which predicts zero), the select predictor's
// tie (which picks the left neighbour), and a pixel with P ≥ 0 and Q < 0.
func TestSelectTieAndUp(t *testing.T) {
	buf := []byte{
		255, 128, 64, 0, // alpha
		3, 1, // up, select
		220, 0, 0, 240, 4, 4, // row 0: (110,0,0) (120,2,2), both predicted zero
		21, 12, 9, // (0,1): U (110,0,0) plus (−10,6,−4) = (100,6,−4)
		2, 2, 2, // (1,1): |100−110| = |120−110|, a tie, so L plus (1,1,1)
	}
	var gotV [][3]int32
	if err := reconstruct(header{width: 2, height: 2}, buf, func(x, y int, v [3]int32) { gotV = append(gotV, v) }); err != nil {
		t.Fatal(err)
	}
	wantV := [][3]int32{{110, 0, 0}, {120, 2, 2}, {100, 6, -4}, {101, 7, -3}} // U would give (121,3,3)
	if fmt.Sprint(gotV) != fmt.Sprint(wantV) {
		t.Fatalf("reconstructed triples\n got %v\nwant %v", gotV, wantV)
	}
	img, err := Decode(bytes.NewReader(compressed(t, 2, 2, 0, buf)))
	if err != nil {
		t.Fatal(err)
	}
	want := []uint8{110, 110, 110, 255, 120, 121, 118, 128, 105, 98, 99, 64, 106, 99, 99, 0}
	if got := img.(*image.NRGBA).Pix; !bytes.Equal(got, want) {
		t.Fatalf("pixels\n got %v\nwant %v", got, want)
	}
}

func TestColourTransform(t *testing.T) {
	for _, tc := range []struct{ y, p, q, r, g, b int32 }{
		{100, 0, 0, 100, 100, 100},
		{120, 2, 2, 120, 121, 118},
		{100, 6, -4, 105, 98, 99},
		{100, -129, 10, 30, 105, 159},
		{80, -3, -4, 80, 78, 83},
		{80, -3, -3, 79, 78, 82},
	} {
		r, g, b := toRGB(tc.y, tc.p, tc.q)
		if r != tc.r || g != tc.g || b != tc.b {
			t.Errorf("toRGB(%d, %d, %d) = (%d, %d, %d), want (%d, %d, %d)", tc.y, tc.p, tc.q, r, g, b, tc.r, tc.g, tc.b)
		}
	}
	// Every RGB triple survives the encoder's forward transform and back.
	for r := int32(0); r < 256; r += 3 {
		for g := int32(0); g < 256; g += 5 {
			for b := int32(0); b < 256; b += 7 {
				v := forward(r, g, b)
				if r2, g2, b2 := toRGB(v[0], v[1], v[2]); r2 != r || g2 != g || b2 != b {
					t.Fatalf("(%d,%d,%d) → %v → (%d,%d,%d)", r, g, b, v, r2, g2, b2)
				}
			}
		}
	}
}

// TestOutOfRangeClamps covers colours outside 0..255, which only malformed
// data produces. A predictor byte of 7 behaves as "none".
func TestOutOfRangeClamps(t *testing.T) {
	ys := []int32{300, 256, 255, 0, -1, -300, 511, -511}
	p := plane{w: len(ys), h: 1, preds: []byte{7}, alpha: make([]byte, len(ys))}
	var want []uint8
	for _, y := range ys {
		p.v = append(p.v, [3]int32{y, 0, 0}) // P = Q = 0, so R = G = B = Y
		c := uint8(min(max(y, 0), 255))
		want = append(want, c, c, c, 0)
	}
	buf, e, err := p.encode(nil)
	if err != nil {
		t.Fatal(err)
	}
	img, err := Decode(bytes.NewReader(compressed(t, p.w, p.h, e, buf)))
	if err != nil {
		t.Fatal(err)
	}
	if got := img.(*image.NRGBA).Pix; !bytes.Equal(got, want) {
		t.Fatalf("pixels\n got %v\nwant %v", got, want)
	}
}

// TestUnknownPredictorsPredictZero checks that every predictor byte above 4
// is accepted and predicts zero everywhere, like method 0.
func TestUnknownPredictorsPredictZero(t *testing.T) {
	// Row 1 decodes to its own residuals under "none"; any neighbour-based
	// prediction would add the non-zero values of row 0 or of (0,1).
	base := []byte{
		255, 255, 255, 255, // alpha
		0, 0, // predictors; row 1's is replaced below
		100, 20, 40, 120, 60, 80, // row 0: (50,10,20) (60,30,40)
		90, 10, 30, 70, 50, 20, // row 1: (45,5,15) (35,25,10)
	}
	want, err := Decode(bytes.NewReader(compressed(t, 2, 2, 0, base)))
	if err != nil {
		t.Fatal(err)
	}
	for m := 5; m < 256; m++ {
		buf := append([]byte(nil), base...)
		buf[5] = byte(m)
		img, err := Decode(bytes.NewReader(compressed(t, 2, 2, 0, buf)))
		if err != nil {
			t.Fatalf("predictor %d: %v", m, err)
		}
		if !bytes.Equal(img.(*image.NRGBA).Pix, want.(*image.NRGBA).Pix) {
			t.Fatalf("predictor %d decodes unlike predictor 0", m)
		}
	}
}

// plane is an image in the encoder's terms: the reconstructed (Y, P, Q)
// triple of every pixel, its alpha, and a predictor per row.
type plane struct {
	w, h  int
	alpha []byte
	preds []byte
	v     [][3]int32
}

// coverage counts the cases the encoder met, so a test can show its random
// images exercised what it claims they did.
type coverage struct {
	method      [6]int // 0..4, and 5 for any byte ≥ 5
	selectTie   int    // select with |L−UL| = |U−UL| and L ≠ U
	selectUp    int    // select choosing U
	level       [4]int // bias levels used
	longSkip    int    // bias gaps longer than one byte can skip
	edgeAverage int    // methods 1 and 4 falling back to one neighbour
}

// forward is the colour transform's inverse, written from the decoder's
// equations: P = R − B, t = B + P/2, Q = G − t, Y = t + Q/2, halvings
// rounding toward zero.
func forward(r, g, b int32) [3]int32 {
	p := r - b
	t := b + p/2
	q := g - t
	return [3]int32{t + q/2, p, q}
}

func absInt(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// prediction is the encoder's own reading of the per-row predictor table.
func (p *plane) prediction(x, y int, cov *coverage) [3]int32 {
	at := func(x, y int) [3]int32 { return p.v[y*p.w+x] }
	t := p.preds[y]
	if cov != nil {
		cov.method[min(t, 5)]++
	}
	switch {
	case t == 0 || t >= 5 || (x == 0 && y == 0):
		return [3]int32{}
	case t == 2:
		if x > 0 {
			return at(x-1, y)
		}
		return [3]int32{}
	case t == 3:
		if y > 0 {
			return at(x, y-1)
		}
		return [3]int32{}
	case x == 0: // methods 1 and 4 at the first column
		if cov != nil {
			cov.edgeAverage++
		}
		return at(x, y-1)
	case y == 0: // methods 1 and 4 on the first row
		if cov != nil {
			cov.edgeAverage++
		}
		return at(x-1, y)
	}
	l, u, ul := at(x-1, y), at(x, y-1), at(x-1, y-1)
	if t == 1 {
		dl, du := absInt(l[0]-ul[0]), absInt(u[0]-ul[0])
		if cov != nil && dl == du && l != u {
			cov.selectTie++
		}
		if dl < du {
			if cov != nil {
				cov.selectUp++
			}
			return u
		}
		return l
	}
	var a [3]int32
	for c := range a {
		a[c] = (l[c] + u[c] + 1) / 2
	}
	return a
}

// rowFits reports whether every residual of row y fits the format's range.
func (p *plane) rowFits(y int) bool {
	for x := 0; x < p.w; x++ {
		pr := p.prediction(x, y, nil)
		for c, v := range p.v[y*p.w+x] {
			if absInt(v-pr[c]) > 127+3*128 {
				return false
			}
		}
	}
	return true
}

// encode builds the decompressed buffer for p and returns it with the bias
// list's length.
func (p *plane) encode(cov *coverage) ([]byte, int, error) {
	n := p.w * p.h
	res := make([]byte, 0, 3*n)
	var list []byte
	pos := 0 // the sample the next bias byte's skip counts from
	for y := 0; y < p.h; y++ {
		for x := 0; x < p.w; x++ {
			pr := p.prediction(x, y, cov)
			for c, v := range p.v[y*p.w+x] {
				r := v - pr[c]
				m := absInt(r)
				if m > 127+3*128 {
					return nil, 0, fmt.Errorf("residual %d at (%d,%d) is out of range", r, x, y)
				}
				level := int32(0)
				if m > 127 {
					level = (m - 127 + 127) / 128 // the least level leaving m ≤ 127
				}
				m -= 128 * level
				b := byte(2 * m)
				if r < 0 {
					b |= 1
				}
				res = append(res, b)
				if level == 0 {
					continue
				}
				s := len(res) - 1
				for s-pos > 63 { // skip 63 with level 0 advances 64 samples
					list = append(list, 63<<2)
					pos += 64
					if cov != nil {
						cov.longSkip++
					}
				}
				list = append(list, byte((s-pos)<<2)|byte(level))
				pos = s + 1
				if cov != nil {
					cov.level[level]++
				}
			}
		}
	}
	buf := make([]byte, 0, 4*n+p.h+len(list))
	buf = append(buf, p.alpha...)
	buf = append(buf, p.preds...)
	buf = append(buf, res...)
	buf = append(buf, list...)
	return buf, len(list), nil
}

// randomImage returns random straight-alpha pixels of one of three kinds:
// noise, smooth gradients with occasional jumps, or a few flat colours (which
// make select ties common).
func randomImage(rng *rand.Rand) (w, h int, pix []uint8) {
	w, h = 1+rng.IntN(24), 1+rng.IntN(24)
	pix = make([]uint8, 4*w*h)
	kind := rng.IntN(3)
	palette := make([][4]uint8, 1+rng.IntN(3))
	for i := range palette {
		for c := range palette[i] {
			palette[i][c] = uint8(rng.IntN(256))
		}
	}
	var cur [4]int
	for i := 0; i < w*h; i++ {
		switch kind {
		case 0:
			for c := range cur {
				cur[c] = rng.IntN(256)
			}
		case 1:
			for c := range cur {
				if rng.IntN(40) == 0 {
					cur[c] = rng.IntN(256)
				} else {
					cur[c] = min(max(cur[c]+rng.IntN(9)-4, 0), 255)
				}
			}
		case 2:
			p := palette[rng.IntN(len(palette))]
			for c := range cur {
				cur[c] = int(p[c])
			}
		}
		for c := range cur {
			pix[4*i+c] = uint8(cur[c])
		}
	}
	return w, h, pix
}

func TestRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	methods := []byte{0, 1, 2, 3, 4, 5, 9, 200, 255}
	var cov coverage
	for iter := 0; iter < 600; iter++ {
		w, h, pix := randomImage(rng)
		p := plane{w: w, h: h, preds: make([]byte, h)}
		for i := 0; i < w*h; i++ {
			p.alpha = append(p.alpha, pix[4*i+3])
			p.v = append(p.v, forward(int32(pix[4*i]), int32(pix[4*i+1]), int32(pix[4*i+2])))
		}
		for y := range p.preds {
			p.preds[y] = methods[rng.IntN(len(methods))]
			if !p.rowFits(y) {
				p.preds[y] = 0 // |Y|, |P|, |Q| never pass 511, so "none" always fits
			}
		}
		buf, e, err := p.encode(&cov)
		if err != nil {
			t.Fatal(err)
		}
		img, err := Decode(bytes.NewReader(compressed(t, w, h, e, buf)))
		if err != nil {
			t.Fatalf("iteration %d (%d×%d): %v", iter, w, h, err)
		}
		if got := img.(*image.NRGBA).Pix; !bytes.Equal(got, pix) {
			t.Fatalf("iteration %d (%d×%d, predictors %v): pixels differ\n got %v\nwant %v", iter, w, h, p.preds, got, pix)
		}
	}
	// The random images must have reached every case they are meant to.
	for m, c := range cov.method {
		if c == 0 {
			t.Errorf("no pixel used predictor %d (5 = any byte ≥ 5)", m)
		}
	}
	for l := 1; l < 4; l++ {
		if cov.level[l] == 0 {
			t.Errorf("no residual used bias level %d", l)
		}
	}
	if cov.selectTie == 0 || cov.selectUp == 0 || cov.longSkip == 0 || cov.edgeAverage == 0 {
		t.Errorf("coverage gap: %+v", cov)
	}
	t.Logf("coverage: %+v", cov)
}

func TestDecodeConfig(t *testing.T) {
	cfg, err := DecodeConfig(bytes.NewReader(compressed(t, 2, 3, 1, workedExample)))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 2 || cfg.Height != 3 || cfg.ColorModel != color.NRGBAModel {
		t.Fatalf("config %+v", cfg)
	}
	// The largest accepted size needs only a header.
	cfg, err = DecodeConfig(bytes.NewReader(record(MaxSide, MaxSide, 0xFFFF, nil)))
	if err != nil || cfg.Width != MaxSide || cfg.Height != MaxSide {
		t.Fatalf("%d×%d: %+v, %v", MaxSide, MaxSide, cfg, err)
	}
}

func TestRegistered(t *testing.T) {
	rec := compressed(t, 2, 3, 1, workedExample)
	img, format, err := image.Decode(bytes.NewReader(rec))
	if err != nil || format != "emjc" {
		t.Fatalf("image.Decode: format %q, %v", format, err)
	}
	if img.Bounds() != image.Rect(0, 0, 2, 3) {
		t.Fatalf("bounds %v", img.Bounds())
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(rec))
	if err != nil || format != "emjc" || cfg.Width != 2 || cfg.Height != 3 {
		t.Fatalf("image.DecodeConfig: %+v, format %q, %v", cfg, format, err)
	}
}

func TestRejects(t *testing.T) {
	valid := compressed(t, 2, 3, 1, workedExample)
	withBias := func(b byte) []byte {
		buf := append([]byte(nil), workedExample...)
		buf[len(buf)-1] = b
		return compressed(t, 2, 3, 1, buf)
	}
	badMagic := append([]byte(nil), valid...)
	copy(badMagic, "emj2")
	badStream := append([]byte(nil), valid...)
	copy(badStream[headerSize:], "junk")

	for _, tc := range []struct {
		name   string
		data   []byte
		want   error
		header bool // DecodeConfig rejects it too
	}{
		{"empty", nil, ErrFormat, true},
		{"bad magic", badMagic, ErrFormat, true},
		{"short header", valid[:headerSize-1], ErrFormat, true},
		{"zero width", record(0, 3, 1, valid[headerSize:]), ErrSize, true},
		{"zero height", record(2, 0, 1, valid[headerSize:]), ErrSize, true},
		{"too wide", record(MaxSide+1, 1, 0, nil), ErrSize, true},
		{"too tall", record(1, MaxSide+1, 0, nil), ErrSize, true},
		{"largest header field values", record(0xFFFF, 0xFFFF, 0xFFFF, nil), ErrSize, true},
		{"no payload", valid[:headerSize], ErrData, false},
		{"truncated payload", valid[:len(valid)-5], ErrData, false},
		{"corrupt payload", badStream, ErrData, false},
		{"decompresses short", compressed(t, 2, 3, 1, workedExample[:len(workedExample)-1]), ErrData, false},
		{"decompresses long", compressed(t, 2, 3, 1, append(append([]byte(nil), workedExample...), 0)), ErrData, false},
		{"header claims more bias bytes", compressed(t, 2, 3, 2, workedExample), ErrData, false},
		{"bias index past the last sample", withBias(18<<2 | 1), ErrData, false},
		{"bias index far past the last sample", withBias(63<<2 | 3), ErrData, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img, err := Decode(bytes.NewReader(tc.data))
			if !errors.Is(err, tc.want) || img != nil {
				t.Errorf("Decode: %v, %v; want %v", img, err, tc.want)
			}
			_, err = DecodeConfig(bytes.NewReader(tc.data))
			if tc.header && !errors.Is(err, tc.want) {
				t.Errorf("DecodeConfig: %v; want %v", err, tc.want)
			}
			if !tc.header && err != nil {
				t.Errorf("DecodeConfig: %v; the header is valid", err)
			}
		})
	}

	// The bias list's last sample, 3N − 1, is in range.
	if _, err := Decode(bytes.NewReader(withBias(17<<2 | 1))); err != nil {
		t.Errorf("bias index 3N−1: %v", err)
	}
}

func FuzzDecode(f *testing.F) {
	f.Add(compressed(f, 2, 3, 1, workedExample))
	f.Add(record(2, 3, 1, workedExample)) // not compressed
	rng := rand.New(rand.NewPCG(3, 4))
	for range 4 {
		w, h, pix := randomImage(rng)
		p := plane{w: w, h: h, preds: make([]byte, h)}
		for i := 0; i < w*h; i++ {
			p.alpha = append(p.alpha, pix[4*i+3])
			p.v = append(p.v, forward(int32(pix[4*i]), int32(pix[4*i+1]), int32(pix[4*i+2])))
		}
		buf, e, err := p.encode(nil)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(compressed(f, w, h, e, buf))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		cfg, cfgErr := DecodeConfig(bytes.NewReader(data))
		img, err := Decode(bytes.NewReader(data))
		if err != nil {
			return
		}
		if cfgErr != nil {
			t.Fatalf("Decode succeeded where DecodeConfig failed: %v", cfgErr)
		}
		if b := img.Bounds(); b.Dx() != cfg.Width || b.Dy() != cfg.Height {
			t.Fatalf("bounds %v, config %d×%d", b, cfg.Width, cfg.Height)
		}
	})
}
