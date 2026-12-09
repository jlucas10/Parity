# Learning notes

A running glossary of concepts we meet while building Parity. Each entry is short and in plain language. Add to it as new ideas come up.

## `cmd/` and `internal/`

- `cmd/<name>/main.go` is one runnable program (one service). Each service gets its own folder.
- `internal/` holds shared code. Go enforces that only code inside this project can import from `internal/`, which keeps our shared packages private.
