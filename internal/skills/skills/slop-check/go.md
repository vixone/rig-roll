# Go

## Finding places
- `go vet ./...`; `go run golang.org/x/tools/cmd/deadcode@latest -test ./...` (again without `-test` for code only tests reach); `go run honnef.co/go/tools/cmd/staticcheck@latest ./...`; `go run mvdan.cc/unparam@latest ./...`.
- Old forms: `go fix -diff ./...` shows them and writes nothing.
- These fetch tools. Run them only if the machine may, and they leave `go.mod` alone.

## Old forms (only if `go.mod`'s version has the new one)
`interface{}` for `any`; `sort.Slice` for `slices.Sort` or `slices.SortFunc`; `v := v` in loops (1.22); counting loops for `for i := range n`; hand-made contains, min and max; index-and-slice for `strings.Cut`; `wg.Add(1)` with `defer wg.Done()` for `wg.Go` (1.25); `err == ErrX` on a wrapped error for `errors.Is` (this one is a bug).

## Looks unused, is not
- Blank imports (`_ "pkg"`) run for their side effect; `var _ I = (*T)(nil)` checks an interface.
- Methods that satisfy an interface, fields read by `encoding/json`, templates or reflection.
- Files behind build tags or `_windows.go` names; `//go:embed`, `//export` and `//go:linkname`.
- Exported names outside `internal/` of a module others import.
- A removed or renamed JSON field or tag changes the wire and saved form.
