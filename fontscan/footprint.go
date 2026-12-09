package fontscan

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/belluikit/typesetting/font"
	ot "github.com/belluikit/typesetting/font/opentype"
	"github.com/belluikit/typesetting/font/opentype/tables"
)

// Location identifies where a font.Face is stored.
type Location = font.FontID

// Footprint is a condensed summary of the main information
// about a font, serving as a lightweight surrogate
// for the original font file.
type Footprint struct {
	// Location stores the adress of the font resource.
	Location Location

	// Family is the general nature of the font, like
	// "Arial"
	// Note that, for performance reason, we store the
	// normalized version of the family name.
	Family string

	// Runes is the set of runes supported by the font.
	Runes RuneSet

	// Scripts is the set of scripts deduced from [Runes]
	Scripts ScriptSet

	// Langs is the set of languages deduced from [Runes]
	Langs LangSet

	// Aspect precises the visual characteristics
	// of the font among a family, like "Bold Italic"
	Aspect font.Aspect

	// isUserProvided is set to true for fonts add manually to
	// a FontMap
	// User fonts will always be tried if no other fonts match,
	// and will have priority among font with same family name.
	//
	// This field is not serialized in the index, since it is always false
	// for system fonts.
	isUserProvided bool
}

func newFootprintFromFont(f *font.Font, location Location, md font.Description) (out Footprint) {
	out.Runes, out.Scripts, _ = newCoveragesFromCmap(f.Cmap, nil)
	out.Langs = newLangsetFromCoverage(out.Runes)
	out.Family = font.NormalizeFamily(md.Family)
	out.Aspect = md.Aspect
	out.Location = location
	out.isUserProvided = true
	return out
}

func newFootprintFromLoader(ld *ot.Loader, isUserProvided bool, buffer scanBuffer) (out Footprint, _ scanBuffer, err error) {
	raw := buffer.tableBuffer

	// since raw is shared, special car must be taken in the parsing order

	raw, _ = ld.RawTableTo(ot.MustNewTag("OS/2"), raw)
	fp := tables.FPNone
	if os2, _, err := tables.ParseOs2(raw); err != nil {
		fp = os2.FontPage()
	}

	// we can use the buffer since ProcessCmap do not keep any reference on
	// the input slice
	raw, err = ld.RawTableTo(ot.MustNewTag("cmap"), raw)
	if err != nil {
		return Footprint{}, buffer, err
	}
	tb, _, err := tables.ParseCmap(raw)
	if err != nil {
		return Footprint{}, buffer, err
	}
	cmap, _, err := font.ProcessCmap(tb, fp)
	if err != nil {
		return Footprint{}, buffer, err
	}

	out.Runes, out.Scripts, buffer.cmapBuffer = newCoveragesFromCmap(cmap, buffer.cmapBuffer) // ... and build the corresponding rune set

	out.Langs = newLangsetFromCoverage(out.Runes)

	desc, raw := font.Describe(ld, raw)
	out.Family = font.NormalizeFamily(desc.Family)
	out.Aspect = desc.Aspect
	out.isUserProvided = isUserProvided

	buffer.tableBuffer = raw

	return out, buffer, nil
}

// returns true for .ttf and .ttc font files
func (fp *Footprint) isTruetypeHint() bool {
	switch strings.ToLower(filepath.Ext(fp.Location.File)) {
	case ".ttf", ".ttc":
		return true
	default:
		return false
	}
}

// isMonoHint returns true if "mono" is included in the family name
// this is not very precise but much more efficient than using [font.Font.IsMonospace]
func (fp *Footprint) isMonoHint() bool {
	return strings.Contains(fp.Family, "mono")
}

// loadFromDisk assume the footprint location refers to the file system
func (fp *Footprint) loadFromDisk() (*font.Face, error) {
	location := fp.Location

	// Where files can be mapped, the face keeps its tables as slices of the
	// mapping rather than as copies on the heap, and keeps no file open (#22).
	if data, err := mapFile(location.File); err == nil {
		return loadFace(location, ot.NewSlicedResource(data), func() {})
	}

	file, err := os.Open(location.File)
	if err != nil {
		return nil, err
	}
	// If the face reads from file after loading, it does for as long as it
	// is used: the FontMap caches it, and the file is closed by its finalizer
	// once the face is unreachable.
	return loadFace(location, file, func() { file.Close() })
}

// loadFace loads the face at location from res, and calls release once the
// face is known not to read from res after loading.
func loadFace(location Location, res ot.Resource, release func()) (*font.Face, error) {
	loaders, err := ot.NewLoaders(res)
	if err != nil {
		release()
		return nil, err
	}

	if index := int(location.Index); len(loaders) <= index {
		release()
		// this should only happen if the font file as changed
		// since the last scan (very unlikely)
		return nil, fmt.Errorf("invalid font index in collection: %d >= %d", index, len(loaders))
	}

	// Lazily, so that a colour emoji font reads the image of a glyph when it
	// is drawn rather than its whole bitmap table ('sbix', 'CBDT') now (#7).
	ft, err := font.NewFontLazy(loaders[location.Index])
	if err != nil {
		release()
		return nil, fmt.Errorf("reading font at %s: %s", location.File, err)
	}
	if !ft.RetainsResource() {
		release()
	}

	return font.NewFace(ft), nil
}
