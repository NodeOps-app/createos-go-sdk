# Archive source

Set `CREATEOS_API_KEY` and `ARCHIVE_URL` (HTTPS TAR/ZIP; signed queries allowed).
Run `go run ./examples/archive-source`. Uses devbox:1, a ten-minute lifetime,
and destroys the sandbox afterward. Use ARCHIVE_STRIP_COMPONENTS (default 1) to
remove archive wrapper directories explicitly.
