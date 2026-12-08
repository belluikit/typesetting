// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package opentype

import (
	"bytes"
	"io"
	"testing"

	tu "github.com/belluikit/typesetting/testutils"
	td "github.com/go-text/typesetting-utils/opentype"
)

// TableReader reads the same bytes as RawTable for every table of an
// uncompressed font, without copying them up front.
func TestTableReaderMatchesRawTable(t *testing.T) {
	file, err := td.Files.ReadFile("common/Roboto-BoldItalic.ttf")
	tu.AssertNoErr(t, err)
	ld, err := NewLoader(bytes.NewReader(file))
	tu.AssertNoErr(t, err)
	for _, tag := range ld.Tables() {
		raw, err := ld.RawTable(tag)
		tu.AssertNoErr(t, err)
		r, err := ld.TableReader(tag)
		tu.AssertNoErr(t, err)
		got, err := io.ReadAll(r)
		tu.AssertNoErr(t, err)
		tu.AssertC(t, bytes.Equal(got, raw), tag.String())
	}
	_, err = ld.TableReader(MustNewTag("sbix"))
	tu.Assert(t, err != nil) // missing
}

// A compressed WOFF table has no range in the file to read from.
func TestTableReaderRefusesCompressedTables(t *testing.T) {
	file, err := td.Files.ReadFile("common/open-sans-v15-latin-regular.woff")
	tu.AssertNoErr(t, err)
	ld, err := NewLoader(bytes.NewReader(file))
	tu.AssertNoErr(t, err)
	compressed := 0
	for tag, s := range ld.tables {
		_, err := ld.TableReader(tag)
		if s.length != 0 && s.length < s.zLength {
			tu.AssertC(t, err != nil, tag.String())
			compressed++
		}
	}
	tu.Assert(t, compressed > 0)
}

// A table whose directory entry runs past the end of the resource is
// refused, so a reader never stands for bytes that are not there.
func TestTableReaderRefusesRangesPastTheResource(t *testing.T) {
	file, err := td.Files.ReadFile("common/Roboto-BoldItalic.ttf")
	tu.AssertNoErr(t, err)
	ld, err := NewLoader(bytes.NewReader(file))
	tu.AssertNoErr(t, err)
	tag := MustNewTag("glyf")
	s := ld.tables[tag]
	s.length = uint32(len(file)) // starts inside, ends past the end
	ld.tables[tag] = s
	_, err = ld.TableReader(tag)
	tu.Assert(t, err != nil)
}
