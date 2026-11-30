package service

import (
	"errors"
	"testing"
	"time"
)

func TestComputeFIFOSingleAndMultiBatch(t *testing.T) {
	d1, _ := time.Parse("2006-01-02", "2026-11-01")
	d2, _ := time.Parse("2006-01-02", "2026-11-05")

	batches := []StockBatchInput{
		{ID: 1, ReceivedDate: d1, InitialQty: "5000", RemainingQty: "2000", TotalCost: "70000", UnitCost: "14"},
		{ID: 2, ReceivedDate: d2, InitialQty: "5000", RemainingQty: "5000", TotalCost: "80000", UnitCost: "16"},
	}

	allocs, totalCost, avail, err := ComputeFIFO(batches, "3500")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if avail != "7000" {
		t.Fatalf("available = %s, want 7000", avail)
	}
	if len(allocs) != 2 {
		t.Fatalf("allocations = %d, want 2", len(allocs))
	}
	// Batch 1: take 2000 out of 5000 -> 28000, newRemaining 0
	if allocs[0].BatchID != 1 || allocs[0].QtyTaken != "2000" || allocs[0].Cost != "28000" || allocs[0].NewRemaining != "0" {
		t.Fatalf("alloc[0] = %+v", allocs[0])
	}
	// Batch 2: take 1500 out of 5000 -> 24000, newRemaining 3500
	if allocs[1].BatchID != 2 || allocs[1].QtyTaken != "1500" || allocs[1].Cost != "24000" || allocs[1].NewRemaining != "3500" {
		t.Fatalf("alloc[1] = %+v", allocs[1])
	}
	if totalCost != "52000" {
		t.Fatalf("totalCost = %s, want 52000", totalCost)
	}
}

func TestComputeFIFOInsufficientStockRejected(t *testing.T) {
	d1, _ := time.Parse("2006-01-02", "2026-11-01")
	batches := []StockBatchInput{
		{ID: 1, ReceivedDate: d1, InitialQty: "1000", RemainingQty: "400", TotalCost: "10000", UnitCost: "10"},
	}

	_, _, avail, err := ComputeFIFO(batches, "500")
	if !errors.Is(err, ErrInsufficientStock) {
		t.Fatalf("expected ErrInsufficientStock, got %v", err)
	}
	if avail != "400" {
		t.Fatalf("available = %s, want 400", avail)
	}
}

func TestComputeFIFOEmptyOrZeroRejected(t *testing.T) {
	if _, _, _, err := ComputeFIFO(nil, "100"); !errors.Is(err, ErrInsufficientStock) {
		t.Fatalf("expected ErrInsufficientStock for empty batches, got %v", err)
	}
	if _, _, _, err := ComputeFIFO(nil, "0"); err == nil {
		t.Fatal("expected error for zero quantity")
	}
	if _, _, _, err := ComputeFIFO(nil, "-5"); err == nil {
		t.Fatal("expected error for negative quantity")
	}
}

func TestComputeFIFOPreciseFraction(t *testing.T) {
	d1, _ := time.Parse("2006-01-02", "2026-11-01")
	batches := []StockBatchInput{
		{ID: 10, ReceivedDate: d1, InitialQty: "3000", RemainingQty: "3000", TotalCost: "10000", UnitCost: "3.333333"},
	}
	allocs, totalCost, _, err := ComputeFIFO(batches, "1500")
	if err != nil {
		t.Fatal(err)
	}
	if allocs[0].Cost != "5000" || totalCost != "5000" {
		t.Fatalf("expected exact 5000 via initial_qty/total_cost ratio, got alloc=%s total=%s", allocs[0].Cost, totalCost)
	}
}
