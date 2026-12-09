// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

//go:build unix && !tinygo

package fontscan

import (
	"errors"
	"os"
	"sync"
	"syscall"
)

// mappedFiles holds every font file a face has been loaded from, mapped
// read-only, for the rest of the process (#22).
//
// A face built on a mapping keeps its tables as slices of it rather than as
// copies on the heap. The pages are file-backed: the system reads them in
// when a glyph is used and may drop them again under memory pressure, and on
// macOS and iOS they do not count in the process's memory footprint. The faces
// of one collection, and of every FontMap of the process, share them.
//
// A mapping is never unmapped. The data a face returns (an SVG document, a
// table) may be a slice of it, and a caller may keep that past the face, so
// no point is known after which nothing reads it. What a mapping costs is
// address space, and only once per file: a file is mapped again only when it
// changed on disk.
var mappedFiles struct {
	sync.Mutex
	byPath map[string]mappedFile
}

type mappedFile struct {
	info os.FileInfo
	data []byte
}

// mapFile returns the content of the file at path, mapped read-only. It keeps
// no file open: the mapping stays readable after its file is closed.
//
// The file must not be truncated or rewritten in place while it is mapped:
// reading a page past the new end then stops the process (SIGBUS). Installers
// write a new file and rename it over the old one, which is safe.
func mapFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}

	mappedFiles.Lock()
	defer mappedFiles.Unlock()
	if m, ok := mappedFiles.byPath[path]; ok && os.SameFile(m.info, info) &&
		m.info.Size() == info.Size() && m.info.ModTime().Equal(info.ModTime()) {
		return m.data, nil
	}

	size := info.Size()
	if size <= 0 || int64(int(size)) != size {
		return nil, errors.New("file size can not be mapped")
	}
	data, err := syscall.Mmap(int(file.Fd()), 0, int(size), syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	if mappedFiles.byPath == nil {
		mappedFiles.byPath = make(map[string]mappedFile)
	}
	// a mapping this replaces stays mapped: faces may still read from it
	mappedFiles.byPath[path] = mappedFile{info: info, data: data}
	return data, nil
}
