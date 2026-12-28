// SPDX-License-Identifier: MIT

// Package book maintains a local L2/L3 order book from Xynthex REST, WebSocket,
// and SBE Market Data streams, tracking per-level FIFO queues and order queue
// positions (ADR 0032).
package book

import (
	"errors"
	"fmt"
	"sort"

	"github.com/quantstratum/xynthex-go/rest"
	"github.com/quantstratum/xynthex-go/sbe"
	"github.com/quantstratum/xynthex-go/types"
	"github.com/quantstratum/xynthex-go/ws"
)

// Errors returned by LocalBook update methods.
var (
	ErrNilMessage         = errors.New("book: nil message")
	ErrInstrumentMismatch = errors.New("book: instrument mismatch")
	ErrNotInitialized     = errors.New("book: snapshot required before applying deltas")
	ErrUnexpectedPart     = errors.New("book: unexpected multi-part sequence")
	ErrInvalidSide        = errors.New("book: invalid book side")
)

// Order is one visible resting order inside a price level's FIFO queue.
type Order struct {
	OrderID uint64
	Qty     uint64
}

// Level is one aggregated price level with its optional FIFO order queue.
type Level struct {
	Side   types.Side
	Price  types.Uint128
	Qty    uint64
	Orders []Order
}

// OrderPosition describes a resting order's queue placement within the book.
type OrderPosition struct {
	Side      types.Side
	Price     types.Uint128
	Index     int    // 0-based position in the level's FIFO queue
	Qty       uint64 // visible lots of this order
	LotsAhead uint64 // sum of visible lots ahead of this order at the same price
}

type levelKey struct {
	side  types.Side
	price types.Uint128
}

type stagedLevel struct {
	side   types.Side
	price  types.Uint128
	qty    uint64
	orders []Order
}

type snapshotStaging struct {
	active   bool
	instSeq  uint64
	nextPart uint32
	levels   []stagedLevel
}

type deltaStaging struct {
	active   bool
	instSeq  uint64
	nextPart uint32
	levels   []sbe.BookLevel
}

type ordersStaging struct {
	active   bool
	instSeq  uint64
	nextPart uint32
	orders   []sbe.BookOrder
}

// LocalBook maintains an in-memory order book for a single instrument,
// applying REST/WS snapshots and deltas as well as SBE BookSnapshot (10),
// BookDelta (11), and BookOrders (25) messages.
//
// LocalBook is not concurrency-safe; callers sharing an instance across
// goroutines must synchronize externally.
type LocalBook struct {
	instrument      uint32
	instSeq         uint64
	initialized     bool
	lastWasSnapshot bool

	bids       map[types.Uint128]*Level
	asks       map[types.Uint128]*Level
	orderIndex map[uint64]levelKey

	snapPending   snapshotStaging
	deltaPending  deltaStaging
	ordersPending ordersStaging
}

// New creates an empty LocalBook for the given instrument ID.
func New(instrument uint32) *LocalBook {
	return &LocalBook{
		instrument: instrument,
		bids:       make(map[types.Uint128]*Level),
		asks:       make(map[types.Uint128]*Level),
		orderIndex: make(map[uint64]levelKey),
	}
}

// Instrument returns the instrument ID tracked by this book.
func (b *LocalBook) Instrument() uint32 {
	return b.instrument
}

// InstSeq returns the latest committed instrument sequence number.
func (b *LocalBook) InstSeq() uint64 {
	return b.instSeq
}

// Initialized reports whether at least one complete snapshot has been committed.
func (b *LocalBook) Initialized() bool {
	return b.initialized
}

// Reset clears all book state, queues, and in-progress multi-part buffers.
func (b *LocalBook) Reset() {
	b.instSeq = 0
	b.initialized = false
	b.lastWasSnapshot = false
	clear(b.bids)
	clear(b.asks)
	clear(b.orderIndex)
	b.snapPending = snapshotStaging{}
	b.deltaPending = deltaStaging{}
	b.ordersPending = ordersStaging{}
}

// ApplyRESTSnapshot applies a REST BookSnapshot (GET /api/v1/book/{id}).
func (b *LocalBook) ApplyRESTSnapshot(snap *rest.BookSnapshot) error {
	if snap == nil {
		return ErrNilMessage
	}
	return b.applyJSONSnapshot(snap.Instrument, uint64(snap.InstSeq), snap.Part, snap.LastPart, snap.Levels)
}

// ApplyWSSnapshot applies a WebSocket bookSnapshot message (single- or multi-part).
func (b *LocalBook) ApplyWSSnapshot(msg *ws.BookSnapshotMsg) error {
	if msg == nil {
		return ErrNilMessage
	}
	return b.applyJSONSnapshot(msg.Instrument, uint64(msg.InstSeq), msg.Part, msg.LastPart, msg.Levels)
}

func (b *LocalBook) applyJSONSnapshot(instrument uint32, instSeq uint64, part uint32, lastPart bool, levels []rest.BookLevel) error {
	if instrument != b.instrument {
		return fmt.Errorf("%w: got %d, want %d", ErrInstrumentMismatch, instrument, b.instrument)
	}
	staged := make([]stagedLevel, 0, len(levels))
	for _, lv := range levels {
		side, err := parseBookSide(lv.Side)
		if err != nil {
			return err
		}
		var orders []Order
		if len(lv.Orders) > 0 {
			orders = make([]Order, len(lv.Orders))
			for i, o := range lv.Orders {
				orders[i] = Order{OrderID: uint64(o.OrderID), Qty: uint64(o.Qty)}
			}
		}
		staged = append(staged, stagedLevel{
			side:   side,
			price:  lv.Price,
			qty:    uint64(lv.Qty),
			orders: orders,
		})
	}
	return b.stageSnapshotPart(instSeq, part, lastPart, staged)
}

// ApplyWSDelta applies a WebSocket bookDelta message.
// Stale deltas (InstSeq <= current InstSeq) are ignored cleanly.
func (b *LocalBook) ApplyWSDelta(msg *ws.BookDeltaMsg) error {
	if msg == nil {
		return ErrNilMessage
	}
	if msg.Instrument != b.instrument {
		return fmt.Errorf("%w: got %d, want %d", ErrInstrumentMismatch, msg.Instrument, b.instrument)
	}
	if !b.initialized {
		return ErrNotInitialized
	}
	seq := uint64(msg.InstSeq)
	if seq <= b.instSeq {
		return nil
	}
	parsed := make([]stagedLevel, 0, len(msg.Levels))
	for _, lv := range msg.Levels {
		side, err := parseBookSide(lv.Side)
		if err != nil {
			return err
		}
		var orders []Order
		if len(lv.Orders) > 0 {
			orders = make([]Order, len(lv.Orders))
			for i, o := range lv.Orders {
				orders[i] = Order{OrderID: uint64(o.OrderID), Qty: uint64(o.Qty)}
			}
		}
		parsed = append(parsed, stagedLevel{
			side:   side,
			price:  lv.Price,
			qty:    uint64(lv.Qty),
			orders: orders,
		})
	}
	for _, lv := range parsed {
		b.applyLevelReplace(lv.side, lv.price, lv.qty, lv.orders)
	}
	b.instSeq = seq
	b.lastWasSnapshot = false
	return nil
}

// ApplySBESnapshot applies an SBE BookSnapshot (template 10) message (single- or multi-part).
func (b *LocalBook) ApplySBESnapshot(msg *sbe.BookSnapshot) error {
	if msg == nil {
		return ErrNilMessage
	}
	if msg.Instrument != b.instrument {
		return fmt.Errorf("%w: got %d, want %d", ErrInstrumentMismatch, msg.Instrument, b.instrument)
	}
	staged := make([]stagedLevel, len(msg.Levels))
	for i, lv := range msg.Levels {
		staged[i] = stagedLevel{
			side:  lv.Side,
			price: lv.Price,
			qty:   lv.Qty,
		}
	}
	return b.stageSnapshotPart(msg.InstSeq, msg.Part, msg.LastPart, staged)
}

// ApplySBEDelta applies an SBE BookDelta (template 11) message (single- or multi-part).
// Stale deltas (InstSeq <= current InstSeq) are ignored cleanly.
func (b *LocalBook) ApplySBEDelta(msg *sbe.BookDelta) error {
	if msg == nil {
		return ErrNilMessage
	}
	if msg.Instrument != b.instrument {
		return fmt.Errorf("%w: got %d, want %d", ErrInstrumentMismatch, msg.Instrument, b.instrument)
	}
	if !b.initialized {
		return ErrNotInitialized
	}
	if msg.InstSeq <= b.instSeq {
		return nil
	}
	if msg.Part == 0 {
		b.deltaPending = deltaStaging{
			active:   true,
			instSeq:  msg.InstSeq,
			nextPart: 1,
			levels:   append([]sbe.BookLevel(nil), msg.Levels...),
		}
	} else {
		if !b.deltaPending.active || b.deltaPending.instSeq != msg.InstSeq || msg.Part != b.deltaPending.nextPart {
			return fmt.Errorf("%w: delta instSeq=%d part=%d", ErrUnexpectedPart, msg.InstSeq, msg.Part)
		}
		b.deltaPending.levels = append(b.deltaPending.levels, msg.Levels...)
		b.deltaPending.nextPart++
	}
	if !msg.LastPart {
		return nil
	}
	for _, lv := range b.deltaPending.levels {
		b.applyLevelReplace(lv.Side, lv.Price, lv.Qty, nil)
	}
	b.instSeq = msg.InstSeq
	b.lastWasSnapshot = false
	b.deltaPending = deltaStaging{}
	return nil
}

// ApplySBEOrders applies an SBE BookOrders (template 25) message (single- or multi-part).
// BookOrders follows BookSnapshot or BookDelta under the same InstSeq and replaces
// the FIFO queue of each level present in the message.
func (b *LocalBook) ApplySBEOrders(msg *sbe.BookOrders) error {
	if msg == nil {
		return ErrNilMessage
	}
	if msg.Instrument != b.instrument {
		return fmt.Errorf("%w: got %d, want %d", ErrInstrumentMismatch, msg.Instrument, b.instrument)
	}
	if !b.initialized {
		return ErrNotInitialized
	}
	if msg.InstSeq < b.instSeq {
		return nil
	}
	if msg.Part == 0 {
		b.ordersPending = ordersStaging{
			active:   true,
			instSeq:  msg.InstSeq,
			nextPart: 1,
			orders:   append([]sbe.BookOrder(nil), msg.Orders...),
		}
	} else {
		if !b.ordersPending.active || b.ordersPending.instSeq != msg.InstSeq || msg.Part != b.ordersPending.nextPart {
			return fmt.Errorf("%w: orders instSeq=%d part=%d", ErrUnexpectedPart, msg.InstSeq, msg.Part)
		}
		b.ordersPending.orders = append(b.ordersPending.orders, msg.Orders...)
		b.ordersPending.nextPart++
	}
	if !msg.LastPart {
		return nil
	}

	if b.lastWasSnapshot && msg.InstSeq == b.instSeq {
		clear(b.orderIndex)
		for _, lv := range b.bids {
			lv.Orders = nil
		}
		for _, lv := range b.asks {
			lv.Orders = nil
		}
	}

	grouped := make(map[levelKey][]Order)
	orderKeys := make([]levelKey, 0)
	for _, o := range b.ordersPending.orders {
		k := levelKey{side: o.Side, price: o.Price}
		if _, exists := grouped[k]; !exists {
			orderKeys = append(orderKeys, k)
		}
		grouped[k] = append(grouped[k], Order{OrderID: o.OrderID, Qty: o.Qty})
	}
	for _, k := range orderKeys {
		orders := grouped[k]
		sideMap := b.sideMap(k.side)
		existing := sideMap[k.price]
		var qty uint64
		if existing != nil {
			qty = existing.Qty
		} else {
			for _, o := range orders {
				qty += o.Qty
			}
		}
		b.applyLevelReplace(k.side, k.price, qty, orders)
	}
	if msg.InstSeq > b.instSeq {
		b.instSeq = msg.InstSeq
	}
	b.ordersPending = ordersStaging{}
	return nil
}

func (b *LocalBook) stageSnapshotPart(instSeq uint64, part uint32, lastPart bool, levels []stagedLevel) error {
	if part == 0 {
		b.snapPending = snapshotStaging{
			active:   true,
			instSeq:  instSeq,
			nextPart: 1,
			levels:   levels,
		}
	} else {
		if !b.snapPending.active || b.snapPending.instSeq != instSeq || part != b.snapPending.nextPart {
			return fmt.Errorf("%w: snapshot instSeq=%d part=%d", ErrUnexpectedPart, instSeq, part)
		}
		b.snapPending.levels = append(b.snapPending.levels, levels...)
		b.snapPending.nextPart++
	}
	if !lastPart {
		return nil
	}

	clear(b.bids)
	clear(b.asks)
	clear(b.orderIndex)
	for _, lv := range b.snapPending.levels {
		if lv.qty == 0 {
			continue
		}
		b.applyLevelReplace(lv.side, lv.price, lv.qty, lv.orders)
	}
	b.instSeq = instSeq
	b.initialized = true
	b.lastWasSnapshot = true
	b.snapPending = snapshotStaging{}
	b.deltaPending = deltaStaging{}
	b.ordersPending = ordersStaging{}
	return nil
}

func (b *LocalBook) sideMap(side types.Side) map[types.Uint128]*Level {
	if side == types.SideSell {
		return b.asks
	}
	return b.bids
}

func (b *LocalBook) applyLevelReplace(side types.Side, price types.Uint128, qty uint64, orders []Order) {
	sideMap := b.sideMap(side)
	if old, ok := sideMap[price]; ok {
		for _, o := range old.Orders {
			if loc, exists := b.orderIndex[o.OrderID]; exists && loc.side == side && loc.price == price {
				delete(b.orderIndex, o.OrderID)
			}
		}
	}
	if qty == 0 {
		delete(sideMap, price)
		return
	}
	var cp []Order
	if len(orders) > 0 {
		cp = make([]Order, len(orders))
		copy(cp, orders)
		for _, o := range cp {
			b.orderIndex[o.OrderID] = levelKey{side: side, price: price}
		}
	}
	sideMap[price] = &Level{
		Side:   side,
		Price:  price,
		Qty:    qty,
		Orders: cp,
	}
}

// Bids returns a snapshot of all bid levels sorted best (highest) price first.
func (b *LocalBook) Bids() []Level {
	out := make([]Level, 0, len(b.bids))
	for _, lv := range b.bids {
		out = append(out, cloneLevel(lv))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Price.Cmp(out[j].Price) > 0
	})
	return out
}

// Asks returns a snapshot of all ask levels sorted best (lowest) price first.
func (b *LocalBook) Asks() []Level {
	out := make([]Level, 0, len(b.asks))
	for _, lv := range b.asks {
		out = append(out, cloneLevel(lv))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Price.Cmp(out[j].Price) < 0
	})
	return out
}

// Level returns a copy of the price level for the given side and price, if present.
func (b *LocalBook) Level(side types.Side, price types.Uint128) (Level, bool) {
	lv, ok := b.sideMap(side)[price]
	if !ok {
		return Level{}, false
	}
	return cloneLevel(lv), true
}

// FindOrder locates a resting order by its exchange orderId and returns its
// side, price, 0-based queue index, visible quantity, and lots ahead in the queue.
func (b *LocalBook) FindOrder(orderID uint64) (OrderPosition, bool) {
	loc, ok := b.orderIndex[orderID]
	if !ok {
		return OrderPosition{}, false
	}
	lv, ok := b.sideMap(loc.side)[loc.price]
	if !ok {
		return OrderPosition{}, false
	}
	var ahead uint64
	for i, o := range lv.Orders {
		if o.OrderID == orderID {
			return OrderPosition{
				Side:      loc.side,
				Price:     loc.price,
				Index:     i,
				Qty:       o.Qty,
				LotsAhead: ahead,
			}, true
		}
		ahead += o.Qty
	}
	return OrderPosition{}, false
}

func cloneLevel(lv *Level) Level {
	var orders []Order
	if len(lv.Orders) > 0 {
		orders = make([]Order, len(lv.Orders))
		copy(orders, lv.Orders)
	}
	return Level{
		Side:   lv.Side,
		Price:  lv.Price,
		Qty:    lv.Qty,
		Orders: orders,
	}
}

func parseBookSide(s string) (types.Side, error) {
	switch s {
	case "bid", "buy":
		return types.SideBuy, nil
	case "ask", "sell":
		return types.SideSell, nil
	default:
		return 0, fmt.Errorf("%w: %q", ErrInvalidSide, s)
	}
}
