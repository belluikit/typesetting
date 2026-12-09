# internal/lzfse

A pure-Go LZFSE/LZVN codec, vendored unchanged except for test import paths from
[github.com/go-compressions/lzfse](https://github.com/go-compressions/lzfse)
v0.6.0 (commit 3cd0a5a0cb038eb48763bdbc8b0faa3cfb0b1fa8), under its BSD-3-Clause licence (LICENSE in this
directory).

It is vendored rather than required because that module's go.mod asks for
Go 1.27.1, which would raise the minimum Go version of this module and of every
module that depends on it.

`font` uses it to decompress `emjc` bitmap glyphs (#18). To update, copy the
same files from a newer tag and run `go test ./internal/lzfse/`.
