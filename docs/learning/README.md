# Learning notes

A running glossary of concepts we meet while building Parity. Each entry is short and in plain language. Add to it as new ideas come up.

## `cmd/` and `internal/`

- `cmd/<name>/main.go` is one runnable program (one service). Each service gets its own folder.
- `internal/` holds shared code. Go enforces that only code inside this project can import from `internal/`, which keeps our shared packages private.

## CI (Continuous Integration) and GitHub Actions
CI means an automatic robot runs your checks (format, vet, build, tests) on every push and pull request. GitHub Actions is GitHub's built-in robot; it reads workflow files in `.github/workflows/`. A red check on a PR tells you something broke before it reaches `main`. Our workflow is `.github/workflows/ci.yml`.

## `gofmt`, `go vet`, and the race detector
- `gofmt` formats code in Go's single standard style, so there are no style debates.
- `go vet` flags code that compiles but is probably wrong.
- `go test -race` watches for data races: two goroutines touching the same memory at once without coordination. We'll meet these once we use goroutines.
