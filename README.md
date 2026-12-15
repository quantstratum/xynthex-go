<!-- SPDX-License-Identifier: MIT -->

[![License](https://img.shields.io/badge/license-MIT-blue)](./LICENSE)
[![Go](https://img.shields.io/badge/go-1.27%2B-00ADD8.svg)](./go.mod)
[![Live Venue](https://img.shields.io/badge/live-xynthex.quantstratum.com-brightgreen)](https://xynthex.quantstratum.com)
[![Go Reference](https://pkg.go.dev/badge/github.com/quantstratum/xynthex-go.svg)](https://pkg.go.dev/github.com/quantstratum/xynthex-go)

# xynthex-go

Official Go client library for the **Xynthex** deterministic multi-instrument exchange and live trading laboratory.

`xynthex-go` provides wire-accurate, zero-float, context-aware Go clients for all five Xynthex gateways: **REST**, **WebSocket**, **FIX 4.4**, **SBE Order Entry (FIXP)**, and **SBE Market Data**. All prices, quantities, cash quanta, and decimals use exact 64-bit and 128-bit integer or scaled decimal types (`types.U64`, `types.I64`, `types.Uint128`, `types.Int128`, `types.Dec128`).

## Architecture

```mermaid
flowchart LR
    App["Go Trading Bot / Research Client"] --> REST["rest\nHTTPS /api/v1/*"]
    App --> WS["ws\nWSS /ws JSON"]
    App --> FIX["fix\nFIX 4.4 over TLS :9878"]
    App --> SBEOE["sbe.OeClient\nFIXP + SOFH over TLS :9879"]
    App --> SBEMD["sbe.MdClient\n4B LE + SBE over TLS :9880"]

    REST --> Edge["xynthex.quantstratum.com\n(Unified Ed25519 API Keys)"]
    WS --> Edge
    FIX --> Edge
    SBEOE --> Edge
    SBEMD --> Edge
```

## Supported Protocols & Endpoints

| Protocol | Package | Default Endpoint | Transport & Framing | Authentication |
|---|---|---|---|---|
| **REST API** | `rest` | `https://xynthex.quantstratum.com/api/v1` | HTTPS (`GET`, JSON) | `Authorization: Bearer <token>` (public: `/status`, `/openapi.json`, `/auth/config`) |
| **WebSocket** | `ws` | `wss://xynthex.quantstratum.com/ws` | WSS, UTF-8 JSON text frames | `token` in initial `hello` frame |
| **FIX 4.4** | `fix` | `xynthex.quantstratum.com:9878` | FIX 4.4 (`SOH`, `8=FIX.4.4`) over TLS | `Username (553)` = account ID, `Password (554)` = token |
| **SBE Order Entry** | `sbe` | `xynthex.quantstratum.com:9879` | SOFH (6B BE `0xEB50`) + FIXP (`2748` v0) + SBE (`22617` v3) over TLS | `Credentials (100)` inside FIXP Negotiate & Establish |
| **SBE Market Data** | `sbe` | `xynthex.quantstratum.com:9880` | 4-byte LE length prefix + SBE (`22617` v3) over TLS | `token` in `MdLogon (1)` |

## Installation

Requires Go 1.27 or newer:

```sh
go get github.com/quantstratum/xynthex-go@latest
```

## Quick Start

### 1. REST API

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/quantstratum/xynthex-go/rest"
)

func main() {
	ctx := context.Background()
	client := rest.NewClient(rest.WithToken(os.Getenv("XYNTHEX_TOKEN")))

	status, err := client.Status(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("run=%s phase=%s sealed=%v\n", status.RunID, status.Phase, status.Sealed)

	instruments, err := client.Instruments(ctx, "active")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("active instruments: %d\n", len(instruments.Instruments))
}
```

### 2. WebSocket (Market Data & Order Entry)

```go
client, welcome, err := ws.Dial(ctx, ws.DialOptions{
	Token: os.Getenv("XYNTHEX_TOKEN"),
})
if err != nil {
	log.Fatal(err)
}
defer client.Close()
fmt.Printf("connected feed=%d cashDecimals=%d\n", welcome.Feed, welcome.CashDecimals)

_ = client.Subscribe(ctx, 1, "instruments", []uint32{1})
_ = client.OpenSession(ctx, 2, types.CodOn)
_ = client.NewOrder(ctx, ws.NewOrderReq{
	ReqID:      1,
	ClOrdID:    1001,
	Instrument: 1,
	Side:       types.SideBuy.WSString(),
	Qty:        10,
	OrdType:    types.OrdTypeLimit.WSString(),
	Price:      types.Uint128FromUint64(10000),
	Tif:        types.TifGTC.WSString(),
})
msg, err := client.ReadMessage(ctx)
```

### 3. FIX 4.4 Order Entry

```go
client, err := fix.Dial(ctx, fix.DialOptions{
	AccountID: 7,
})
if err != nil {
	log.Fatal(err)
}
defer client.Close()

ack, err := client.Logon(ctx, fix.LogonRequest{
	AccountID:  7,
	Token:      os.Getenv("XYNTHEX_TOKEN"),
	HeartBtInt: 30,
})
if err != nil {
	log.Fatal(err)
}
fmt.Printf("FIX logged on: cashDecimals=%d xyzQuantum=%s\n", ack.CashDecimals, ack.XYZQuantum)
```

### 4. SBE Order Entry (FIXP + SOFH)

```go
oe, estAck, err := sbe.DialOE(ctx, sbe.OeDialOptions{
	Account: 7,
	Token:   os.Getenv("XYNTHEX_TOKEN"),
	Cod:     types.CodOn,
})
if err != nil {
	log.Fatal(err)
}
defer oe.Close()
fmt.Printf("FIXP established: nextSeqNo=%d\n", estAck.NextSeqNo)

_ = oe.NewOrder(ctx, sbe.NewOrder{
	ClOrdID:    1001,
	Instrument: 1,
	Side:       types.SideBuy,
	Qty:        10,
	OrdType:    types.OrdTypeLimit,
	Price:      types.Uint128FromUint64(10000),
	Tif:        types.TifGTC,
})
frame, err := oe.ReadFrame(ctx)
```

### 5. SBE Market Data

```go
md, mdAck, err := sbe.DialMD(ctx, sbe.MdDialOptions{
	Token: os.Getenv("XYNTHEX_TOKEN"),
})
if err != nil {
	log.Fatal(err)
}
defer md.Close()
fmt.Printf("SBE-MD feed=%d protocol=%d\n", mdAck.Feed, mdAck.ProtocolVersion)

_ = md.Subscribe(ctx, sbe.Subscribe{
	RequestID:   1,
	Scope:       types.SubScopeInstruments,
	Instruments: []uint32{1},
})
mdMsg, err := md.ReadMessage(ctx)
```

## Repository Layout

```text
xynthex-go/
├── types/                # Exact numeric types (U64, I64, Uint128, Int128, Dec128), S1 reason codes, enums
├── rest/                 # HTTPS REST client (/auth/config, /api/v1/*) and JSON models
├── ws/                   # WSS client, Hello/Welcome handshake, market data & order entry frames
├── fix/                  # FIX 4.4 SOH codec, checksum validation, and TLS order-entry client
├── sbe/                  # SOFH/4B-LE framing, FIXP (2748 v0), SBE-MD (1..24), SBE-OE (100..129), TLS clients
├── rules/                # Repository engineering standards (global_rules.md)
├── .github/workflows/    # GitHub Actions CI (Linux & macOS)
├── Makefile              # fmt-check, vet, test (-race), build, pre-push
└── LICENSE               # MIT License
```

## Building & Verification

```sh
make pre-push
```

`make pre-push` runs `gofmt` verification, `go vet ./...`, `go test -race -count=1 ./...`, and `go build ./...`.

## License

MIT; see [LICENSE](./LICENSE).

## Contact Information

- **Author:** Joaquín Béjar García
- **Email:** joaquin.bejar@quantstratum.com
- **Telegram:** `@joaquin_bejar`
- **Repository:** https://github.com/quantstratum/xynthex-go
- **Web:** https://quantstratum.com
