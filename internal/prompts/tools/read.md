`read(filePath, offset, limit)` — Read a text file from disk.

Reads the file at `filePath`. `offset` (1-based line number to start from) and `limit` (maximum lines to return) optionally slice the read for large files. Returns the file's text; when the slice stops early, a truncation marker follows the last returned line. Fails if the file does not exist.

See also: `ls` to list directories, `file_info` for metadata without content.

`limit` is capped at 10000 lines per call; `limit: 0` or omitting it reads the whole file. Use `offset` to page through a larger file.

For a single-line file such as a raw truncation spool, use `byte_offset` (0-based, default 0) and `byte_limit` (default 4000, capped at 1048576) instead: they select a byte window whose edges snap to UTF-8 rune boundaries, and consecutive windows from `byte_offset: 0` concatenate back to the original bytes with no marker between them. Naming either argument selects byte mode, even `byte_offset: 0`, and it takes precedence over `offset`/`limit`; do not combine the two modes. A truncation notice that names a raw file and these two arguments is the recovery route for a JSON result too large to inline.
