package service

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

var ErrInsufficientStock = errors.New("insufficient stock")

type StockBatchInput struct {
	ID           int64
	ReceivedDate time.Time
	InitialQty   string
	RemainingQty string
	UnitCost     string
	TotalCost    string
}

type BatchAllocationPlan struct {
	BatchID      int64
	QtyTaken     string
	Cost         string
	NewRemaining string
}

type InsufficientStockError struct {
	Available string
	Requested string
}

func (e *InsufficientStockError) Error() string {
	return fmt.Sprintf("insufficient stock: available %s, requested %s", e.Available, e.Requested)
}

func (e *InsufficientStockError) Unwrap() error {
	return ErrInsufficientStock
}

// FormatRatDecimal formats a rational number as a fixed-scale decimal string
// with trailing zeroes stripped, safe for PostgreSQL NUMERIC parameters.
func FormatRatDecimal(r *big.Rat, scale int) string {
	if r == nil {
		return "0"
	}
	if scale < 0 {
		scale = 0
	}
	s := r.FloatString(scale)
	if scale > 0 && strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimSuffix(s, ".")
	}
	if s == "" || s == "-" || s == "-0" {
		return "0"
	}
	return s
}

// ComputeFIFO validates that total remaining stock across batches covers requestedQty
// and computes per-batch allocations in slice order (caller must pass batches ordered FIFO).
func ComputeFIFO(batches []StockBatchInput, requestedQty string) (allocations []BatchAllocationPlan, totalCost string, availableQty string, err error) {
	req, ok := new(big.Rat).SetString(strings.TrimSpace(requestedQty))
	if !ok || req.Sign() <= 0 {
		return nil, "", "0", fmt.Errorf("invalid requested quantity %q", requestedQty)
	}

	available := new(big.Rat)
	parsedRemaining := make([]*big.Rat, len(batches))
	for i, b := range batches {
		rem, ok := new(big.Rat).SetString(strings.TrimSpace(b.RemainingQty))
		if !ok || rem.Sign() < 0 {
			return nil, "", "0", fmt.Errorf("invalid batch %d remaining quantity %q", b.ID, b.RemainingQty)
		}
		parsedRemaining[i] = rem
		available.Add(available, rem)
	}

	availStr := FormatRatDecimal(available, 6)
	if available.Cmp(req) < 0 {
		return nil, "", availStr, &InsufficientStockError{
			Available: availStr,
			Requested: FormatRatDecimal(req, 6),
		}
	}

	need := new(big.Rat).Set(req)
	totalCostRat := new(big.Rat)
	allocations = make([]BatchAllocationPlan, 0)

	for i, b := range batches {
		if need.Sign() <= 0 {
			break
		}
		rem := parsedRemaining[i]
		if rem.Sign() <= 0 {
			continue
		}

		take := new(big.Rat).Set(need)
		if rem.Cmp(take) < 0 {
			take.Set(rem)
		}

		costRat, err := computeBatchSliceCost(b, take, rem)
		if err != nil {
			return nil, "", availStr, err
		}

		newRem := new(big.Rat).Sub(rem, take)
		costRoundedStr := FormatRatDecimal(costRat, 2)
		costRoundedRat, _ := new(big.Rat).SetString(costRoundedStr)
		if costRoundedRat != nil {
			totalCostRat.Add(totalCostRat, costRoundedRat)
		}

		allocations = append(allocations, BatchAllocationPlan{
			BatchID:      b.ID,
			QtyTaken:     FormatRatDecimal(take, 6),
			Cost:         costRoundedStr,
			NewRemaining: FormatRatDecimal(newRem, 6),
		})

		need.Sub(need, take)
	}

	return allocations, FormatRatDecimal(totalCostRat, 2), availStr, nil
}

func computeBatchSliceCost(b StockBatchInput, take, rem *big.Rat) (*big.Rat, error) {
	if strings.TrimSpace(b.InitialQty) != "" && strings.TrimSpace(b.TotalCost) != "" {
		initQty, okInit := new(big.Rat).SetString(strings.TrimSpace(b.InitialQty))
		totCost, okCost := new(big.Rat).SetString(strings.TrimSpace(b.TotalCost))
		if okInit && okCost && initQty.Sign() > 0 && totCost.Sign() >= 0 {
			if take.Cmp(rem) == 0 && rem.Cmp(initQty) == 0 {
				return totCost, nil
			}
			// (take / initial_qty) * total_cost avoids intermediate unit_cost rounding drift
			ratio := new(big.Rat).Quo(take, initQty)
			return new(big.Rat).Mul(ratio, totCost), nil
		}
	}

	unitCost, ok := new(big.Rat).SetString(strings.TrimSpace(b.UnitCost))
	if !ok || unitCost.Sign() < 0 {
		return nil, fmt.Errorf("invalid batch %d unit cost %q", b.ID, b.UnitCost)
	}
	return new(big.Rat).Mul(take, unitCost), nil
}
