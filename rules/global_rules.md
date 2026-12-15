<!-- SPDX-License-Identifier: MIT -->

# Global rules for xynthex-go

Rules for writing Go in `xynthex-go`, the official Go client library for
the Xynthex exchange gateways (`types`, `rest`, `ws`, `fix`, `sbe`).
`make pre-push` enforces what a tool can check; code review enforces the
rest.

---

## Language and writing

- Everything in English: code, comments, docs, commit messages, PR
  descriptions and issue text.
- No em dashes or en dashes in prose, and no hyphen joining two clauses.
  Use a period, a colon or a semicolon. Hyphens stay valid in code,
  paths, CLI flags, compound words and Markdown list markers.
- Every file starts with its SPDX line: `// SPDX-License-Identifier: MIT`
  in Go, `# SPDX-License-Identifier: MIT` in Makefiles, YAML and
  `.gitignore`, and `<!-- SPDX-License-Identifier: MIT -->` in Markdown.

---

## Panics: only in tests

Panics are forbidden in library code (`types/`, `rest/`, `ws/`, `fix/`,
`sbe/`). A malformed frame, a truncated buffer, an unknown enum wire
value, an integer overflow or a hostile peer is returned as a typed error,
never a panic.

Forbidden outside `*_test.go`:

- `panic(...)` and `log.Fatal*` / `os.Exit`.
- Unchecked slice indexing or slicing on wire data: verify `len(buf)` and
  bounds before reading any offset, group count or variable-length field.
- Unchecked type assertions (`v.(T)`): always use the two-value form
  `v, ok := x.(T)` and return an error on mismatch.
- Division or modulo by a divisor that can be zero without a prior check.
- Unchecked integer conversions from wire lengths or counts that can
  overflow `int` or `uint16`/`uint32`.

---

## Exact Numeric Representation

- Never use `float32` or `float64` for prices, ticks, quantities, lots,
  cash quanta, base quanta, balances, margins, fees, strikes or funding
  rates.
- Prices in ticks use `types.Uint128`; signed cash or base quanta use
  `types.Int128`; scaled decimal values use `types.Dec128` or exact
  decimal strings (`rest`, `ws`, `fix`).
- JSON fields carrying 64-bit or 128-bit integers travel as decimal digit
  strings (`types.U64`, `types.I64`, `types.Uint128`, `types.Int128`),
  matching the Xynthex OpenAPI and WebSocket wire specification.

---

## Context and Resource Management

- Every network call (`Dial`, `Connect`, `Do`, `Read*`, `Write*`,
  `Send*`, `Close` where applicable) accepts `context.Context` as its
  first parameter and respects cancellation and deadlines.
- Every client exposes `Close() error` and releases underlying sockets,
  TLS connections and HTTP response bodies deterministically.
- Never leak goroutines from library constructors or read loops.
- Never log secrets, API tokens, Ed25519 keys or authorization headers.

---

## Error Handling

- Return explicit, wrapped errors (`fmt.Errorf("...: %w", err)`) and
  sentinel or typed errors (`types.APIError`, `types.ReasonCode`, codec
  errors) so callers can inspect failures with `errors.Is` and
  `errors.As`.
- Error messages are lowercase, concise and include the offending field,
  template ID, tag or status code.
- Never swallow an error silently (`_ = ...`) unless the discard is
  explicitly safe and documented (for example, closing an already failed
  connection).

---

## Wire Fidelity

- REST (`/api/v1/*`): read-only `GET` endpoints with `Authorization:
  Bearer <token>` on authenticated routes and typed JSON models.
- WebSocket (`/ws`): UTF-8 JSON text frames with camelCase `"type"`
  discriminator; no unknown fields emitted on client frames.
- FIX 4.4 (`:9878` over TLS): strict `8=FIX.4.4`, exact `9=BodyLength`
  byte count, 3-digit `10=CheckSum` modulo 256, SOH (`0x01`) delimiter,
  UTC `YYYYMMDD-HH:MM:SS.sss` timestamps.
- SBE-OE (`:9879` over TLS): 6-byte big-endian SOFH (`0xEB50`), 8-byte
  little-endian SBE header, FIXP schema `2748` v0 (templates `1` to `18`),
  app schema `22617` v3 (templates `100` to `129`), max 4,096 bytes.
- SBE-MD (`:9880` over TLS): 4-byte little-endian length prefix, 8-byte
  little-endian SBE header, app schema `22617` v3 (templates `1` to `24`),
  max 65,536 bytes.

---

## Dependencies

- Prefer the Go standard library (`net/http`, `crypto/tls`,
  `encoding/binary`, `encoding/json`, `math/big`, `context`).
- Keep third-party dependencies minimal, well-maintained and compatible
  with the MIT license (`github.com/coder/websocket` for WebSocket).
- Run `go mod tidy` after any dependency change and commit both `go.mod`
  and `go.sum`.

---

## Testing and Verification

- Every package carries unit tests in `*_test.go` covering happy paths,
  exact wire byte layouts, checksums, error paths and malformed frames.
- Network clients are tested with local `httptest.NewServer` or
  `net.Pipe` / loopback listeners without requiring external network
  access.
- All tests must pass under the race detector (`go test -race ./...`).

---

## Pre-Submission Checklist

All checks in `make pre-push` must pass cleanly:

- `make fmt-check`: `gofmt -l .` produces no output.
- `make vet`: `go vet ./...` reports zero issues.
- `make test`: `go test -race -count=1 ./...` passes with zero failures.
- `make build`: `go build ./...` compiles all packages cleanly.
