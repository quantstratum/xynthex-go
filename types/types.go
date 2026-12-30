// SPDX-License-Identifier: MIT

// Package types provides exact numeric primitives, protocol enums, unified
// reason codes, errors, and default endpoint constants shared across all
// Xynthex Go client packages.
package types

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// XynthexServerVersion is the target Xynthex server release that this client
// version is built and verified against.
const XynthexServerVersion = "1.2.83"

// Default production endpoints for Xynthex gateways (all TLS).
const (
	DefaultRESTBaseURL = "https://xynthex.quantstratum.com"
	DefaultWSURL       = "wss://xynthex.quantstratum.com/ws"
	DefaultFIXEndpoint = "xynthex.quantstratum.com:9878"
	DefaultSBEOEEndp   = "xynthex.quantstratum.com:9879"
	DefaultSBEMDEndp   = "xynthex.quantstratum.com:9880"

	DefaultFIXTargetCompID = "XYNTHEX"
)

// Numeric parsing errors.
var (
	ErrInvalidUint128 = errors.New("invalid uint128 value")
	ErrInvalidInt128  = errors.New("invalid int128 value")
	ErrInvalidDec128  = errors.New("invalid dec128 value")
	ErrOverflow       = errors.New("integer overflow")
)

var (
	bigOne       = big.NewInt(1)
	bigTwoPow64  = new(big.Int).Lsh(bigOne, 64)
	bigTwoPow127 = new(big.Int).Lsh(bigOne, 127)
	bigTwoPow128 = new(big.Int).Lsh(bigOne, 128)
	bigMaxU128   = new(big.Int).Sub(bigTwoPow128, bigOne)
	bigMaxI128   = new(big.Int).Sub(bigTwoPow127, bigOne)
	bigMinI128   = new(big.Int).Neg(bigTwoPow127)
	bigMask64    = new(big.Int).Sub(bigTwoPow64, bigOne)
)

// U64 is an unsigned 64-bit integer serialized as a JSON decimal digit string.
type U64 uint64

// String formats the value as base-10 digits.
func (v U64) String() string {
	return strconv.FormatUint(uint64(v), 10)
}

// MarshalJSON encodes U64 as a quoted decimal string.
func (v U64) MarshalJSON() ([]byte, error) {
	return json.Marshal(v.String())
}

// UnmarshalJSON decodes U64 from a JSON decimal string.
func (v *U64) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("decode u64 string: %w", err)
	}
	parsed, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return fmt.Errorf("parse u64 %q: %w", s, err)
	}
	*v = U64(parsed)
	return nil
}

// I64 is a signed 64-bit integer serialized as a JSON signed decimal string.
type I64 int64

// String formats the value as base-10 signed digits.
func (v I64) String() string {
	return strconv.FormatInt(int64(v), 10)
}

// MarshalJSON encodes I64 as a quoted decimal string.
func (v I64) MarshalJSON() ([]byte, error) {
	return json.Marshal(v.String())
}

// UnmarshalJSON decodes I64 from a JSON signed decimal string.
func (v *I64) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("decode i64 string: %w", err)
	}
	parsed, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return fmt.Errorf("parse i64 %q: %w", s, err)
	}
	*v = I64(parsed)
	return nil
}

// Uint128 is an exact unsigned 128-bit integer (Ticks128 on the SBE wire).
type Uint128 struct {
	Lo uint64
	Hi uint64
}

// Uint128FromUint64 constructs a Uint128 from a uint64.
func Uint128FromUint64(v uint64) Uint128 {
	return Uint128{Lo: v, Hi: 0}
}

// Uint128FromBigInt converts a non-negative big.Int into Uint128.
func Uint128FromBigInt(v *big.Int) (Uint128, error) {
	if v == nil || v.Sign() < 0 || v.Cmp(bigMaxU128) > 0 {
		return Uint128{}, ErrInvalidUint128
	}
	lo := new(big.Int).And(v, bigMask64).Uint64()
	hi := new(big.Int).Rsh(v, 64).Uint64()
	return Uint128{Lo: lo, Hi: hi}, nil
}

// ParseUint128 parses an unsigned base-10 integer string into Uint128.
func ParseUint128(s string) (Uint128, error) {
	if s == "" || strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-") {
		return Uint128{}, fmt.Errorf("%w: %q", ErrInvalidUint128, s)
	}
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return Uint128{}, fmt.Errorf("%w: %q", ErrInvalidUint128, s)
	}
	return Uint128FromBigInt(v)
}

// IsZero reports whether the value equals zero.
func (u Uint128) IsZero() bool {
	return u.Lo == 0 && u.Hi == 0
}

// Cmp compares u and other and returns -1 if u < other, 0 if u == other,
// or +1 if u > other.
func (u Uint128) Cmp(other Uint128) int {
	if u.Hi < other.Hi {
		return -1
	}
	if u.Hi > other.Hi {
		return 1
	}
	if u.Lo < other.Lo {
		return -1
	}
	if u.Lo > other.Lo {
		return 1
	}
	return 0
}

// BigInt returns an exact *big.Int copy of u.
func (u Uint128) BigInt() *big.Int {
	hi := new(big.Int).SetUint64(u.Hi)
	hi.Lsh(hi, 64)
	lo := new(big.Int).SetUint64(u.Lo)
	return hi.Or(hi, lo)
}

// String formats u as a base-10 unsigned decimal string.
func (u Uint128) String() string {
	if u.Hi == 0 {
		return strconv.FormatUint(u.Lo, 10)
	}
	return u.BigInt().String()
}

// MarshalJSON encodes Uint128 as a JSON decimal string.
func (u Uint128) MarshalJSON() ([]byte, error) {
	return json.Marshal(u.String())
}

// UnmarshalJSON decodes Uint128 from a JSON decimal string.
func (u *Uint128) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("decode uint128 string: %w", err)
	}
	parsed, err := ParseUint128(s)
	if err != nil {
		return err
	}
	*u = parsed
	return nil
}

// Int128 is an exact signed two's-complement 128-bit integer (Quanta128 on the SBE wire).
// Lo holds the unsigned low 64 bits and Hi holds the signed high 64 bits.
type Int128 struct {
	Lo uint64
	Hi int64
}

// Int128FromInt64 constructs an Int128 from an int64 with sign extension.
func Int128FromInt64(v int64) Int128 {
	if v < 0 {
		return Int128{Lo: uint64(v), Hi: -1}
	}
	return Int128{Lo: uint64(v), Hi: 0}
}

// Int128FromBigInt converts a big.Int in [-2^127, 2^127-1] into Int128.
func Int128FromBigInt(v *big.Int) (Int128, error) {
	if v == nil || v.Cmp(bigMinI128) < 0 || v.Cmp(bigMaxI128) > 0 {
		return Int128{}, ErrInvalidInt128
	}
	twos := new(big.Int).Set(v)
	if twos.Sign() < 0 {
		twos.Add(twos, bigTwoPow128)
	}
	lo := new(big.Int).And(twos, bigMask64).Uint64()
	hiU := new(big.Int).Rsh(twos, 64).Uint64()
	return Int128{Lo: lo, Hi: int64(hiU)}, nil
}

// ParseInt128 parses a signed base-10 integer string into Int128.
func ParseInt128(s string) (Int128, error) {
	if s == "" || strings.HasPrefix(s, "+") {
		return Int128{}, fmt.Errorf("%w: %q", ErrInvalidInt128, s)
	}
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return Int128{}, fmt.Errorf("%w: %q", ErrInvalidInt128, s)
	}
	return Int128FromBigInt(v)
}

// IsZero reports whether the value equals zero.
func (i Int128) IsZero() bool {
	return i.Lo == 0 && i.Hi == 0
}

// BigInt returns an exact *big.Int representation of i.
func (i Int128) BigInt() *big.Int {
	hi := new(big.Int).SetInt64(i.Hi)
	hi.Lsh(hi, 64)
	lo := new(big.Int).SetUint64(i.Lo)
	return hi.Add(hi, lo)
}

// String formats i as a signed base-10 decimal string.
func (i Int128) String() string {
	return i.BigInt().String()
}

// MarshalJSON encodes Int128 as a JSON decimal string.
func (i Int128) MarshalJSON() ([]byte, error) {
	return json.Marshal(i.String())
}

// UnmarshalJSON decodes Int128 from a JSON decimal string.
func (i *Int128) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("decode int128 string: %w", err)
	}
	parsed, err := ParseInt128(s)
	if err != nil {
		return err
	}
	*i = parsed
	return nil
}

// Dec128 is an exact base-10 scaled decimal matching the SBE Dec128 composite:
// value = Int128{Lo, Hi} * 10^(-Scale).
type Dec128 struct {
	Lo    uint64
	Hi    int64
	Scale uint8
}

// Mantissa returns the signed 128-bit integer mantissa.
func (d Dec128) Mantissa() Int128 {
	return Int128{Lo: d.Lo, Hi: d.Hi}
}

// ParseDec128 parses an exact decimal string (e.g. "0.01", "-123.4500", "42").
func ParseDec128(s string) (Dec128, error) {
	if s == "" || strings.HasPrefix(s, "+") {
		return Dec128{}, fmt.Errorf("%w: %q", ErrInvalidDec128, s)
	}
	neg := false
	raw := s
	if strings.HasPrefix(raw, "-") {
		neg = true
		raw = raw[1:]
	}
	if raw == "" {
		return Dec128{}, fmt.Errorf("%w: %q", ErrInvalidDec128, s)
	}
	parts := strings.Split(raw, ".")
	if len(parts) > 2 {
		return Dec128{}, fmt.Errorf("%w: %q", ErrInvalidDec128, s)
	}
	intPart := parts[0]
	fracPart := ""
	if len(parts) == 2 {
		fracPart = parts[1]
		if fracPart == "" {
			return Dec128{}, fmt.Errorf("%w: %q", ErrInvalidDec128, s)
		}
	}
	if intPart == "" {
		return Dec128{}, fmt.Errorf("%w: %q", ErrInvalidDec128, s)
	}
	if len(fracPart) > 255 {
		return Dec128{}, fmt.Errorf("%w: scale exceeds 255 in %q", ErrInvalidDec128, s)
	}
	digits := intPart + fracPart
	for idx := 0; idx < len(digits); idx++ {
		if digits[idx] < '0' || digits[idx] > '9' {
			return Dec128{}, fmt.Errorf("%w: %q", ErrInvalidDec128, s)
		}
	}
	signedDigits := digits
	if neg {
		signedDigits = "-" + digits
	}
	m, err := ParseInt128(signedDigits)
	if err != nil {
		return Dec128{}, fmt.Errorf("%w: %v", ErrInvalidDec128, err)
	}
	return Dec128{
		Lo:    m.Lo,
		Hi:    m.Hi,
		Scale: uint8(len(fracPart)),
	}, nil
}

// String formats Dec128 as an exact decimal string preserving Scale digits after the decimal point.
func (d Dec128) String() string {
	m := d.Mantissa().BigInt()
	if d.Scale == 0 {
		return m.String()
	}
	neg := m.Sign() < 0
	abs := new(big.Int).Abs(m)
	digits := abs.String()
	scale := int(d.Scale)
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	if len(digits) <= scale {
		b.WriteString("0.")
		for i := 0; i < scale-len(digits); i++ {
			b.WriteByte('0')
		}
		b.WriteString(digits)
	} else {
		split := len(digits) - scale
		b.WriteString(digits[:split])
		b.WriteByte('.')
		b.WriteString(digits[split:])
	}
	return b.String()
}

// MarshalJSON encodes Dec128 as a JSON decimal string.
func (d Dec128) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.String())
}

// UnmarshalJSON decodes Dec128 from a JSON decimal string.
func (d *Dec128) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("decode dec128 string: %w", err)
	}
	parsed, err := ParseDec128(s)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}

// ReasonCode is the unified S1 rejection reason code (0..36) across all Xynthex gateways.
type ReasonCode uint16

// Unified S1 reason codes (0..36).
const (
	ReasonUnknownInstrument       ReasonCode = 0
	ReasonNotActive               ReasonCode = 1
	ReasonDuplicateClOrdID        ReasonCode = 2
	ReasonQuantityOutOfRange      ReasonCode = 3
	ReasonZeroPrice               ReasonCode = 4
	ReasonZeroQuantity            ReasonCode = 5
	ReasonRateLimited             ReasonCode = 6
	ReasonInsufficientCollateral  ReasonCode = 7
	ReasonAdmissionOther          ReasonCode = 8
	ReasonNoOppositePrice         ReasonCode = 9
	ReasonCollarOverflow          ReasonCode = 10
	ReasonOrderIDExhausted        ReasonCode = 11
	ReasonBookRefused             ReasonCode = 12
	ReasonPriceBand               ReasonCode = 13
	ReasonLeafRefused             ReasonCode = 14
	ReasonUnknownOrder            ReasonCode = 15
	ReasonNotOwner                ReasonCode = 16
	ReasonSessionNotOpen          ReasonCode = 17
	ReasonSessionAccountMismatch  ReasonCode = 18
	ReasonIngressFull             ReasonCode = 19
	ReasonSessionLimit            ReasonCode = 20
	ReasonInvalidClOrdID          ReasonCode = 21
	ReasonInvalidPrice            ReasonCode = 22
	ReasonInvalidQuantity         ReasonCode = 23
	ReasonUnknownOrderRef         ReasonCode = 24
	ReasonUnsupported             ReasonCode = 25
	ReasonRunEnded                ReasonCode = 26
	ReasonNotLoggedOn             ReasonCode = 27
	ReasonNotAuthorized           ReasonCode = 28
	ReasonUnknownAccount          ReasonCode = 29
	ReasonNotExternal             ReasonCode = 30
	ReasonReduceOnly              ReasonCode = 31
	ReasonPostOnlyWouldCross      ReasonCode = 32
	ReasonReduceOnlyWouldIncrease ReasonCode = 33
	ReasonUnknownPosition         ReasonCode = 34
	ReasonPositionSide            ReasonCode = 35
	ReasonInvalidDisplayQty       ReasonCode = 36
)

var reasonNames = [37]string{
	ReasonUnknownInstrument:       "UnknownInstrument",
	ReasonNotActive:               "NotActive",
	ReasonDuplicateClOrdID:        "DuplicateClOrdId",
	ReasonQuantityOutOfRange:      "QuantityOutOfRange",
	ReasonZeroPrice:               "ZeroPrice",
	ReasonZeroQuantity:            "ZeroQuantity",
	ReasonRateLimited:             "RateLimited",
	ReasonInsufficientCollateral:  "InsufficientCollateral",
	ReasonAdmissionOther:          "AdmissionOther",
	ReasonNoOppositePrice:         "NoOppositePrice",
	ReasonCollarOverflow:          "CollarOverflow",
	ReasonOrderIDExhausted:        "OrderIdExhausted",
	ReasonBookRefused:             "BookRefused",
	ReasonPriceBand:               "PriceBand",
	ReasonLeafRefused:             "LeafRefused",
	ReasonUnknownOrder:            "UnknownOrder",
	ReasonNotOwner:                "NotOwner",
	ReasonSessionNotOpen:          "SessionNotOpen",
	ReasonSessionAccountMismatch:  "SessionAccountMismatch",
	ReasonIngressFull:             "IngressFull",
	ReasonSessionLimit:            "SessionLimit",
	ReasonInvalidClOrdID:          "InvalidClOrdId",
	ReasonInvalidPrice:            "InvalidPrice",
	ReasonInvalidQuantity:         "InvalidQuantity",
	ReasonUnknownOrderRef:         "UnknownOrderRef",
	ReasonUnsupported:             "Unsupported",
	ReasonRunEnded:                "RunEnded",
	ReasonNotLoggedOn:             "NotLoggedOn",
	ReasonNotAuthorized:           "NotAuthorized",
	ReasonUnknownAccount:          "UnknownAccount",
	ReasonNotExternal:             "NotExternal",
	ReasonReduceOnly:              "ReduceOnly",
	ReasonPostOnlyWouldCross:      "PostOnlyWouldCross",
	ReasonReduceOnlyWouldIncrease: "ReduceOnlyWouldIncrease",
	ReasonUnknownPosition:         "UnknownPosition",
	ReasonPositionSide:            "PositionSide",
	ReasonInvalidDisplayQty:       "InvalidDisplayQty",
}

// String returns the canonical S1 name for the reason code.
func (r ReasonCode) String() string {
	if int(r) < len(reasonNames) {
		return reasonNames[r]
	}
	return fmt.Sprintf("UnknownReason(%d)", uint16(r))
}

// ParseReasonCode resolves a canonical S1 reason name (optionally with ":detail") to ReasonCode.
func ParseReasonCode(name string) (ReasonCode, bool) {
	base := name
	if idx := strings.IndexByte(name, ':'); idx >= 0 {
		base = name[:idx]
	}
	for code, n := range reasonNames {
		if n == base {
			return ReasonCode(code), true
		}
	}
	return 0, false
}

// Side is the order or book side.
type Side uint8

const (
	SideBuy  Side = 0
	SideSell Side = 1
)

// WSString returns the WebSocket JSON representation ("buy" or "sell").
func (s Side) WSString() string {
	if s == SideSell {
		return "sell"
	}
	return "buy"
}

// FIXString returns the FIX 4.4 Side (54) value ("1" or "2").
func (s Side) FIXString() string {
	if s == SideSell {
		return "2"
	}
	return "1"
}

// SideFromFIXString parses a FIX 4.4 Side (54) value ("1" or "2").
func SideFromFIXString(v string) (Side, bool) {
	switch v {
	case "1":
		return SideBuy, true
	case "2":
		return SideSell, true
	default:
		return 0, false
	}
}

// PositionMode identifies an account's position accounting mode.
type PositionMode string

const (
	PositionModeOneWay PositionMode = "oneWay"
	PositionModeHedge  PositionMode = "hedge"
)

// PositionSide identifies the position leg on a derivative in hedge mode.
// An empty value indicates no leg (one-way mode, spot, or liquidation order).
type PositionSide string

const (
	PositionSideNone  PositionSide = ""
	PositionSideLong  PositionSide = "long"
	PositionSideShort PositionSide = "short"
)

// SBEUint8 returns the SBE schema v5 uint8 encoding (0=none, 1=long, 2=short).
func (p PositionSide) SBEUint8() uint8 {
	switch p {
	case PositionSideLong:
		return 1
	case PositionSideShort:
		return 2
	default:
		return 0
	}
}

// PositionSideFromSBE decodes an SBE schema v5 positionSide uint8 (0=none, 1=long, 2=short).
func PositionSideFromSBE(v uint8) (PositionSide, bool) {
	switch v {
	case 0:
		return PositionSideNone, true
	case 1:
		return PositionSideLong, true
	case 2:
		return PositionSideShort, true
	default:
		return "", false
	}
}

// SBEExecInstBit returns the SBE NewOrder (101) execInst leg bit (4=long, 8=short, 0=none).
func (p PositionSide) SBEExecInstBit() uint8 {
	switch p {
	case PositionSideLong:
		return ExecInstLongLeg
	case PositionSideShort:
		return ExecInstShortLeg
	default:
		return 0
	}
}

// PositionSideFromSBEExecInst decodes the leg bits from an SBE NewOrder (101) execInst byte.
// Returns ("", false) when both long and short bits are set simultaneously.
func PositionSideFromSBEExecInst(execInst uint8) (PositionSide, bool) {
	longSet := execInst&ExecInstLongLeg != 0
	shortSet := execInst&ExecInstShortLeg != 0
	if longSet && shortSet {
		return "", false
	}
	if longSet {
		return PositionSideLong, true
	}
	if shortSet {
		return PositionSideShort, true
	}
	return PositionSideNone, true
}

// FIXPositionEffect returns the FIX 4.4 PositionEffect (77) value ("O" or "C")
// for the given order side and position leg, or "" when no leg is set.
// Mapping: buy+long="O", buy+short="C", sell+long="C", sell+short="O".
func (p PositionSide) FIXPositionEffect(side Side) string {
	switch p {
	case PositionSideLong:
		if side == SideSell {
			return "C"
		}
		return "O"
	case PositionSideShort:
		if side == SideSell {
			return "O"
		}
		return "C"
	default:
		return ""
	}
}

// PositionSideFromFIXEffect derives PositionSide from FIX Side (54) and PositionEffect (77).
// An empty effect returns (PositionSideNone, true).
func PositionSideFromFIXEffect(side Side, effect string) (PositionSide, bool) {
	switch effect {
	case "":
		return PositionSideNone, true
	case "O":
		if side == SideSell {
			return PositionSideShort, true
		}
		return PositionSideLong, true
	case "C":
		if side == SideSell {
			return PositionSideLong, true
		}
		return PositionSideShort, true
	default:
		return "", false
	}
}

// PositionModeRejectReason identifies why a position-mode change was rejected
// (HTTP 409 on PUT /api/v1/account/position-mode or WS positionModeRejected).
type PositionModeRejectReason string

const (
	PositionModeRejectOpenPosition   PositionModeRejectReason = "OpenPosition"
	PositionModeRejectLiveOrder      PositionModeRejectReason = "LiveOrder"
	PositionModeRejectOpenTrigger    PositionModeRejectReason = "OpenTrigger"
	PositionModeRejectUnknownAccount PositionModeRejectReason = "UnknownAccount"
)

// ParsePositionModeRejectReason resolves a position-mode rejection reason string
// (optionally with ":detail") to a typed PositionModeRejectReason.
func ParsePositionModeRejectReason(name string) (PositionModeRejectReason, bool) {
	base := name
	if idx := strings.IndexByte(name, ':'); idx >= 0 {
		base = name[:idx]
	}
	switch PositionModeRejectReason(base) {
	case PositionModeRejectOpenPosition,
		PositionModeRejectLiveOrder,
		PositionModeRejectOpenTrigger,
		PositionModeRejectUnknownAccount:
		return PositionModeRejectReason(base), true
	default:
		return "", false
	}
}

// OrdType is the order type on SBE and WebSocket.
type OrdType uint8

const (
	OrdTypeLimit  OrdType = 0
	OrdTypeMarket OrdType = 1
)

// WSString returns the WebSocket JSON representation ("limit" or "market").
func (o OrdType) WSString() string {
	if o == OrdTypeMarket {
		return "market"
	}
	return "limit"
}

// Tif is the Time-In-Force instruction.
type Tif uint8

const (
	TifGTC Tif = 0
	TifIOC Tif = 1
	TifFOK Tif = 2
)

// WSString returns the WebSocket JSON representation ("gtc", "ioc", or "fok").
func (t Tif) WSString() string {
	switch t {
	case TifIOC:
		return "ioc"
	case TifFOK:
		return "fok"
	default:
		return "gtc"
	}
}

// FIXString returns the FIX 4.4 TimeInForce (59) value ("1", "3", or "4").
func (t Tif) FIXString() string {
	switch t {
	case TifIOC:
		return "3"
	case TifFOK:
		return "4"
	default:
		return "1"
	}
}

// CodMode is the Cancel-on-Disconnect session setting.
type CodMode uint8

const (
	CodAccountDefault CodMode = 0
	CodOn             CodMode = 1
	CodOff            CodMode = 2
)

// WSString returns the WebSocket JSON representation.
func (c CodMode) WSString() string {
	switch c {
	case CodOn:
		return "on"
	case CodOff:
		return "off"
	default:
		return "accountDefault"
	}
}

// CancelBy identifies how an order is referenced in cancel or replace requests.
type CancelBy uint8

const (
	CancelByOrderID CancelBy = 0
	CancelByClOrdID CancelBy = 1
)

// WSString returns the WebSocket JSON representation ("orderId" or "clOrdId").
func (b CancelBy) WSString() string {
	if b == CancelByClOrdID {
		return "clOrdId"
	}
	return "orderId"
}

// TriggerSource identifies the reference price source for a trigger order.
type TriggerSource uint8

const (
	TriggerSourceLast  TriggerSource = 0
	TriggerSourceMark  TriggerSource = 1
	TriggerSourceIndex TriggerSource = 2
)

// WSString returns the WebSocket JSON representation ("last", "mark", or "index").
func (s TriggerSource) WSString() string {
	switch s {
	case TriggerSourceMark:
		return "mark"
	case TriggerSourceIndex:
		return "index"
	default:
		return "last"
	}
}

// FIXString returns the FIX 4.4 TriggerSource (20019) value ("1", "2", or "3").
func (s TriggerSource) FIXString() string {
	switch s {
	case TriggerSourceMark:
		return "2"
	case TriggerSourceIndex:
		return "3"
	default:
		return "1"
	}
}

// TriggerOp is the comparison operator for a trigger level.
type TriggerOp uint8

const (
	TriggerOpAtOrAbove TriggerOp = 0
	TriggerOpAtOrBelow TriggerOp = 1
)

// WSString returns the WebSocket JSON representation ("atOrAbove" or "atOrBelow").
func (o TriggerOp) WSString() string {
	if o == TriggerOpAtOrBelow {
		return "atOrBelow"
	}
	return "atOrAbove"
}

// SubScope is the market-data subscription scope.
type SubScope uint8

const (
	SubScopeInstruments SubScope = 0
	SubScopeAll         SubScope = 1
	SubScopeReference   SubScope = 2
	SubScopeDefinitions SubScope = 3
)

// WSString returns the WebSocket JSON representation.
func (s SubScope) WSString() string {
	switch s {
	case SubScopeAll:
		return "all"
	case SubScopeReference:
		return "reference"
	case SubScopeDefinitions:
		return "definitions"
	default:
		return "instruments"
	}
}

// InstrumentKind identifies the product class of an instrument.
type InstrumentKind uint8

const (
	InstrumentKindSpot      InstrumentKind = 0
	InstrumentKindFuture    InstrumentKind = 1
	InstrumentKindPerpetual InstrumentKind = 2
	InstrumentKindOption    InstrumentKind = 3
)

// PutCall identifies option right.
type PutCall uint8

const (
	PutCallNone PutCall = 0
	PutCallCall PutCall = 1
	PutCallPut  PutCall = 2
)

// InstrumentStatus identifies the lifecycle state of an instrument.
type InstrumentStatus uint8

const (
	InstrumentStatusActive   InstrumentStatus = 0
	InstrumentStatusHalted   InstrumentStatus = 1
	InstrumentStatusSettling InstrumentStatus = 2
	InstrumentStatusExpired  InstrumentStatus = 3
)

// CancelReason identifies why a resting or in-flight order was cancelled.
type CancelReason uint8

const (
	CancelReasonRequested           CancelReason = 0
	CancelReasonIocRemainder        CancelReason = 1
	CancelReasonEngineAbort         CancelReason = 2
	CancelReasonResidualRefused     CancelReason = 3
	CancelReasonSelfTradePrevention CancelReason = 4
	CancelReasonMassCancel          CancelReason = 5
	CancelReasonLiquidation         CancelReason = 6
	CancelReasonAutoDeleverage      CancelReason = 7
	CancelReasonReplaceRejected     CancelReason = 8
	CancelReasonSessionClose        CancelReason = 9
	CancelReasonReduceOnly          CancelReason = 10
	CancelReasonExpired             CancelReason = 11
	CancelReasonPriceBand           CancelReason = 12
)

// WSString returns the WebSocket JSON representation for a CancelReason.
func (r CancelReason) WSString() string {
	switch r {
	case CancelReasonRequested:
		return "requested"
	case CancelReasonIocRemainder:
		return "iocRemainder"
	case CancelReasonEngineAbort:
		return "engineAbort"
	case CancelReasonResidualRefused:
		return "residualRefused"
	case CancelReasonSelfTradePrevention:
		return "selfTradePrevention"
	case CancelReasonMassCancel:
		return "massCancel"
	case CancelReasonLiquidation:
		return "liquidation"
	case CancelReasonAutoDeleverage:
		return "autoDeleverage"
	case CancelReasonReplaceRejected:
		return "replaceRejected"
	case CancelReasonSessionClose:
		return "sessionClose"
	case CancelReasonReduceOnly:
		return "reduceOnly"
	case CancelReasonExpired:
		return "expired"
	case CancelReasonPriceBand:
		return "priceBand"
	default:
		return fmt.Sprintf("unknownCancelReason(%d)", uint8(r))
	}
}

// FIXString returns the FIX Text (58) representation for a CancelReason.
func (r CancelReason) FIXString() string {
	switch r {
	case CancelReasonRequested:
		return "Requested"
	case CancelReasonIocRemainder:
		return "IocRemainder"
	case CancelReasonEngineAbort:
		return "EngineAbort"
	case CancelReasonResidualRefused:
		return "ResidualRefused"
	case CancelReasonSelfTradePrevention:
		return "SelfTradePrevention"
	case CancelReasonMassCancel:
		return "MassCancel"
	case CancelReasonLiquidation:
		return "Liquidation"
	case CancelReasonAutoDeleverage:
		return "AutoDeleverage"
	case CancelReasonReplaceRejected:
		return "ReplaceRejected"
	case CancelReasonSessionClose:
		return "SessionClose"
	case CancelReasonReduceOnly:
		return "ReduceOnly"
	case CancelReasonExpired:
		return "Expired"
	case CancelReasonPriceBand:
		return "PriceBand"
	default:
		return fmt.Sprintf("UnknownCancelReason(%d)", uint8(r))
	}
}

// ExecInst bitflags for SBE NewOrder (101) execInst field.
const (
	ExecInstPostOnly   uint8 = 0x01
	ExecInstReduceOnly uint8 = 0x02
	ExecInstLongLeg    uint8 = 0x04
	ExecInstShortLeg   uint8 = 0x08
)

// TriggerReject reason codes for SBE TriggerRejected (template 126).
const (
	TriggerRejectUnknownAccount     uint8 = 0
	TriggerRejectUnknownInstrument  uint8 = 1
	TriggerRejectInvalid            uint8 = 2
	TriggerRejectDuplicateClOrdID   uint8 = 3
	TriggerRejectUnknownTrigger     uint8 = 4
	TriggerRejectNotOwner           uint8 = 5
	TriggerRejectSession            uint8 = 6
	TriggerRejectQuantityOutOfRange uint8 = 7
	TriggerRejectPositionSide       uint8 = 8
)

// MassCancelScope identifies the scope of a mass cancel request.
type MassCancelScope uint8

const (
	MassCancelScopeAll        MassCancelScope = 0
	MassCancelScopeInstrument MassCancelScope = 1
)

// FIXString returns the FIX MassCancelRequestType (530) value ("7" for all, "1" for instrument).
func (s MassCancelScope) FIXString() string {
	if s == MassCancelScopeInstrument {
		return "1"
	}
	return "7"
}

// MassCancelSide identifies the side filter of a mass cancel request.
type MassCancelSide uint8

const (
	MassCancelSideBuy  MassCancelSide = 0
	MassCancelSideSell MassCancelSide = 1
	MassCancelSideBoth MassCancelSide = 2
)

// WSString returns the WebSocket/REST side filter ("buy", "sell", or "" for both).
func (s MassCancelSide) WSString() string {
	switch s {
	case MassCancelSideBuy:
		return "buy"
	case MassCancelSideSell:
		return "sell"
	default:
		return ""
	}
}

// FIXString returns the FIX Side (54) value ("1", "2", or "" for both).
func (s MassCancelSide) FIXString() string {
	switch s {
	case MassCancelSideBuy:
		return "1"
	case MassCancelSideSell:
		return "2"
	default:
		return ""
	}
}

// MassCancelOutcome identifies the outcome of a mass cancel report.
type MassCancelOutcome uint8

const (
	MassCancelOutcomeApplied  MassCancelOutcome = 0
	MassCancelOutcomeRejected MassCancelOutcome = 1
)

// WebSocket SessionClosed closeReason values.
const (
	// WSCloseReasonTakenOver indicates the order-entry session was closed
	// because another connection opened a session with takeover enabled.
	WSCloseReasonTakenOver = "takenOver"
)

// APIError represents an HTTP error response from the Xynthex REST gateway.
// RetryAfter is populated from the Retry-After header (whole seconds) on HTTP 429 responses.
type APIError struct {
	StatusCode int
	Reason     string
	Param      string
	Detail     string
	Text       string
	SubCode    *int
	RetryAfter *int
	Body       string
}

// Error implements the error interface.
func (e *APIError) Error() string {
	status := fmt.Sprintf("status %d", e.StatusCode)
	if e.RetryAfter != nil {
		status = fmt.Sprintf("status %d, retry after %ds", e.StatusCode, *e.RetryAfter)
	}
	if e.Reason != "" {
		msg := fmt.Sprintf("xynthex api error (%s): %s", status, e.Reason)
		if e.Text != "" {
			msg += fmt.Sprintf(" (%s)", e.Text)
		}
		if e.Param != "" {
			msg += fmt.Sprintf(" (param=%s)", e.Param)
		}
		if e.Detail != "" {
			msg += fmt.Sprintf(": %s", e.Detail)
		}
		return msg
	}
	return fmt.Sprintf("xynthex api error (%s): %s", status, e.Body)
}

// ReasonCode attempts to parse the structured S1 ReasonCode from Reason.
func (e *APIError) ReasonCode() (ReasonCode, bool) {
	return ParseReasonCode(e.Reason)
}

// PositionModeRejectReason attempts to parse a typed PositionModeRejectReason from Reason.
func (e *APIError) PositionModeRejectReason() (PositionModeRejectReason, bool) {
	if e == nil {
		return "", false
	}
	return ParsePositionModeRejectReason(e.Reason)
}
