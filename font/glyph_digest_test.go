// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package font

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"runtime"
	"sort"
	"strings"
	"testing"

	ot "github.com/belluikit/typesetting/font/opentype"
	"github.com/belluikit/typesetting/font/opentype/tables"
	td "github.com/go-text/typesetting-utils/opentype"
)

// glyphDigests is the reference for what a face gives for every glyph of the
// 'glyf' and 'COLR' test fonts: one line per font and set of variation
// coordinates, with the number of glyphs hashed, how many of them have an
// outline and how many a colour paint, and a digest over them (see
// [digestGlyphs]). The code that parsed both tables up front, at commit
// d15f11c, wrote it, so the faces now reading glyphs on demand must give what
// that code gave (#9). TYPESETTING_PRINT_GLYPH_DIGESTS=1 prints the lines the
// current code computes, in this format.
//
// Five lines, of variable fonts away from their default coordinates, differ
// in the last bits of some coordinates between arm64 and amd64, whose
// floating-point arithmetic Go may compile differently (fused multiply-add):
// they are given for each, prefixed by GOARCH, as the same code computes
// them there.
const glyphDigests = `
bitmap/IBM3161-bitmap.otb default 57092 0 0 e7ed82f6d80dc14e
bitmap/cherry-10-r.otb default 192 192 0 37efe347531739d3
bitmap/simsun.ttc default 28905 28905 0 608580c490b97c57
cmap/Brushstroke-Plain.otf default 146 146 0 36c5e9e14a047ba2
collections/Courier.dfont default 1343 1343 0 42132b49aaa040ac
collections/msgothic.ttc default 22213 22213 0 44b0566a9e8fe2f8
color/CoralPixels-Regular.ttf default 5940 5940 335 b7fb2b56ad998779
color/NotoColorEmoji-Regular.ttf default 39775 39775 3845 b8672e7212bb6ce6
common/Commissioner-VF.ttf default 1123 1123 0 2b7d5b9ab243e0d2
arm64 common/Commissioner-VF.ttf max 1123 1123 0 22377caa19c30c27
amd64 common/Commissioner-VF.ttf max 1123 1123 0 cc97469bf76d6c52
arm64 common/Commissioner-VF.ttf half-min 1123 1123 0 4a9a11100af01915
amd64 common/Commissioner-VF.ttf half-min 1123 1123 0 1a928f0224bf358e
common/DejaVuSans.ttf default 6253 6253 0 c3769c8762db40a6
common/DejaVuSansMono.ttf default 3377 3377 0 048e6b63f01b07ec
common/Estedad-VF.ttf default 545 545 0 f9a82652f6dda517
common/Estedad-VF.ttf max 545 545 0 f82cc96ea0a2b589
arm64 common/Estedad-VF.ttf half-min 545 545 0 4e2044a8af5b7947
amd64 common/Estedad-VF.ttf half-min 545 545 0 c3f178a0ca00e0e4
common/FreeSerif.ttf default 8995 8995 0 9929bc022469ac42
common/Go-Mono-Bold-Italic.ttf default 666 666 0 7a471492da1a3cd3
common/LiberationMono-Italic.ttf default 674 674 0 b468d45c374de2f6
common/Mada-VF.ttf default 529 529 0 4cf1f9ce9394e7b3
common/Mada-VF.ttf max 529 529 0 f6c7cd9b428f86da
common/Mada-VF.ttf half-min 529 529 0 ac5519b16c329ed9
common/NotoSansArabic.ttf default 1637 1637 0 b1c1210aaafb634b
arm64 common/NotoSansArabic.ttf max 1637 1637 0 01265c86b6e1167e
amd64 common/NotoSansArabic.ttf max 1637 1637 0 5e9a29cfea991699
arm64 common/NotoSansArabic.ttf half-min 1637 1637 0 fd3e2af0f8f5d788
amd64 common/NotoSansArabic.ttf half-min 1637 1637 0 edce4af546223d48
common/NotoSansMongolian-Regular.ttf default 1887 1887 0 c7e5bdc4935eda76
common/NotoSansSymbols-Regular-Subsetted.ttf default 4825 4825 0 0db7a928a1509e50
common/Roboto-BoldItalic.ttf default 3359 3359 0 729d8497b405b158
common/Selawik-VF.ttf default 384 384 0 5eca3ef7381fe5df
common/Selawik-VF.ttf max 384 384 0 bc1f3e75fcbcc2ad
common/Selawik-VF.ttf half-min 384 384 0 45616d56c4319e3a
common/SourceSans-VF-HVAR.ttf default 3 3 0 f786f261e670a9cb
common/SourceSans-VF-HVAR.ttf max 3 3 0 82cbbc695a6cf75f
common/SourceSans-VF-HVAR.ttf half-min 3 3 0 f786f261e670a9cb
common/SourceSans-VF.ttf default 4 4 0 486e2dcf8a5fdd24
common/SourceSans-VF.ttf max 4 4 0 b0bee737e27f64c4
common/SourceSans-VF.ttf half-min 4 4 0 486e2dcf8a5fdd24
common/mplus-1p-regular.ttf default 8578 8578 0 e19035a205ba765f
common/open-sans-v15-latin-regular.woff default 221 221 0 10eee2e61ef9f9fa
morx/Eight.ttf default 8 8 0 f9641a8000f4112f
morx/Eighteen.ttf default 17 17 0 0e15dcc85bf5c048
morx/Eleven.ttf default 5 5 0 b908aa3abc9bf42f
morx/Forty.ttf default 10 10 0 668ab153016cd0ef
morx/Four.ttf default 30 30 0 5683649006ea3405
morx/Fourteen.ttf default 7 7 0 b64d0e9f9f93bcb4
morx/Fourtyone.ttf default 7 7 0 83c32408b2531e82
morx/Nine.ttf default 5 5 0 b908aa3abc9bf42f
morx/One.ttf default 10 10 0 91353db85184784a
morx/Seventeen.ttf default 7 7 0 b64d0e9f9f93bcb4
morx/Sixteen.ttf default 7 7 0 b64d0e9f9f93bcb4
morx/Ten.ttf default 5 5 0 b908aa3abc9bf42f
morx/Thirteen.ttf default 7 7 0 b64d0e9f9f93bcb4
morx/Thirtyeight.ttf default 10 10 0 668ab153016cd0ef
morx/Thirtyfive.ttf default 9 9 0 9d43a1ac92d0fa87
morx/Thirtyfour.ttf default 14 14 0 e140d3d9913ebc4d
morx/Thirtynine.ttf default 10 10 0 668ab153016cd0ef
morx/Thirtyone.ttf default 16 16 0 3b774557ee9acf62
morx/Thirtyseven.ttf default 10 10 0 668ab153016cd0ef
morx/Thirtysix.ttf default 7 7 0 b64d0e9f9f93bcb4
morx/Thirtythree.ttf default 4 4 0 ad5458dd7d431419
morx/Thirtytwo.ttf default 16 16 0 3b774557ee9acf62
morx/Three.ttf default 23 23 0 e69c861063032f91
morx/Twelve.ttf default 9 9 0 db15817e03d6d98c
morx/Twenty.ttf default 17 17 0 0e15dcc85bf5c048
morx/Twentyeight.ttf default 13 13 0 a639e7b67f7adc83
morx/Twentyfive.ttf default 17 17 0 0e15dcc85bf5c048
morx/Twentyfour.ttf default 7 7 0 b64d0e9f9f93bcb4
morx/Twentynine.ttf default 16 16 0 3b774557ee9acf62
morx/Twentyone.ttf default 17 17 0 0e15dcc85bf5c048
morx/Twentyseven.ttf default 11 11 0 d780ce9788abca8a
morx/Twentysix.ttf default 17 17 0 0e15dcc85bf5c048
morx/Twentythree.ttf default 7 7 0 b64d0e9f9f93bcb4
morx/Twentytwo.ttf default 17 17 0 0e15dcc85bf5c048
morx/Two.ttf default 30 30 0 878e4326570e4b4c
toys/3cmaps.ttc default 6 6 0 5fe4ea6f46271ac2
toys/Feat.ttf default 2 2 0 c3b65046787a887f
toys/GDEFCaretList3.ttf default 1165 1165 0 4b74b565a0006be6
toys/GDEFCaretList3.ttf max 1165 1165 0 c53168c8457eea22
toys/GDEFCaretList3.ttf half-min 1165 1165 0 e909cca4d5b7b978
toys/GVAR-no-HVAR.ttf default 13 13 0 021f1880351f17e1
toys/GVAR-no-HVAR.ttf max 13 13 0 ea1bdb6fa74b583a
toys/GVAR-no-HVAR.ttf half-min 13 13 0 6edca8b70d52fe5d
toys/KacstQurn.ttf default 960 960 0 1d7e79681a4b9f6f
toys/Kern2.ttf default 195 195 0 03a71bf328c35fa5
toys/Sbix1.ttf default 5 5 0 796fc4a2bff818df
toys/Sbix2.ttf default 2 2 0 c3b65046787a887f
toys/Sbix3.ttf default 5 5 0 796fc4a2bff818df
toys/Trak.ttf default 10 10 0 91353db85184784a
toys/Var1.ttf default 5 5 0 42cc7c4418aad510
toys/Var1.ttf max 5 5 0 c248bd611cfa0223
toys/Var1.ttf half-min 5 5 0 eeb3d54128123b54
toys/chromacheck-svg.ttf default 3 3 0 52b3db7fbc65ce8f
toys/gpos/GPOSCursive.ttf default 11 11 0 a8793509854cf6a9
toys/gsub/GSUBChainedContext2.ttf default 12 12 0 3099ad6286ab85dc
toys/gsub/GSUBLigature.ttf default 49 49 0 5860e1eb2522fa54
toys/segments.ttf default 10 10 0 7bcd1c582ce92fb4
`

// digestGlyphs hashes, for every glyph of face: its outline, extents,
// advances and vertical origin; and, for a colour glyph, its whole paint
// graph, with the layers of each PaintColrLayers resolved, and its clip box.
// It returns the number of glyphs hashed, of outlines and of colour glyphs
// among them, and the digest.
func digestGlyphs(face *Face) (n, outlines, colour int, digest string) {
	h := sha256.New()
	n = face.nGlyphs
	for g := range n {
		hasOutline, hasColour := digestGlyph(h, face, GID(g))
		if hasOutline {
			outlines++
		}
		if hasColour {
			colour++
		}
	}
	return n, outlines, colour, fmt.Sprintf("%x", h.Sum(nil)[:8])
}

// digestGlyph writes to h what digestGlyphs hashes for gid, and reports
// whether gid has an outline and a colour paint.
func digestGlyph(h hash.Hash, face *Face, gid GID) (outline, colour bool) {
	fmt.Fprintf(h, "%d ", gid)
	if out, ok := face.GlyphDataOutline(gid); ok {
		fmt.Fprintf(h, "outline %v ", out.Segments)
		outline = true
	}
	ext, ok := face.GlyphExtents(gid)
	fmt.Fprintf(h, "extents %v %v ", ext, ok)
	fmt.Fprintf(h, "advance %v %v ", face.HorizontalAdvance(gid), face.VerticalAdvance(gid))
	x, y := face.GlyphVOrigin(gid)
	fmt.Fprintf(h, "vorigin %v %v ", x, y)
	if face.COLR != nil {
		if paint, ok := face.COLR.Search(tables.GlyphID(gid)); ok {
			fmt.Fprint(h, "colr ")
			colour = true
			digestPaint(h, face.COLR, paint, 0)
		}
		if box, ok := face.COLR.ClipList.Search(tables.GlyphID(gid)); ok {
			fmt.Fprintf(h, "clip %#v ", box)
		}
	}
	fmt.Fprintln(h)
	return outline, colour
}

// digestPaint hashes paint and, for a PaintColrLayers, the layers it
// resolves to, recursively. A PaintColrGlyph is hashed as its glyph ID: that
// glyph's own graph is hashed as the glyph's.
func digestPaint(h hash.Hash, colr *tables.COLR1, paint tables.PaintTable, depth int) {
	fmt.Fprintf(h, "%#v ", paint)
	layers, ok := paint.(tables.PaintColrLayers)
	if !ok || depth > 8 {
		return
	}
	resolved, err := colr.LayerList.Resolve(layers)
	if err != nil {
		fmt.Fprintf(h, "error %s ", err)
		return
	}
	fmt.Fprint(h, "[ ")
	for _, layer := range resolved {
		digestPaint(h, colr, layer, depth+1)
	}
	fmt.Fprint(h, "] ")
}

// glyphDigestFonts returns the test fonts with a 'glyf' or 'COLR' table, by
// their path in typesetting-utils.
func glyphDigestFonts(t *testing.T) []string {
	t.Helper()
	var out []string
	err := fs.WalkDir(td.Files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := td.Files.ReadFile(path)
		if err != nil {
			return err
		}
		lds, err := ot.NewLoaders(bytes.NewReader(raw))
		if err != nil || len(lds) == 0 {
			return nil // not a font
		}
		if lds[0].HasTable(ot.MustNewTag("glyf")) || lds[0].HasTable(ot.MustNewTag("COLR")) {
			out = append(out, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// glyphDigestLines computes the lines of glyphDigests for the first face of
// the font at path: one at the default coordinates and, for a variable font,
// one with every axis at its maximum and one with every axis halfway to its
// minimum.
func glyphDigestLines(t *testing.T, path string, load func(*ot.Loader) (*Font, error)) []string {
	t.Helper()
	raw, err := td.Files.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lds, err := ot.NewLoaders(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	ft, err := load(lds[0])
	if err != nil {
		t.Fatalf("%s: %s", path, err)
	}
	var out []string
	digest := func(name string, coords []VarCoord) {
		face := NewFace(ft)
		face.SetCoords(coords)
		n, outlines, colour, d := digestGlyphs(face)
		out = append(out, fmt.Sprintf("%s %s %d %d %d %s", path, name, n, outlines, colour, d))
	}
	digest("default", nil)
	if axes := len(ft.fvar); axes != 0 {
		maxi, half := make([]VarCoord, axes), make([]VarCoord, axes)
		for i := range maxi {
			maxi[i], half[i] = 1<<14, -1<<13
		}
		digest("max", maxi)
		digest("half-min", half)
	}
	return out
}

// Every glyph of every 'glyf' and 'COLR' test font gives what it gave when
// both tables were parsed up front, through both constructors (#9).
func TestGlyphsMatchUpFrontParse(t *testing.T) {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skipf("no reference for %s", runtime.GOARCH)
	}
	want := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(glyphDigests), "\n") {
		if arch, rest, ok := strings.Cut(line, " "); ok && (arch == "amd64" || arch == "arm64") {
			if arch != runtime.GOARCH {
				continue
			}
			line = rest
		}
		want[line] = true
	}
	print := os.Getenv("TYPESETTING_PRINT_GLYPH_DIGESTS") != ""

	fonts := glyphDigestFonts(t)
	if len(fonts) < 70 {
		t.Fatalf("expected the 74 'glyf' and 2 'COLR' test fonts, found %d", len(fonts))
	}
	seen := 0
	for _, path := range fonts {
		for _, load := range []struct {
			name string
			fn   func(*ot.Loader) (*Font, error)
		}{{"NewFont", NewFont}, {"NewFontLazy", NewFontLazy}} {
			for _, line := range glyphDigestLines(t, path, load.fn) {
				if print && load.name == "NewFont" {
					fmt.Println(line)
				}
				if !want[line] {
					t.Errorf("%s: %s is not in glyphDigests", load.name, line)
				} else {
					seen++
				}
			}
		}
	}
	// every reference line was computed, by both constructors
	if seen != 2*len(want) {
		t.Errorf("matched %d lines, expected %d (each of the %d reference lines twice)", seen, 2*len(want), len(want))
	}
}
