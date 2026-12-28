// SPDX-License-Identifier: MIT

package book

import (
	"errors"
	"testing"

	"github.com/quantstratum/xynthex-go/rest"
	"github.com/quantstratum/xynthex-go/sbe"
	"github.com/quantstratum/xynthex-go/types"
	"github.com/quantstratum/xynthex-go/ws"
)

func TestLocalBookRESTAndWSQueueTracking(t *testing.T) {
	b := New(42)

	// Delta before snapshot must fail.
	if err := b.ApplyWSDelta(&ws.BookDeltaMsg{Instrument: 42, InstSeq: 1}); !errors.Is(err, ErrNotInitialized) {
		t.Fatalf("expected ErrNotInitialized, got %v", err)
	}

	// Instrument mismatch must fail.
	if err := b.ApplyRESTSnapshot(&rest.BookSnapshot{Instrument: 99, InstSeq: 1, Part: 0, LastPart: true}); !errors.Is(err, ErrInstrumentMismatch) {
		t.Fatalf("expected ErrInstrumentMismatch, got %v", err)
	}

	// Multi-part WS snapshot with FIFO queues.
	err := b.ApplyWSSnapshot(&ws.BookSnapshotMsg{
		BookSnapshot: rest.BookSnapshot{
			Instrument: 42,
			InstSeq:    10,
			Part:       0,
			LastPart:   false,
			Levels: []rest.BookLevel{
				{
					Side:  "bid",
					Price: types.Uint128FromUint64(3001),
					Qty:   12,
					Orders: []rest.LevelOrder{
						{OrderID: 5001, Qty: 2},
						{OrderID: 5002, Qty: 4},
						{OrderID: 5003, Qty: 6},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("ApplyWSSnapshot part 0: %v", err)
	}
	if b.Initialized() {
		t.Fatal("book should not be initialized before LastPart")
	}

	err = b.ApplyWSSnapshot(&ws.BookSnapshotMsg{
		BookSnapshot: rest.BookSnapshot{
			Instrument: 42,
			InstSeq:    10,
			Part:       1,
			LastPart:   true,
			Levels: []rest.BookLevel{
				{
					Side:  "bid",
					Price: types.Uint128FromUint64(3000),
					Qty:   5,
					Orders: []rest.LevelOrder{
						{OrderID: 5004, Qty: 5},
					},
				},
				{
					Side:  "ask",
					Price: types.Uint128FromUint64(3005),
					Qty:   7,
					Orders: []rest.LevelOrder{
						{OrderID: 6001, Qty: 3},
						{OrderID: 6002, Qty: 4},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("ApplyWSSnapshot part 1: %v", err)
	}
	if !b.Initialized() || b.InstSeq() != 10 {
		t.Fatalf("expected initialized at seq 10, got init=%v seq=%d", b.Initialized(), b.InstSeq())
	}

	// Bids sorted descending (best first), asks sorted ascending (best first).
	bids := b.Bids()
	if len(bids) != 2 || bids[0].Price.Lo != 3001 || bids[1].Price.Lo != 3000 {
		t.Fatalf("unexpected Bids order: %+v", bids)
	}
	asks := b.Asks()
	if len(asks) != 1 || asks[0].Price.Lo != 3005 {
		t.Fatalf("unexpected Asks order: %+v", asks)
	}

	// Verify FindOrder queue positions and lots ahead.
	pos1, ok := b.FindOrder(5001)
	if !ok || pos1.Side != types.SideBuy || pos1.Price.Lo != 3001 || pos1.Index != 0 || pos1.Qty != 2 || pos1.LotsAhead != 0 {
		t.Fatalf("unexpected FindOrder(5001): %+v ok=%v", pos1, ok)
	}
	pos3, ok := b.FindOrder(5003)
	if !ok || pos3.Side != types.SideBuy || pos3.Price.Lo != 3001 || pos3.Index != 2 || pos3.Qty != 6 || pos3.LotsAhead != 6 {
		t.Fatalf("unexpected FindOrder(5003): %+v ok=%v", pos3, ok)
	}
	posAsk, ok := b.FindOrder(6002)
	if !ok || posAsk.Side != types.SideSell || posAsk.Price.Lo != 3005 || posAsk.Index != 1 || posAsk.Qty != 4 || posAsk.LotsAhead != 3 {
		t.Fatalf("unexpected FindOrder(6002): %+v ok=%v", posAsk, ok)
	}

	// Stale WS delta (InstSeq <= 10) must be ignored.
	if err := b.ApplyWSDelta(&ws.BookDeltaMsg{
		Instrument: 42,
		InstSeq:    10,
		Levels:     []rest.BookLevel{{Side: "bid", Price: types.Uint128FromUint64(3001), Qty: 0}},
	}); err != nil {
		t.Fatalf("stale delta: %v", err)
	}
	if _, ok := b.FindOrder(5001); !ok {
		t.Fatal("stale delta must not mutate book")
	}

	// WS delta: iceberg 5001 fills its visible tranche and refills at the back of 3001; 3000 empties.
	if err := b.ApplyWSDelta(&ws.BookDeltaMsg{
		Instrument: 42,
		InstSeq:    11,
		Levels: []rest.BookLevel{
			{
				Side:  "bid",
				Price: types.Uint128FromUint64(3001),
				Qty:   12,
				Orders: []rest.LevelOrder{
					{OrderID: 5002, Qty: 4},
					{OrderID: 5003, Qty: 6},
					{OrderID: 5001, Qty: 2},
				},
			},
			{
				Side:  "bid",
				Price: types.Uint128FromUint64(3000),
				Qty:   0,
			},
		},
	}); err != nil {
		t.Fatalf("ApplyWSDelta seq 11: %v", err)
	}

	// 5001 moved to index 2 with 10 lots ahead (4 + 6).
	pos1After, ok := b.FindOrder(5001)
	if !ok || pos1After.Index != 2 || pos1After.Qty != 2 || pos1After.LotsAhead != 10 {
		t.Fatalf("unexpected FindOrder(5001) after refill: %+v ok=%v", pos1After, ok)
	}
	// 5004 on emptied level 3000 must be gone.
	if _, ok := b.FindOrder(5004); ok {
		t.Fatal("expected order 5004 on removed level to be absent")
	}
	if len(b.Bids()) != 1 {
		t.Fatalf("expected 1 bid level remaining, got %d", len(b.Bids()))
	}
}

func TestLocalBookSBESnapshotDeltaAndOrders(t *testing.T) {
	b := New(7)

	// 1. Multi-part SBE BookSnapshot (10).
	if err := b.ApplySBESnapshot(&sbe.BookSnapshot{
		Instrument: 7,
		InstSeq:    20,
		Part:       0,
		LastPart:   false,
		Levels: []sbe.BookLevel{
			{Side: types.SideBuy, Price: types.Uint128FromUint64(10000), Qty: 15},
		},
	}); err != nil {
		t.Fatalf("ApplySBESnapshot part 0: %v", err)
	}
	if err := b.ApplySBESnapshot(&sbe.BookSnapshot{
		Instrument: 7,
		InstSeq:    20,
		Part:       1,
		LastPart:   true,
		Levels: []sbe.BookLevel{
			{Side: types.SideSell, Price: types.Uint128FromUint64(10005), Qty: 8},
		},
	}); err != nil {
		t.Fatalf("ApplySBESnapshot part 1: %v", err)
	}

	// 2. Multi-part SBE BookOrders (25) for the same InstSeq=20.
	if err := b.ApplySBEOrders(&sbe.BookOrders{
		Instrument: 7,
		InstSeq:    20,
		Part:       0,
		LastPart:   false,
		Orders: []sbe.BookOrder{
			{Side: types.SideBuy, Price: types.Uint128FromUint64(10000), OrderID: 101, Qty: 5},
			{Side: types.SideBuy, Price: types.Uint128FromUint64(10000), OrderID: 102, Qty: 10},
		},
	}); err != nil {
		t.Fatalf("ApplySBEOrders part 0: %v", err)
	}
	if err := b.ApplySBEOrders(&sbe.BookOrders{
		Instrument: 7,
		InstSeq:    20,
		Part:       1,
		LastPart:   true,
		Orders: []sbe.BookOrder{
			{Side: types.SideSell, Price: types.Uint128FromUint64(10005), OrderID: 201, Qty: 8},
		},
	}); err != nil {
		t.Fatalf("ApplySBEOrders part 1: %v", err)
	}

	pos102, ok := b.FindOrder(102)
	if !ok || pos102.Side != types.SideBuy || pos102.Price.Lo != 10000 || pos102.Index != 1 || pos102.Qty != 10 || pos102.LotsAhead != 5 {
		t.Fatalf("unexpected FindOrder(102): %+v ok=%v", pos102, ok)
	}

	// 3. SBE BookDelta (11) at InstSeq=21 updates bid 10000 to Qty=12 and removes ask 10005.
	if err := b.ApplySBEDelta(&sbe.BookDelta{
		Instrument: 7,
		InstSeq:    21,
		Part:       0,
		LastPart:   true,
		Levels: []sbe.BookLevel{
			{Side: types.SideBuy, Price: types.Uint128FromUint64(10000), Qty: 12},
			{Side: types.SideSell, Price: types.Uint128FromUint64(10005), Qty: 0},
		},
	}); err != nil {
		t.Fatalf("ApplySBEDelta: %v", err)
	}
	if _, ok := b.FindOrder(201); ok {
		t.Fatal("ask order 201 should be removed after delta qty=0")
	}

	// 4. Following SBE BookOrders (25) at InstSeq=21 delivers the new queue for bid 10000.
	if err := b.ApplySBEOrders(&sbe.BookOrders{
		Instrument: 7,
		InstSeq:    21,
		Part:       0,
		LastPart:   true,
		Orders: []sbe.BookOrder{
			{Side: types.SideBuy, Price: types.Uint128FromUint64(10000), OrderID: 102, Qty: 10},
			{Side: types.SideBuy, Price: types.Uint128FromUint64(10000), OrderID: 101, Qty: 2},
		},
	}); err != nil {
		t.Fatalf("ApplySBEOrders seq 21: %v", err)
	}

	pos101, ok := b.FindOrder(101)
	if !ok || pos101.Index != 1 || pos101.Qty != 2 || pos101.LotsAhead != 10 {
		t.Fatalf("unexpected FindOrder(101) after SBE refill: %+v ok=%v", pos101, ok)
	}

	// Unexpected part number returns ErrUnexpectedPart.
	if err := b.ApplySBEOrders(&sbe.BookOrders{
		Instrument: 7,
		InstSeq:    22,
		Part:       2,
		LastPart:   true,
	}); !errors.Is(err, ErrUnexpectedPart) {
		t.Fatalf("expected ErrUnexpectedPart, got %v", err)
	}
}
