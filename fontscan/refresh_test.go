package fontscan

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	tu "github.com/belluikit/typesetting/testutils"
)

// A refresh that finds no font file changed uses the cached index as it is:
// it neither loads a font to check the index again nor rewrites the cache
// file. Both cost tens of MB on a system with many fonts, on every launch.
func TestRefreshUnchangedLeavesCacheAlone(t *testing.T) {
	logger := log.New(io.Discard, "", 0)
	fonts, cache := t.TempDir(), filepath.Join(t.TempDir(), "index.cache")
	copyFile(t, filepath.Join("..", "font", "testdata", "Amiri-Regular.ttf"), filepath.Join(fonts, "font1.ttf"))

	first, err := refreshFontsIndex(logger, cache, []string{fonts})
	tu.AssertNoErr(t, err)
	if len(first) != 1 {
		t.Fatalf("first refresh: %d files, want 1", len(first))
	}

	// Mark the cache file, so a rewrite shows as a new modification time.
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	tu.AssertNoErr(t, os.Chtimes(cache, past, past))
	written := func() bool {
		info, err := os.Stat(cache)
		tu.AssertNoErr(t, err)
		return !info.ModTime().Equal(past)
	}

	second, err := refreshFontsIndex(logger, cache, []string{fonts})
	tu.AssertNoErr(t, err)
	if err := assertFontsetEquals(first.flatten(), second.flatten()); err != nil {
		t.Fatalf("unchanged refresh returned another index: %s", err)
	}
	if written() {
		t.Fatal("the cache file was rewritten though no font changed")
	}

	// A font that is added, changed or removed is written back.
	for _, step := range []struct {
		name   string
		change func()
		files  int
	}{
		{"added", func() {
			copyFile(t, filepath.Join("..", "font", "testdata", "Roboto-Regular.ttf"), filepath.Join(fonts, "font2.ttf"))
		}, 2},
		{"changed", func() {
			later := time.Now().Add(time.Minute)
			tu.AssertNoErr(t, os.Chtimes(filepath.Join(fonts, "font1.ttf"), later, later))
		}, 2},
		{"removed", func() { tu.AssertNoErr(t, os.Remove(filepath.Join(fonts, "font2.ttf"))) }, 1},
	} {
		step.change()
		tu.AssertNoErr(t, os.Chtimes(cache, past, past))
		index, err := refreshFontsIndex(logger, cache, []string{fonts})
		tu.AssertNoErr(t, err)
		if len(index) != step.files {
			t.Fatalf("%s: %d files, want %d", step.name, len(index), step.files)
		}
		if !written() {
			t.Fatalf("%s: the cache file was not rewritten", step.name)
		}
		cached, err := deserializeIndexFile(cache)
		tu.AssertNoErr(t, err)
		if err := assertFontsetEquals(index.flatten(), cached.flatten()); err != nil {
			t.Fatalf("%s: the cache file does not hold the new index: %s", step.name, err)
		}
	}
}

// With no font at all, a refresh still fails, cache or not: there is no
// face to fall back to.
func TestRefreshNoFontsFails(t *testing.T) {
	logger := log.New(io.Discard, "", 0)
	cache := filepath.Join(t.TempDir(), "index.cache")
	for i := 0; i < 2; i++ {
		if _, err := refreshFontsIndex(logger, cache, []string{t.TempDir()}); err == nil {
			t.Fatalf("refresh %d: no error for a directory with no fonts", i+1)
		}
	}
}
