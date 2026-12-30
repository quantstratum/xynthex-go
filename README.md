<!-- SPDX-License-Identifier: MIT -->

[![License](https://img.shields.io/badge/license-MIT-blue)](./LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/quantstratum/xynthex-go.svg)](https://pkg.go.dev/github.com/quantstratum/xynthex-go)
[![Release](https://img.shields.io/github/v/release/quantstratum/xynthex-go)](https://github.com/quantstratum/xynthex-go/releases)
[![Xynthex Server](https://img.shields.io/badge/xynthex%20server-v1.2.83-purple)](https://github.com/quantstratum/xynthex/releases/tag/v1.2.83)
[![Go](https://img.shields.io/badge/go-1.27%2B-00ADD8.svg)](./go.mod)
[![Stars](https://img.shields.io/github/stars/quantstratum/xynthex-go.svg)](https://github.com/quantstratum/xynthex-go/stargazers)
[![Issues](https://img.shields.io/github/issues/quantstratum/xynthex-go.svg)](https://github.com/quantstratum/xynthex-go/issues)
[![PRs](https://img.shields.io/github/issues-pr/quantstratum/xynthex-go.svg)](https://github.com/quantstratum/xynthex-go/pulls)
[![Live Exchange](https://img.shields.io/badge/live-xynthex.quantstratum.com-brightgreen)](https://xynthex.quantstratum.com)

# xynthex-go

Official Go client library for the **Xynthex** deterministic multi-instrument exchange and live trading laboratory.

`xynthex-go` provides wire-accurate, zero-float, context-aware Go clients for all five TLS gateways exposed by Xynthex: **REST**, **WebSocket**, **FIX 4.4**, **SBE Market Data**, and **SBE Order Entry (FIXP)**. Built with a standard-library-first architecture and exact 64-bit and 128-bit numeric primitives, it is designed for market makers, cross-product arbitrageurs, risk engines, and quantitative research systems trading across Xynthex's spot, dated futures, perpetual swap, and European option chain books.

## Server Compatibility

The target Xynthex server version is pinned in [`XYNTHEX_VERSION`](./XYNTHEX_VERSION) and exposed via `types.XynthexServerVersion`.

| `xynthex-go` | Xynthex Server | OpenAPI | SBE Schema | FIX 4.4 |
|---|---|---|---|---|
| `v0.11.x` | `1.2.83` | `1.2.83` (25 trading + 11 auth paths) | `22617` v6 / FIXP `2748` v0 | `FIX.4.4` + `77`/`111`/`q`/`r`/`20021` |
| `v0.10.x` | `1.2.80` | `1.2.80` (25 trading + 11 auth paths) | `22617` v5 / FIXP `2748` v0 | `FIX.4.4` + `77`/`q`/`r`/`20021` |
| `v0.9.x` | `1.2.76` | `1.2.76` (25 trading + 11 auth paths) | `22617` v5 / FIXP `2748` v0 | `FIX.4.4` + `77`/`q`/`r`/`20021` |
| `v0.8.x` | `1.2.62` | `1.2.62` (24 trading + 11 auth paths) | `22617` v4 / FIXP `2748` v0 | `FIX.4.4` + `q`/`r`/`20021` |
| `v0.7.x` | `1.2.61` | `1.2.61` (24 trading + 11 auth paths) | `22617` v4 / FIXP `2748` v0 | `FIX.4.4` + `q`/`r`/`20021` |
| `v0.6.x` | `1.2.37` | `1.2.37` (24 paths) | `22617` v4 / FIXP `2748` v0 | `FIX.4.4` + `q`/`r`/`20021` |
| `v0.5.x` | `1.2.20` | `1.2.20` (24 paths) | `22617` v4 / FIXP `2748` v0 | `FIX.4.4` + `q`/`r`/`20021` |
| `v0.4.x` | `1.2.12` | `1.2.12` (24 paths) | `22617` v4 / FIXP `2748` v0 | `FIX.4.4` + `q`/`r`/`20021` |
| `v0.3.x` | `1.2.1` | `1.2.1` (23 paths) | `22617` v4 / FIXP `2748` v0 | `FIX.4.4` + `q`/`r`/`20021` |
| `v0.2.x` | `1.1.4` | `1.1.4` (20 paths) | `22617` v4 / FIXP `2748` v0 | `FIX.4.4` + `q`/`r`/`20021` |
| `v0.1.x` | `1.0.12` to `1.0.13` | `1.0.12` (14 paths) | `22617` v3 / FIXP `2748` v0 | `FIX.4.4` |

## Key Features

- **Complete Coverage of Account Management and All Five TLS Gateways (Xynthex v1.2.83)**:
  - **Composite Trading Actions (`trading`)**: Pure exact-integer planners (`PlanClosePosition`, `PlanCloseInstrument`, `PlanCloseAll`, `BuildTpSlTickets`) plus `RestTrader` and `WsTrader` orchestrators with full hedge-mode `PositionSide` propagation and `(instrument, positionSide)` leg keying (`PositionKey`).
  - **Local L2/L3 Order Book (`book`)**: In-memory `book.LocalBook` that applies REST/WebSocket `bookSnapshot`/`bookDelta` and SBE `BookSnapshot (10)`/`BookDelta (11)`/`BookOrders (25)` streams (including multi-part assembly and `instSeq` ordering), tracks per-level FIFO queues, and exposes `FindOrder(orderID)` for side, price, queue index, visible lots, and lots ahead.
  - **Auth & API Keys (`auth`)**: Concurrency-safe HTTPS client for `/auth/*` covering guest onboarding (`CreateGuest`), session logout (`Logout`), account profile and preferences (`Me`, `UpdateAccount`), test-fund deposits (`Deposit` with exact `int64` quanta bounds validation), API key lifecycle (`ListAPIKeys`, `CreateAPIKey`, `RevokeAPIKey` with `allowSelf`), short-lived gateway tokens (`GatewayToken`), and one-call `BootstrapGuest` provisioning. Secrets (`Token`, `xynthex_session` cookie, Bearer API key) are redacted in `String()` and `GoString()`.
  - **REST (`rest`)**: Typed client for public endpoint discovery (`/auth/config`), venue status (including typed `ArbitragePackages` and `HistoryStatus` with `AccountDropped`), OpenAPI 3.1.0 schema, run history (`Runs` via `GET /api/v1/runs`), instruments (with `RunID`), L2/L3 books (`Book`, `BookWithOrders`, `BookWithOptions` via `GET /api/v1/book/{id}?orders=true`), trades, OHLCV candles, index series, marks (including optional Black-76 option Greeks via `MarksWithGreeks` / `MarksWithOptions`), funding, account summary (`Account` via `GET /api/v1/account`, including `PositionMode`, `ClosedTotals` via `collateral.closed`, `PreviousRun`, and `SettledRow.AtRunStart`), hedge-mode switching (`GetPositionMode`, `SetPositionMode` via `GET`/`PUT /api/v1/account/position-mode`), open positions and option Greeks (`Positions` via `GET /api/v1/positions`, `Position` via `GET /api/v1/positions/{positionId}`), account equity, REST order entry (`GET`/`POST`/`PUT`/`DELETE /api/v1/orders`, `/api/v1/client-orders`, supporting `Instrument` or `Symbol`, `PositionSide`, and iceberg `DisplayQty`), mass cancel, trigger placement/cancellation, fills (including `FillsQuery.ADL` and `FillsQuery.RunID` filtering), and session management.
  - **WebSocket (`ws`)**: Full-duplex JSON streaming for L2/L3 snapshots and deltas (`SubscribeWithOrders` / `SubscribeWithOptions{Orders: true}`), trades, marks (with optional per-unit option `MarkGreeks`), reference feeds, definitions, account state (including `accountSnapshot.positionMode`, `setPositionMode`, `positionModeChanged`, `positionModeRejected`, per-leg positions, `ClosedTotals`, and optional position and underlying Greeks via `SubscribeWithGreeks` / `SubscribeWithOptions`), order entry (including `postOnly`, `reduceOnly`, `positionSide`, iceberg `displayQty`, and session takeover via `OpenSessionWithTakeover` / `types.WSCloseReasonTakenOver`), mass cancel (`massCancel`, `massCancelReport`, `massCancelRejected`), conditional triggers, and execution report replay.
  - **FIX 4.4 (`fix`)**: Wire-exact `SOH` (`0x01`) codec with BodyLength (`9`) and CheckSum (`10`) validation, dynamic `SenderCompID` (`ACC<account_id>`), session lifecycle (`A`, `5`, `0`, `1`), orders (`D`, `F`, `G`) with `ExecInst (18)` (`6`, `E`, `6 E`), `PositionEffect (77)` (`O`/`C`), iceberg `MaxFloor (111)`, and `OcoGroup (20021)`, mass cancel (`q`, `r`), security list (`x`), and account report replay (`U1`).
  - **SBE Market Data (`sbe.MdClient`)**: Low-latency binary market data over 4-byte little-endian length framing and SBE 1.0 (schema `22617` v6, templates `1..25`, including `Subscribe.Orders` and `BookOrders (25)`, with v5/v4 backward-compatible decoding).
  - **SBE Order Entry / FIXP (`sbe.OeClient`)**: Binary order entry, mass cancel, and trigger management over 6-byte big-endian SOFH (`0xEB50`), FIXP session layer (schema `2748` v0), and SBE 1.0 application templates (`100..130`, schema `22617` v6, including `DisplayQty` on `NewOrder (101)` and `OrderAccepted (111)`, with v5/v4 backward-compatible decoding).
- **Zero `float64` in Financial Types**:
  - All prices, quantities, cash quanta, ticks, and scaled decimals are represented using exact integer and decimal primitives (`types.U64`, `types.I64`, `types.Uint128`, `types.Int128`, `types.Dec128`).
  - Lossless round-tripping across JSON decimal strings, FIX decimal tags, and little-endian SBE binary fields.
- **Stdlib-First Minimal Dependency Footprint**:
  - Five of the eight packages (`types`, `auth`, `rest`, `fix`, `sbe`) use **zero third-party dependencies**, relying exclusively on the Go standard library (`net/http`, `crypto/tls`, `encoding/binary`, `math/big`).
  - Only `ws` (and `trading`/`book`, which wrap `ws`) depends on a single external module (`github.com/coder/websocket`).
- **`context.Context` Everywhere**:
  - Every network dial, handshake, HTTP request, and framed read/write honors `context.Context` cancellation and deadlines. Setting `Timeout` on `fix.DialOptions`, `sbe.MdDialOptions`, or `sbe.OeDialOptions` bounds TCP dial, TLS handshake, and logon/handshake (FIX Logon, SBE-MD MdLogon, SBE-OE FIXP Negotiate+Establish) while still honoring any shorter deadline already on `ctx`.
- **Unified S1 Reason Codes (`0..36`) & Cancel Reasons (`0..12`)**:
  - Consistent rejection taxonomy across REST (`*types.APIError`, including optional `Param`, `Detail`, `Text`, `SubCode`, `RetryAfter` on HTTP `429` responses, and `PositionModeRejectReason()`), WebSocket (`ErrorMsg` / reject frames), FIX 4.4, SBE-MD (`MdLogonReject`, `SubscribeReject`), and SBE-OE (`OrderRejected`, `CancelRejected`, `ReplaceRejected`, `EdgeReject`, `TriggerRejected`, `MassCancelReport`) via `types.ReasonCode` and `types.ParseReasonCode`, including `PostOnlyWouldCross (32)`, `ReduceOnlyWouldIncrease (33)`, `ReasonUnknownPosition (34)`, `ReasonPositionSide (35)`, and `ReasonInvalidDisplayQty (36)`, plus `CancelReason` values `CancelReasonExpired (11)` and `CancelReasonPriceBand (12)`.
- **Race-Tested and Concurrency-Safe**:
  - Guarded read/write paths on stateful session clients, verified under `go test -race -count=1 ./...` on both Linux and macOS CI.

## Architecture

```mermaid
flowchart LR
    App["Go Trading Bot / Research Client"] --> AUTH["auth\nHTTPS /auth/* (Session / API Keys)"]
    App --> REST["rest\nHTTPS /api/v1/* & /auth/config"]
    App --> WS["ws\nWSS /ws JSON"]
    App --> FIX["fix\nFIX 4.4 over TLS :9878"]
    App --> SBEOE["sbe.OeClient\nSOFH + FIXP + SBE over TLS :9879"]
    App --> SBEMD["sbe.MdClient\n4B LE + SBE over TLS :9880"]

    AUTH --> Types["types\nU64, I64, Uint128, Int128, Dec128,\nReasonCode (0..36), Enums"]
    REST --> Types
    WS --> Types
    FIX --> Types
    SBEOE --> Types
    SBEMD --> Types

    AUTH --> Edge["xynthex.quantstratum.com\n(Unified Ed25519 API Keys)"]
    REST --> Edge
    WS --> Edge
    FIX --> Edge
    SBEOE --> Edge
    SBEMD --> Edge
```

## Packages

| Package | Import Path | Role | External Dependencies |
|---|---|---|---|
| `types` | `github.com/quantstratum/xynthex-go/types` | Exact numeric primitives (`U64`, `I64`, `Uint128`, `Int128`, `Dec128`), S1 reason codes (`0..36`), protocol enums (`PositionMode`, `PositionSide`), `APIError`, and default TLS endpoints | None (stdlib only) |
| `auth` | `github.com/quantstratum/xynthex-go/auth` | Concurrency-safe HTTPS account and API key client (`/auth/*`), in-memory session cookie handling, secret redaction, and `BootstrapGuest` helper | None (stdlib only) |
| `rest` | `github.com/quantstratum/xynthex-go/rest` | Concurrency-safe HTTPS REST client for `/auth/config` and all `/api/v1/*` market-data, account/positions, order-entry, trigger, fill (`adl`), and session endpoints | None (stdlib only) |
| `ws` | `github.com/quantstratum/xynthex-go/ws` | Typed WebSocket client covering `Hello`/`Welcome` handshake, market-data subscriptions, order entry, mass cancel, triggers, and replay | `github.com/coder/websocket` |
| `book` | `github.com/quantstratum/xynthex-go/book` | In-memory L2/L3 order book (`LocalBook`) applying REST, WebSocket, and SBE snapshots, deltas, and `BookOrders (25)` with FIFO queue tracking and `FindOrder` | `github.com/coder/websocket` (via `ws`) |
| `trading` | `github.com/quantstratum/xynthex-go/trading` | Pure exact-integer close and TP/SL planners plus `RestTrader` and `WsTrader` composite trading actions (close, close all, multi-session cancel all, TP/SL OCO, replace triggers, opt-in re-place) | `github.com/coder/websocket` (via `ws`) |
| `fix` | `github.com/quantstratum/xynthex-go/fix` | FIX 4.4 `SOH` wire codec, checksum and length validation, typed message parser, and TLS TCP order-entry client (including `111` MaxFloor, `q`/`r` mass cancel, and `20021` OCO) | None (stdlib only) |
| `sbe` | `github.com/quantstratum/xynthex-go/sbe` | SOFH and 4B-LE framing, FIXP (`2748` v0) session codec, SBE-MD (`1..25`) and SBE-OE (`100..130`) codecs (`22617` v6, v5/v4 compatible), and TLS clients | None (stdlib only) |

## Live Public Instance & Endpoints

A live public Xynthex venue is hosted at **[https://xynthex.quantstratum.com](https://xynthex.quantstratum.com)**. Sign in with Google OIDC or create a 24-hour guest account in the web terminal to issue a unified Ed25519 API key that authenticates across all five gateways.

| Gateway / Endpoint | Package | Default Address | Transport & Framing | Authentication | Frame Limit |
|---|---|---|---|---|---|
| **Endpoint Discovery** | `rest` | `https://xynthex.quantstratum.com/auth/config` | HTTPS (`GET`, JSON) | Public (none) | Standard HTTP |
| **REST API** | `rest` | `https://xynthex.quantstratum.com/api/v1/*` | HTTPS (`GET`/`POST`/`PUT`/`DELETE`, JSON) | `Authorization: Bearer <token>` (public: `/status`, `/openapi.json`) | Standard HTTP |
| **WebSocket** | `ws` | `wss://xynthex.quantstratum.com/ws` | WSS, UTF-8 JSON text frames (protocol v1) | `token` in initial `hello` frame | 64 KiB client TX / 4 MiB RX |
| **FIX 4.4 Order Entry** | `fix` | `xynthex.quantstratum.com:9878` | FIX 4.4 (`SOH`, `8=FIX.4.4`) over TLS 1.2+ | `SenderCompID=ACC<id>`, `Username (553)=<id>`, `Password (554)=<token>` | 4 MiB (`MaxMessageBytes`) |
| **SBE Order Entry (FIXP)** | `sbe` | `xynthex.quantstratum.com:9879` | SOFH (6B BE `0xEB50`) + FIXP (`2748` v0) + SBE (`22617` v6) over TLS 1.2+ | `Credentials (100)` inside FIXP Negotiate & Establish | 4 KiB (`MaxSBEOEFrameBytes`) |
| **SBE Market Data** | `sbe` | `xynthex.quantstratum.com:9880` | 4-byte LE length prefix + SBE (`22617` v6) over TLS 1.2+ | `token` in `MdLogon (1)` | 64 KiB (`MaxSBEMDFrameBytes`) |

## Exact Units & Wire Numeric Model

Xynthex never uses binary floating-point numbers (`float64`) for prices, quantities, cash balances, or settlement values. Every client package shares the exact numeric types defined in `types`:

| Go Type | Underlying Representation | Wire Encoding (JSON / SBE) | Typical Usage |
|---|---|---|---|
| `types.U64` | `uint64` | JSON decimal string / 8B LE `uint64` | Quantities (`Lots`), order IDs, client order IDs, timestamps, sequences |
| `types.I64` | `int64` | JSON signed decimal string / 8B LE `int64` | Signed positions, net deltas |
| `types.Uint128` | `{Lo uint64, Hi uint64}` | JSON decimal string / 16B LE `Ticks128` | Limit prices, trigger levels, unsigned tick quantities |
| `types.Int128` | `{Lo uint64, Hi int64}` (two's complement) | JSON signed decimal string / 16B LE `Quanta128` | Cash quanta (`CashQ`), realized/unrealized PnL, cumulative cash |
| `types.Dec128` | `{Lo uint64, Hi int64, Scale uint8}` (`mantissa * 10^-Scale`) | JSON exact decimal string / 17B SBE `Dec128` | `XYZQuantum`, funding rates, mark parameters, exact decimal fields |

Handshake responses across every gateway (`rest.RunAnswer`, `ws.WelcomeMsg`, `fix.LogonMessage`, `sbe.MdLogonAck`, `sbe.SessionInfo`) report the venue's active `CashDecimals` and `XYZQuantum` so clients can convert between raw wire quanta and display units without precision loss.

## Installation

Requires **Go 1.27** or newer (matching [`go.mod`](./go.mod)):

```sh
go get github.com/quantstratum/xynthex-go@v0.11.2
```

## Google Sign-In vs. Guest Bootstrap

- **Temporary Guest Accounts (Zero Browser Setup)**: Call `auth.BootstrapGuest(ctx, types.DefaultRESTBaseURL, opts)` to create a temporary 24-hour guest account, optionally update its role/cancel-on-disconnect preferences and deposit test funds, mint an Ed25519 API key, and receive a ready-to-use `rest.Client`. Note that calling `sess.Auth.Logout(ctx)` on a guest account permanently deletes the guest account and revokes all of its API keys.
- **Persistent Google Accounts (Browser-Only OIDC)**: Google sign-in (`/auth/google/login` and `/auth/google/callback`) uses browser OIDC with PKCE and cannot be automated from a script. Sign in once at [https://xynthex.quantstratum.com](https://xynthex.quantstratum.com), create a personal API key with the `account` scope (plus `trade` if you also want to trade with it), and pass it to `auth.NewClient(types.DefaultRESTBaseURL, auth.WithAPIKey(os.Getenv("XYNTHEX_ACCOUNT_KEY")))`.

## Web Action Parity

| Web App Action | HTTP / Protocol Route | `xynthex-go` Method |
|---|---|---|
| Continue with temporary account | `POST /auth/guest` | `auth.Client.CreateGuest(ctx)` or `auth.BootstrapGuest(ctx, baseURL, opts)` |
| Log out | `POST /auth/logout` | `auth.Client.Logout(ctx)` |
| Profile & Funds (view account) | `GET /auth/me` | `auth.Client.Me(ctx)` |
| Profile & Funds (role / cancel on disconnect) | `PATCH /auth/account` | `auth.Client.UpdateAccount(ctx, body)` |
| Deposit test funds | `POST /auth/deposit` | `auth.Client.Deposit(ctx, body)` |
| API Keys (list) | `GET /auth/api-keys` | `auth.Client.ListAPIKeys(ctx)` |
| Create API key | `POST /auth/api-keys` | `auth.Client.CreateAPIKey(ctx, body)` |
| Revoke API key | `DELETE /auth/api-keys/{id}` | `auth.Client.RevokeAPIKey(ctx, id, allowSelf)` |
| Short-lived web gateway token (session only) | `POST /auth/gateway-token` | `auth.Client.GatewayToken(ctx)` |
| Discover endpoints & auth modes | `GET /auth/config` | `auth.Client.Config(ctx)` / `rest.Client.AuthConfig(ctx)` |
| Venue status & active run | `GET /api/v1/status`, `GET /api/v1/run` | `rest.Client.Status(ctx)`, `rest.Client.Run(ctx)` |
| Account balances, positions & fills | `GET /api/v1/account`, `/positions`, `/fills` | `rest.Client.Account(ctx)`, `Positions(ctx, ...)`, `Fills(ctx, ...)` |
| Place / replace / cancel orders | `POST`/`PUT`/`DELETE /api/v1/orders` | `rest.Client.PlaceOrder`, `ReplaceOrderByID`, `CancelOrderByID`, `MassCancelOrders` |
| Live orderbook & execution stream | `WSS /ws` | `ws.Dial(ctx, ...)`, `Subscribe`, `OpenSession`, `NewOrder`, `MassCancel` |
| Low-latency binary / FIX order entry | TLS `:9878`, `:9879`, `:9880` | `fix.Dial`, `sbe.DialOE`, `sbe.DialMD` |
| Plan single position close (dust allowed, spot excluded, oversize skip/split) | Pure planner | `trading.PlanClosePosition(pos, meta, splitOversize)` |
| Plan close all positions (optional instrument filter) | Pure planner | `trading.PlanCloseAll(positions, instruments, opts)` |
| Build TP/SL trigger tickets (long/short operator mapping) | Pure planner | `trading.BuildTpSlTickets(req)` |
| Close single position at market (`reduceOnly`) | `POST /api/v1/orders` or WS `newOrder` | `trading.RestTrader.ClosePosition`, `trading.WsTrader.ClosePosition`, `trading.WsTrader.CloseInstrumentPosition` |
| Close all open positions at market (`reduceOnly`) | `POST /api/v1/orders` or WS `newOrder` | `trading.RestTrader.CloseAllPositions`, `trading.WsTrader.CloseAllPositions` |
| Cancel all account orders across sessions | `DELETE /api/v1/orders` + `/{orderId}` or WS `massCancel` + `cancelOrder` | `trading.RestTrader.CancelAllOrders`, `trading.WsTrader.CancelAllOrders` |
| Place TP/SL triggers (1 leg or 2-leg OCO with rollback) | `POST`/`DELETE /api/v1/triggers` or WS `placeTrigger`/`cancelTrigger` | `trading.RestTrader.PlaceTpSl`, `trading.WsTrader.PlaceTpSl` |
| Replace TP/SL triggers safely (new first, cancel old after) | `POST`/`DELETE /api/v1/triggers` or WS `placeTrigger`/`cancelTrigger` | `trading.RestTrader.ReplaceTriggers`, `trading.WsTrader.ReplaceTriggers` |
| Re-place trigger groups (strictly opt-in) | `POST`/`DELETE /api/v1/triggers` or WS `placeTrigger`/`cancelTrigger` | `trading.RestTrader.PlaceTriggersAgain`, `trading.WsTrader.PlaceTriggersAgain` |

### Trigger & OCO Venue Rules

- **Session-bound trigger cancellation**: A trigger can only be cancelled from the same session that placed it (the WebSocket session that placed it, or the REST session if placed via REST).
- **Shared OCO group identifier**: The `oco` field is a shared OCO group identifier across sibling trigger legs (`0` if none; `trading` sets `oco` to the first leg's `ClOrdID`). Manually cancelling one leg of an OCO pair does **not** cancel the other leg; only a firing leg causes the venue to cancel the rest of the OCO group.
- **Opt-in trigger re-placement**: `PlaceTriggersAgain` is strictly opt-in and never runs automatically.

## Hedge Mode

In hedge mode (`types.PositionModeHedge`), an account can hold separate `long` and `short` legs on the same derivative instrument at the same time (spot has no legs). Switch modes over REST (`GetPositionMode` / `SetPositionMode`) or WebSocket (`SetPositionMode`), then specify `PositionSide` (`types.PositionSideLong` or `types.PositionSideShort`) on derivative orders and triggers across REST, WebSocket, FIX 4.4 (`PositionEffect (77)` = `O`/`C`), SBE (`ExecInstLongLeg`/`ExecInstShortLeg` on `NewOrder`, `PositionSide` on `PlaceTrigger` and reports in schema v5), and `trading` planners:

```go
// Switch the account to hedge mode (requires no open derivative positions,
// live derivative orders, or open derivative triggers; otherwise HTTP 409).
if _, err := client.SetPositionMode(ctx, types.PositionModeHedge); err != nil {
	var apiErr *types.APIError
	if errors.As(err, &apiErr) {
		if reason, ok := apiErr.PositionModeRejectReason(); ok {
			log.Fatalf("cannot switch mode: %s", reason)
		}
	}
	log.Fatal(err)
}

// Open a short leg on XYZ-PERP in hedge mode.
ans, err := client.PlaceOrder(ctx, rest.NewOrderBody{
	ClOrdID:      501,
	Symbol:       "XYZ-PERP",
	Side:         types.SideSell.WSString(),
	Qty:          1,
	OrdType:      types.OrdTypeMarket.WSString(),
	PositionSide: types.PositionSideShort,
})
if err != nil {
	log.Fatal(err)
}
fmt.Printf("hedge order outcome=%s status=%s\n", ans.Outcome, ans.Status)
```

When closing a single instrument in hedge mode with `trading.RestTrader.ClosePosition` or `trading.WsTrader.CloseInstrumentPosition` (backed by `trading.PlanCloseInstrument`): if both `long` and `short` legs are open and `CloseOptions.PositionSide` is empty, the call returns an error wrapping `trading.ErrAmbiguousPositionSide` naming the instrument and asking for `position_side`, and sends no order. When only one leg is open (or in one-way mode), omitting `PositionSide` closes that leg. `CloseAllPositions` continues to close all open legs on purpose.

## Option Greeks

Option Greeks are undiscounted Black-76 sensitivities priced at the option's mark and forward, returned as exact decimal strings (`IV` is `nil` at the intrinsic limit). Greeks are opt-in and off by default; there are three ways to request them:

1. **REST open positions (`GET /api/v1/positions?includeGreeks=true` and `GET /api/v1/positions/{positionId}?includeGreeks=true`)**: pass `IncludeGreeks` to `rest.Client.Positions` or `rest.Client.Position` to receive per-position `PositionGreeks` (`Unit` and scaled `Position`) and aggregated `PositionsAnswer.Greeks` (`[]rest.UnderlyingGreeks`).
2. **REST instrument marks (`GET /api/v1/marks?includeGreeks=true`)**: call `rest.Client.MarksWithGreeks(ctx)` (or `MarksWithOptions(ctx, &rest.MarksOptions{IncludeGreeks: true})`) to receive per-unit `MarkGreeks` on each option `Mark` row (`Greeks` is `nil` for non-options).
3. **WebSocket subscriptions (`greeks: true`)**: call `ws.Client.SubscribeWithGreeks(ctx, id, scope, instruments, true)` (or `SubscribeWithOptions` with `Greeks: true`):
   - On `"instruments"` or `"all"` scopes, each option `MarkMsg` carries `Greeks *rest.MarkGreeks`.
   - On the `"account"` scope, `AccountSnapshotMsg.Collateral` and `CollateralMsg` carry `Positions[i].Greeks` (`*rest.PositionGreeks`) and `Greeks` (`[]rest.UnderlyingGreeks`).
   - When `Greeks` is `false` (or when calling `Subscribe`), `"greeks"` is omitted from the wire frame for compatibility with older servers.

## Iceberg Orders

An iceberg order (ADR 0031) shows only a configured tranche (`displayQty`) in the public book and hides the remainder. When the visible tranche fills, the venue replenishes the same visible quantity at the back of the queue for that price level under the same `orderId`. Invalid display quantities (zero, below the instrument minimum, above `qty`, below `qty / 100`, or on non-resting orders) are rejected with `types.ReasonInvalidDisplayQty` (`36`).

- **REST**: set `DisplayQty` on `rest.NewOrderBody` (omitted when zero); returned on `rest.OpenOrder` (`GET /api/v1/orders`) and inside `orderAccepted` reports.
- **WebSocket**: set `DisplayQty` on `ws.NewOrderReq` (omitted when zero); decoded on `ws.OrderAcceptedMsg`, `ws.OpenOrderMsg`, and `ws.AccountSnapshotMsg.Orders`.
- **FIX 4.4**: set `MaxFloor` (tag `111`) on `fix.NewOrderSingleRequest` (`35=D`) and optionally restate it on `fix.OrderCancelReplaceRequest` (`35=G`); decoded on `fix.ExecutionReportMessage.MaxFloor`.
- **SBE (schema `22617` v6)**: set `DisplayQty` on `sbe.NewOrder` (`101`, `blockLength=48`, `0` for plain orders); decoded on `sbe.OrderAccepted` (`111`, `blockLength=124`).

## Book by Orders and Queue Tracking

Book by orders (ADR 0032) publishes each price level's FIFO order queue (`orderId` and visible `qty`, first to trade first) on an opt-in basis:

- **REST**: call `rest.Client.BookWithOrders(ctx, id)` (or `BookWithOptions(ctx, id, &rest.BookOptions{Orders: true})`) for `GET /api/v1/book/{id}?orders=true`. Each `rest.BookLevel` carries `Orders []rest.LevelOrder`.
- **WebSocket**: call `ws.Client.SubscribeWithOrders(ctx, id, scope, instruments, true)` (or `SubscribeWithOptions` with `Orders: true`). Each `BookSnapshotMsg` and `BookDeltaMsg` level carries its full queue in `Orders`.
- **SBE (schema `22617` v6)**: set `Orders: true` on `sbe.Subscribe` (`4`, `blockLength=6`). The gateway emits `sbe.BookOrders` (`25`) after each `BookSnapshot` (`10`) and `BookDelta` (`11`) under the same `InstSeq`.
- **Local Book (`book.LocalBook`)**: apply REST/WS snapshots and deltas (`ApplyRESTSnapshot`, `ApplyWSSnapshot`, `ApplyWSDelta`) or SBE messages (`ApplySBESnapshot`, `ApplySBEDelta`, `ApplySBEOrders`), then call `FindOrder(orderID)` to inspect `Side`, `Price`, 0-based queue `Index`, visible `Qty`, and `LotsAhead`.

## Quick Start

### 0. Zero-Setup Guest Bootstrap (`auth`)

This example works directly against the live venue at `https://xynthex.quantstratum.com` with no prior API key or browser sign-in:

```go
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/quantstratum/xynthex-go/auth"
	"github.com/quantstratum/xynthex-go/types"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	role := auth.RoleMarketMaker
	cash := int64(10_000_000_000) // 10,000 USDC in 10^-6 quanta
	sess, err := auth.BootstrapGuest(ctx, types.DefaultRESTBaseURL, &auth.BootstrapGuestOptions{
		Role:  &role,
		Cash:  &cash,
		Label: "quickstart-bot",
	})
	if err != nil {
		log.Fatal(err)
	}
	// Logging out a guest account deletes the temporary account and revokes its keys.
	defer func() {
		_, _ = sess.Auth.Logout(context.Background())
	}()

	fmt.Printf("guest account=%d senderCompId=%s key=%s capped=%v\n",
		sess.User.AccountID, sess.User.SenderCompID, sess.APIKey.Key.ID, sess.APIKey.Capped)

	// Query the trading REST API immediately using the provisioned key.
	acct, err := sess.REST.Account(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("active positions=%d ws=%s\n", acct.PositionCount, sess.WSURL())

	// Manage keys with an account-scoped Bearer token (same pattern for Google accounts).
	keyClient := auth.NewClient(types.DefaultRESTBaseURL, auth.WithAPIKey(sess.APIKey.Token))
	keys, err := keyClient.ListAPIKeys(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("total api keys: %d\n", len(keys.Keys))
}
```

Set your Ed25519 API key in `XYNTHEX_TOKEN` (and numeric account ID for FIX / SBE-OE) for the gateway examples below. All clients default to the live TLS endpoints at `xynthex.quantstratum.com`.

### 1. Composite Trading Actions (`trading`)

This example bootstraps a temporary guest account, runs composite REST trading actions (TP/SL OCO placement, safe trigger replacement, multi-session cancel all, and close all), and cleans up the guest account on exit.

Right after a new account is created (about 1 second) or after a venue run change (about 3 seconds), read endpoints such as `GET /api/v1/positions` can temporarily answer HTTP `503` with reason `IngressFull:hub` while the account view initializes. `trading.RestTrader` automatically retries read-only calls (`Positions`, `Instruments`, `Orders`, `Session`) on `503 IngressFull*` with exponential backoff (defaults: `200ms` initial delay, `1s` max delay, `5s` total wait budget; configurable via `trading.NewRestTraderWithOptions` or `trader.SetReadRetry`). Write calls (order placement, order or trigger cancellation, and trigger placement) are never retried. If the retry budget is exhausted, the original `*types.APIError` with status `503` and reason is returned.

```go
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/quantstratum/xynthex-go/auth"
	"github.com/quantstratum/xynthex-go/trading"
	"github.com/quantstratum/xynthex-go/types"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cash := int64(10_000_000_000) // 10,000 USDC in 10^-6 quanta
	sess, err := auth.BootstrapGuest(ctx, types.DefaultRESTBaseURL, &auth.BootstrapGuestOptions{
		Cash:  &cash,
		Label: "phase2-composite-demo",
	})
	if err != nil {
		log.Fatal(err)
	}
	defer func() {
		_, _ = sess.Auth.Logout(context.Background())
	}()

	trader := trading.NewRestTrader(sess.REST, 1000)

	// Cancel all open orders across sessions (mass cancel own + individual for others).
	cancelRes, err := trader.CancelAllOrders(ctx, trading.CancelAllOptions{})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("mass cancelled=%d individual=%d\n",
		cancelRes.MassCancelledCount, len(cancelRes.IndividualCancelled))

	// Plan and close all non-spot positions at market (omitting tif on REST).
	closeRes, err := trader.CloseAllPositions(ctx, trading.CloseOptions{SplitOversize: true})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("close orders sent=%d skipped=%d failures=%d\n",
		len(closeRes.Sent), len(closeRes.Skipped), len(closeRes.Failures))

	// Build TP/SL tickets (pure planner, exact uint128 ticks).
	tp := types.Uint128FromUint64(12000)
	sl := types.Uint128FromUint64(9500)
	tickets, err := trading.BuildTpSlTickets(trading.TpSlRequest{
		Instrument:   1,
		PositionLots: 10,
		TakeProfit:   &tp,
		StopLoss:     &sl,
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("planned %d TP/SL trigger legs\n", len(tickets))
}
```

### 2. REST API (`rest`)

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/quantstratum/xynthex-go/rest"
	"github.com/quantstratum/xynthex-go/types"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	client := rest.NewClient(rest.WithToken(os.Getenv("XYNTHEX_TOKEN")))

	cfg, err := client.AuthConfig(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("api=%s fix=%s sbe-oe=%s sbe-md=%s\n",
		cfg.APIOrigin, cfg.FIXEndpoint, cfg.SBEOEEndpoint, cfg.SBEMDEndpoint)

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

	acct, err := client.Account(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("account positions=%d\n", acct.PositionCount)

	includeGreeks := true
	posList, err := client.Positions(ctx, &rest.PositionsParams{IncludeGreeks: &includeGreeks})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("fetched %d positions\n", len(posList.Positions))

	if len(posList.Positions) > 0 {
		pos, err := client.Position(ctx, posList.Positions[0].PositionID, &includeGreeks)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("position %s lots=%s\n", pos.Position.PositionID, pos.Position.Lots)
	}

	adlOnly := true
	fills, err := client.Fills(ctx, &rest.FillsQuery{ADL: &adlOnly})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("adl fills: %d\n", len(fills.Fills))

	px := types.Uint128FromUint64(10000)
	ans, err := client.PlaceOrder(ctx, rest.NewOrderBody{
		ClOrdID:  1001,
		Symbol:   "XYZ-PERP", // or set Instrument: &instID
		Side:     types.SideBuy.WSString(),
		Qty:      10,
		OrdType:  types.OrdTypeLimit.WSString(),
		Price:    &px,
		Tif:      types.TifGTC.WSString(),
		PostOnly: true,
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("placed order outcome=%s\n", ans.Outcome)
}
```

### 3. WebSocket (`ws`)

The venue closes a WebSocket connection with `HeartbeatTimeout` if it receives no `Pong` within three heartbeat intervals as announced by the server (`3 * welcome.heartbeatMs`, exposed in Go as `welcome.HeartbeatMs`; about 3 seconds with the current venue, because the venue announces 1,000 ms even when the client expects 5,000 or 30,000 ms). `ws.Client` runs a background reader goroutine after `Dial` completes so `Ping` frames are answered automatically and incoming frames are buffered in a bounded queue (configured via `ws.DialOptions.ReadQueueCapacity`, defaulting to `ws.DefaultReadQueueCapacity` = `4096`). If the application reads more slowly than messages arrive and the queue fills up, the client clears the unread queue to keep memory bounded, closes the connection, and returns `ws.ErrSlowConsumer` on the next `ReadMessage` and on every later send. Applications subscribed to market data must read continuously to avoid hitting this limit. To detect silent network cuts where the TCP socket stays open without carrying data, `ws.Client` also enforces a liveness limit of three intervals as announced by the server (`3 * welcome.heartbeatMs`, about 3 seconds with the current venue because it announces 1,000 ms; falling back to `15s` only if `welcome.HeartbeatMs` is `0`): if no frame or `Ping`/`Pong` response arrives within that window, the client closes the connection and returns `ws.ErrHeartbeatTimeout` from `ReadMessage` and every subsequent send. If the venue closes the connection, subsequent sends return an error immediately. Always call `client.Close()` when finished to stop the background reader.

If the server refuses the initial `hello` frame (for example, when an API key is invalid or expired), `ws.Dial` returns a `*ws.HelloRejectedError` whose `Reason` field carries the server's exact rejection string (such as `"NotAuthorized"` or `"NotAuthorized:expired"`). Use `errors.As(err, &rejected)` to distinguish a refused key from network or dial failures and inspect `rejected.Reason`.

```go
client, welcome, err := ws.Dial(ctx, ws.DialOptions{
	Token: os.Getenv("XYNTHEX_TOKEN"),
})
if err != nil {
	var rejected *ws.HelloRejectedError
	if errors.As(err, &rejected) {
		log.Fatalf("ws hello rejected: reason=%s", rejected.Reason)
	}
	log.Fatal(err)
}
defer client.Close()
fmt.Printf("connected feed=%d cashDecimals=%d\n", welcome.Feed, welcome.CashDecimals)

if err := client.Subscribe(ctx, 1, types.SubScopeInstruments.WSString(), []uint32{1}); err != nil {
	log.Fatal(err)
}
if err := client.OpenSession(ctx, 2, types.CodOn); err != nil {
	log.Fatal(err)
}
if err := client.NewOrder(ctx, ws.NewOrderReq{
	ReqID:      1,
	ClOrdID:    1001,
	Instrument: 1,
	Side:       types.SideBuy.WSString(),
	Qty:        10,
	OrdType:    types.OrdTypeLimit.WSString(),
	Price:      types.Uint128FromUint64(10000),
	Tif:        types.TifGTC.WSString(),
	PostOnly:   true,
}); err != nil {
	log.Fatal(err)
}

msg, err := client.ReadMessage(ctx)
if err != nil {
	log.Fatal(err)
}
fmt.Printf("received ws message type=%s\n", msg.MessageType())
```

### 4. FIX 4.4 Order Entry (`fix`)

Keeping a FIX 4.4 session alive is the application's responsibility. `fix.Client` does not run a background heartbeat loop or a background reader; during idle periods, the caller must send a Heartbeat (`35=0`) via `client.Heartbeat(ctx, "")` within the negotiated `HeartBtInt` interval (seconds; defaults to `30` via `fix.LogonRequest.HeartBtInt` and returned in `ack.HeartBtInt`), and echo `TestReqID` via `client.Heartbeat(ctx, tr.TestReqID)` whenever a `*fix.TestRequestMessage` (`35=1`) arrives. Sending at half the negotiated interval keeps an idle session alive reliably. To detect silent network cuts, `ReadMessage` enforces a liveness limit of `3 * HeartBtInt` (defaulting to `90s`), counted from the last data received after reading any bytes already waiting in the socket: if nothing is waiting and that silence exceeds the limit, `ReadMessage` marks the session closed, closes the socket, and returns `fix.ErrHeartbeatTimeout`, and subsequent reads and sends fail with `fix.ErrHeartbeatTimeout`. Because `fix.Client` does not read in the background, the application must call `ReadMessage` to detect both peer closes and silent cuts; until a read observes them, sends can keep returning without an error.

```go
client, err := fix.Dial(ctx, fix.DialOptions{AccountID: 7})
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

// Keep the session alive during idle periods by sending heartbeats within HeartBtInt.
hbCtx, stopHB := context.WithCancel(ctx)
defer stopHB()
go func() {
	interval := time.Duration(ack.HeartBtInt) * time.Second
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ticker := time.NewTicker(interval / 2)
	defer ticker.Stop()
	for {
		select {
		case <-hbCtx.Done():
			return
		case <-ticker.C:
			if err := client.Heartbeat(hbCtx, ""); err != nil {
				return
			}
		}
	}
}()

secID := uint32(1)
if _, err := client.NewOrderSingle(ctx, fix.NewOrderSingleRequest{
	ClOrdID:     1001,
	SecurityID:  &secID,
	Side:        types.SideBuy,
	OrderQty:    10,
	OrdType:     "2",
	Price:       "100.00",
	TimeInForce: types.TifGTC.FIXString(),
	ExecInst:    "6", // post-only ("E"=reduce-only, "6 E"=both)
}); err != nil {
	log.Fatal(err)
}

msg, err := client.ReadMessage(ctx)
if err != nil {
	log.Fatal(err)
}
if tr, ok := msg.(*fix.TestRequestMessage); ok {
	if err := client.Heartbeat(ctx, tr.TestReqID); err != nil {
		log.Fatal(err)
	}
}
fmt.Printf("received FIX MsgType=%s\n", msg.FIXMsgType())
stopHB()
_ = client.Logout(ctx, "done")
```

### 5. SBE Market Data (`sbe.MdClient`)

`sbe.MdClient` does not read in the background. To detect silent network cuts, `ReadMessage` enforces a liveness limit of three intervals as announced by the server (`3 * MdLogonAck.heartbeatMs`, exposed in Go as `ack.HeartbeatMs`), counted from the last data received after reading any bytes already waiting in the socket: with the current venue that is about 3 seconds, because the venue announces 1,000 ms even when the client expects 5,000 or 30,000 ms (falling back to `15s` only if `HeartbeatMs` is `0`). If nothing is waiting and that silence exceeds the limit, `ReadMessage` marks the session closed, closes the socket, and returns `sbe.ErrHeartbeatTimeout`, and subsequent reads and sends fail with `sbe.ErrHeartbeatTimeout`. Because there is no background reader, the application must call `ReadMessage` to observe both peer closes and silent cuts; until a read observes them, sends can keep returning without an error.

```go
md, ack, err := sbe.DialMD(ctx, sbe.MdDialOptions{
	Token: os.Getenv("XYNTHEX_TOKEN"),
})
if err != nil {
	log.Fatal(err)
}
defer md.Close()
fmt.Printf("SBE-MD feed=%d protocol=%d cashDecimals=%d\n",
	ack.Feed, ack.ProtocolVersion, ack.CashDecimals)

if err := md.Subscribe(ctx, sbe.Subscribe{
	RequestID:   1,
	Scope:       types.SubScopeInstruments,
	Instruments: []uint32{1},
}); err != nil {
	log.Fatal(err)
}

msg, err := md.ReadMessage(ctx)
if err != nil {
	log.Fatal(err)
}
fmt.Printf("received SBE-MD template=%d\n", msg.MDTemplateID())
```

### 6. SBE Order Entry / FIXP (`sbe.OeClient`)

Keeping an SBE Order Entry (FIXP) session alive is the application's responsibility. `sbe.OeClient` does not run a background keepalive loop or a background reader; during idle periods, the caller must call `oe.SendHeartbeat(ctx)` within the negotiated `KeepaliveInterval` (milliseconds; defaults to `5000` via `sbe.OeDialOptions.KeepaliveInterval` and returned in `estAck.KeepaliveInterval`). `SendHeartbeat` sends FIXP `Sequence (8)` with the current `NextSeqNo` on an idempotent flow (the default) or `UnsequencedHeartbeat (10)` on an unsequenced flow. Sending at half the negotiated interval prevents the venue from terminating an idle session with a lapsed keepalive. To detect silent network cuts, `ReadFrame` enforces a liveness limit of three intervals as announced by the server (`3 * keepaliveInterval`, exposed in Go as `estAck.KeepaliveInterval`), counted from the last data received after reading any bytes already waiting in the socket: with the current venue that is about 3 seconds, because the venue announces 1,000 ms even when the client asks for 5,000 or 30,000 ms (falling back to `15s` only if `KeepaliveInterval` is `0`). If nothing is waiting and that silence exceeds the limit, `ReadFrame` marks the session closed, closes the socket, and returns `sbe.ErrHeartbeatTimeout`, and subsequent reads and sends fail with `sbe.ErrHeartbeatTimeout`. Because `sbe.OeClient` does not read in the background, the application must call `ReadFrame` to observe both peer closes and silent cuts; until a read observes them, sends can keep returning without an error.

```go
oe, estAck, err := sbe.DialOE(ctx, sbe.OeDialOptions{
	Account:           7,
	Token:             os.Getenv("XYNTHEX_TOKEN"),
	Cod:               types.CodOn,
	KeepaliveInterval: 5000, // milliseconds
})
if err != nil {
	log.Fatal(err)
}
defer oe.Close()
fmt.Printf("FIXP established: nextSeqNo=%d keepaliveMs=%d\n", estAck.NextSeqNo, estAck.KeepaliveInterval)

// Keep the session alive during idle periods by sending heartbeats within KeepaliveInterval.
hbCtx, stopHB := context.WithCancel(ctx)
defer stopHB()
go func() {
	interval := time.Duration(estAck.KeepaliveInterval) * time.Millisecond
	if interval <= 0 {
		interval = 5 * time.Second
	}
	ticker := time.NewTicker(interval / 2)
	defer ticker.Stop()
	for {
		select {
		case <-hbCtx.Done():
			return
		case <-ticker.C:
			if err := oe.SendHeartbeat(hbCtx); err != nil {
				return
			}
		}
	}
}()

if err := oe.NewOrder(ctx, sbe.NewOrder{
	ClOrdID:    1001,
	Instrument: 1,
	Side:       types.SideBuy,
	Qty:        10,
	OrdType:    types.OrdTypeLimit,
	Price:      types.Uint128FromUint64(10000),
	Tif:        types.TifGTC,
	ExecInst:   types.ExecInstPostOnly,
}); err != nil {
	log.Fatal(err)
}

frame, err := oe.ReadFrame(ctx)
if err != nil {
	log.Fatal(err)
}
switch {
case frame.App != nil:
	fmt.Printf("received SBE-OE app template=%d\n", frame.App.OETemplateID())
case frame.FIXP != nil:
	fmt.Printf("received FIXP session template=%d\n", frame.FIXP.FIXPTemplateID())
}
stopHB()
_ = oe.Terminate(ctx, 0, "done")
```

## Repository Layout

```text
xynthex-go/
├── types/                # Exact numeric types (U64, I64, Uint128, Int128, Dec128), S1 reason codes, enums
├── auth/                 # HTTPS account & API key client (/auth/*), cookie handling, BootstrapGuest
├── rest/                 # HTTPS REST client (/auth/config, /api/v1/*) and JSON response models
├── ws/                   # WSS client, Hello/Welcome handshake, market data, orders, and triggers
├── book/                 # Local L2/L3 order book (LocalBook) with FIFO queue tracking and FindOrder
├── trading/              # Pure close & TP/SL planners, RestTrader and WsTrader composite actions
├── fix/                  # FIX 4.4 SOH codec, checksum validation, message parser, and TLS client
├── sbe/                  # SOFH/4B-LE framing, FIXP (2748 v0), SBE-MD (1..25), SBE-OE (100..130), TLS clients
├── rules/                # Repository engineering standards (global_rules.md)
├── .github/workflows/    # GitHub Actions CI matrix (ubuntu-latest & macos-latest)
├── Makefile              # fmt, fmt-check, vet, test (-race), build, pre-push
├── go.mod                # Go 1.27 module definition
└── LICENSE               # MIT License
```

## Building & Verification

Run the full local verification suite before pushing:

```sh
make pre-push
```

`make pre-push` executes:

1. `gofmt -l .` formatting verification (`fmt-check`)
2. `go vet ./...` static analysis (`vet`)
3. `go test -race -count=1 ./...` unit and wire-codec tests with the race detector enabled (`test`)
4. `go build ./...` full package compilation (`build`)

GitHub Actions CI ([`.github/workflows/ci.yml`](./.github/workflows/ci.yml)) enforces `make pre-push` on both `ubuntu-latest` and `macos-latest`.

## Documentation

- [Go Package Reference (pkg.go.dev)](https://pkg.go.dev/github.com/quantstratum/xynthex-go)
- [Xynthex Exchange Repository](https://github.com/quantstratum/xynthex)
- [Live Xynthex Trading Terminal](https://xynthex.quantstratum.com)
- [Live OpenAPI 3.1.0 Specification](https://xynthex.quantstratum.com/api/v1/openapi.json)
- [Engineering Standards](./rules/global_rules.md)

## License

MIT; see [LICENSE](./LICENSE).

## Contact Information

- **Author:** Joaquín Béjar García
- **Email:** joaquin.bejar@quantstratum.com
- **Telegram:** `@joaquin_bejar`
- **Repository:** https://github.com/quantstratum/xynthex-go
- **Documentation:** https://pkg.go.dev/github.com/quantstratum/xynthex-go
- **Web:** https://quantstratum.com
