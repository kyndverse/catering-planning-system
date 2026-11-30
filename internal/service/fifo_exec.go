package service

import (
	"database/sql"
	"errors"
	"fmt"
	"golang-web/internal/model"
	"golang-web/internal/repository"
	"golang-web/internal/view"
	"math/big"
	"strconv"
	"strings"
	"time"
)

const (
	UsageKindIngredient = "ingredient"
	UsageKindComponent  = "component"
)

type MaterialUsageInput struct {
	Kind     string
	TargetID int64
	Quantity string
}

// ParseUsageTarget parses "ingredient:4" or "component:2" (and supports legacy "recipe:2" as component).
func ParseUsageTarget(raw string) (kind string, id int64, ok bool) {
	k, idStr, found := strings.Cut(strings.TrimSpace(raw), ":")
	if !found {
		return "", 0, false
	}
	if k == model.ItemKindRecipe {
		k = UsageKindComponent
	}
	if k != UsageKindIngredient && k != UsageKindComponent {
		return "", 0, false
	}
	parsed, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || parsed <= 0 {
		return "", 0, false
	}
	return k, parsed, true
}

// ParseMaterialUsageInputs validates parallel item/quantity form slices.
func ParseMaterialUsageInputs(items, quantities []string) ([]MaterialUsageInput, string) {
	if len(items) == 0 || len(items) != len(quantities) {
		return nil, "Daftar pemakaian bahan tidak valid"
	}

	out := make([]MaterialUsageInput, 0, len(items))
	for i := range items {
		rawItem := strings.TrimSpace(items[i])
		rawQty := strings.TrimSpace(quantities[i])
		if rawItem == "" && rawQty == "" {
			continue
		}
		if rawQty == "0" || rawQty == "0.0" || rawQty == "0.00" {
			// Skip lines where user explicitly leaves 0 unused
			continue
		}
		kind, targetID, ok := ParseUsageTarget(rawItem)
		if !ok {
			return nil, "Pilih bahan baku atau komponen yang valid pada daftar pemakaian"
		}
		qty, ok := ParsePositiveQuantity(rawQty)
		if !ok {
			return nil, "Jumlah pemakaian tiap bahan harus angka lebih dari 0 (maksimal 6 angka desimal)"
		}
		out = append(out, MaterialUsageInput{
			Kind:     kind,
			TargetID: targetID,
			Quantity: qty,
		})
	}

	if len(out) == 0 {
		return nil, "Minimal satu bahan baku atau komponen harus diisi jumlah pemakaiannya (> 0)"
	}
	return out, ""
}

// ScaleRecipeItems scales direct recipe items from yieldQty to targetQty.
func ScaleRecipeItems(yieldQty, targetQty string, items []model.RecipeDirectItem) ([]model.ProductionPlannedItem, error) {
	yieldRat, err := parseRat(yieldQty)
	if err != nil || yieldRat.Sign() <= 0 {
		return nil, fmt.Errorf("invalid recipe yield_qty %q", yieldQty)
	}
	targetRat, err := parseRat(targetQty)
	if err != nil || targetRat.Sign() <= 0 {
		return nil, fmt.Errorf("invalid target_qty %q", targetQty)
	}
	factor := new(big.Rat).Quo(targetRat, yieldRat)

	out := make([]model.ProductionPlannedItem, 0, len(items))
	for _, it := range items {
		perYield, err := parseRat(it.QtyPerYield)
		if err != nil {
			return nil, err
		}
		planned := new(big.Rat).Mul(perYield, factor)
		plannedStr := FormatRatDecimal(planned, 4)
		out = append(out, model.ProductionPlannedItem{
			Kind:           it.Kind,
			TargetID:       it.TargetID,
			Name:           it.Name,
			Unit:           it.Unit,
			PlannedQty:     plannedStr,
			ActualQty:      plannedStr,
			AvailableStock: it.AvailableStock,
		})
	}
	return out, nil
}

// AllocateMaterialsTx validates stock and performs FIFO deductions for all items in a single transaction.
func AllocateMaterialsTx(
	tx *sql.Tx,
	stockRepo *repository.StockRepository,
	compRepo *repository.ComponentRepository,
	usageDate, prodDate time.Time,
	compProdID, menuProdID *int64,
	inputs []MaterialUsageInput,
	note string,
) (totalCost string, userErr string, err error) {
	totalRat := new(big.Rat)
	for _, in := range inputs {
		costStr, uErr, err := allocateSingleMaterialTx(tx, stockRepo, compRepo, usageDate, prodDate, compProdID, menuProdID, in, note)
		if err != nil {
			return "", "", err
		}
		if uErr != "" {
			return "", uErr, nil
		}
		costRat, ok := new(big.Rat).SetString(costStr)
		if ok {
			totalRat.Add(totalRat, costRat)
		}
	}
	return FormatRatDecimal(totalRat, 2), "", nil
}

func allocateSingleMaterialTx(
	tx *sql.Tx,
	stockRepo *repository.StockRepository,
	compRepo *repository.ComponentRepository,
	usageDate, prodDate time.Time,
	compProdID, menuProdID *int64,
	in MaterialUsageInput,
	note string,
) (cost string, userErr string, err error) {
	switch in.Kind {
	case UsageKindIngredient:
		ing, err := stockRepo.LockIngredient(tx, in.TargetID)
		if errors.Is(err, sql.ErrNoRows) {
			return "", "Bahan baku tidak ditemukan", nil
		}
		if err != nil {
			return "", "", err
		}
		batches, err := stockRepo.LockIngredientBatches(tx, in.TargetID)
		if err != nil {
			return "", "", err
		}
		allocs, totalCost, err := runFIFOForStock(batches, in.Quantity)
		if err != nil {
			var ie *InsufficientStockError
			if errors.As(err, &ie) {
				return "", fmt.Sprintf(
					"Stok %s tidak mencukupi (tersedia %s %s, dibutuhkan %s %s)",
					ing.Name, view.FormatQuantity(ie.Available), ing.BaseUnit, view.FormatQuantity(ie.Requested), ing.BaseUnit,
				), nil
			}
			return "", "", err
		}

		movID, err := stockRepo.InsertUsageMovement(tx, in.TargetID, usageDate, NegateForUsage(in.Quantity), prodDate, totalCost, note)
		if err != nil {
			return "", "", err
		}
		ingID := in.TargetID
		usageID, err := stockRepo.InsertMaterialUsage(tx, usageDate, prodDate, &ingID, nil, compProdID, menuProdID, &movID, in.Quantity, totalCost, note)
		if err != nil {
			return "", "", err
		}
		for _, a := range allocs {
			if err := stockRepo.DeductBatch(tx, a.BatchID, a.NewRemaining); err != nil {
				return "", "", err
			}
			if err := stockRepo.InsertBatchAllocation(tx, usageID, a.BatchID, a.QtyTaken, a.Cost); err != nil {
				return "", "", err
			}
		}
		return totalCost, "", nil

	case UsageKindComponent:
		comp, err := compRepo.LockComponentRecipe(tx, in.TargetID)
		if errors.Is(err, sql.ErrNoRows) {
			return "", "Komponen olahan tidak ditemukan", nil
		}
		if err != nil {
			return "", "", err
		}
		batches, err := compRepo.LockComponentBatches(tx, in.TargetID)
		if err != nil {
			return "", "", err
		}
		allocs, totalCost, err := runFIFOForStock(batches, in.Quantity)
		if err != nil {
			var ie *InsufficientStockError
			if errors.As(err, &ie) {
				return "", fmt.Sprintf(
					"Stok komponen %s tidak mencukupi (tersedia %s %s, dibutuhkan %s %s)",
					comp.Name, view.FormatQuantity(ie.Available), comp.YieldUnit, view.FormatQuantity(ie.Requested), comp.YieldUnit,
				), nil
			}
			return "", "", err
		}

		compID := in.TargetID
		usageID, err := stockRepo.InsertMaterialUsage(tx, usageDate, prodDate, nil, &compID, compProdID, menuProdID, nil, in.Quantity, totalCost, note)
		if err != nil {
			return "", "", err
		}
		for _, a := range allocs {
			if err := compRepo.DeductComponentBatch(tx, a.BatchID, a.NewRemaining); err != nil {
				return "", "", err
			}
			if err := compRepo.InsertComponentAllocation(tx, usageID, a.BatchID, a.QtyTaken, a.Cost); err != nil {
				return "", "", err
			}
		}
		return totalCost, "", nil

	default:
		return "", "Jenis bahan tidak valid", nil
	}
}

func runFIFOForStock(batches []model.StockBatchRecord, requestedQty string) ([]BatchAllocationPlan, string, error) {
	inputs := make([]StockBatchInput, len(batches))
	for i, b := range batches {
		inputs[i] = StockBatchInput{
			ID:           b.ID,
			ReceivedDate: b.ReceivedDate,
			InitialQty:   b.InitialQty,
			RemainingQty: b.RemainingQty,
			UnitCost:     b.UnitCost,
			TotalCost:    b.TotalCost,
		}
	}
	allocs, totalCost, _, err := ComputeFIFO(inputs, requestedQty)
	return allocs, totalCost, err
}
