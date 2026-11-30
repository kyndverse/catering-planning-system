package view

import (
	"golang-web/internal/model"
	"golang-web/internal/timeutil"
	"math/big"
)

type ComponentProductionRow struct {
	ID             int64
	RecipeID       int64
	RecipeName     string
	TypeLabel      string
	YieldUnit      string
	ProductionDate string
	TargetQty      string
	ActualQty      string
	RemainingQty   string
	TotalCost      string
	UnitCost       string
	Note           string
}

type MenuProductionRow struct {
	ID                  int64
	MenuID              int64
	MenuName            string
	ProductionDate      string
	TargetPortions      int
	ActualPortions      int
	TotalCost           string
	ActualHppPerPortion string
	EstimatedHpp        string
	VariancePerPortion  string
	HasEstimated        bool
	VarianceOver        bool
	Note                string
}

type BatchAllocationView struct {
	BatchID      int64
	ReceivedDate string
	Supplier     string
	QtyTaken     string
	UnitCost     string
	Cost         string
}

type ComponentAllocationView struct {
	ComponentProductionID int64
	ProductionDate        string
	ComponentName         string
	Unit                  string
	QtyTaken              string
	UnitCost              string
	Cost                  string
}

type MaterialUsageView struct {
	ID                   int64
	UsageDate            string
	ProductionDate       string
	Kind                 string
	KindLabel            string
	ItemName             string
	Unit                 string
	Quantity             string
	TotalCost            string
	Share                string
	SourceLabel          string
	Note                 string
	BatchAllocations     []BatchAllocationView
	ComponentAllocations []ComponentAllocationView
}

type ComponentUsageReportView struct {
	ComponentRecipeID int64
	ComponentName     string
	Unit              string
	ActualQty         string
	ActualCost        string
}

type PeriodUsageSummaryView struct {
	From                string
	To                  string
	IngredientCount     int
	UsageTransactionQty int
	TotalIngredientCost string
	TotalComponentCost  string
	MenuProductionCount int
	CompProductionCount int
}

func ComponentProductionRows(items []model.ComponentProductionSummary) []ComponentProductionRow {
	out := make([]ComponentProductionRow, 0, len(items))
	for _, x := range items {
		out = append(out, ComponentProductionRow{
			ID:             x.ID,
			RecipeID:       x.RecipeID,
			RecipeName:     x.RecipeName,
			TypeLabel:      RecipeTypeLabel(x.RecipeType),
			YieldUnit:      x.YieldUnit,
			ProductionDate: timeutil.FormatDateID(x.ProductionDate),
			TargetQty:      FormatQuantity(x.TargetQty),
			ActualQty:      FormatQuantity(x.ActualQty),
			RemainingQty:   FormatQuantity(x.RemainingQty),
			TotalCost:      FormatRupiahString(x.TotalCost),
			UnitCost:       formatRupiahScale(x.UnitCost, 2, 4),
			Note:           x.Note,
		})
	}
	return out
}

func MenuProductionRows(items []model.MenuProductionSummary) []MenuProductionRow {
	out := make([]MenuProductionRow, 0, len(items))
	for _, x := range items {
		row := MenuProductionRow{
			ID:                  x.ID,
			MenuID:              x.MenuID,
			MenuName:            x.MenuName,
			ProductionDate:      timeutil.FormatDateID(x.ProductionDate),
			TargetPortions:      x.TargetPortions,
			ActualPortions:      x.ActualPortions,
			TotalCost:           FormatRupiahString(x.TotalCost),
			ActualHppPerPortion: FormatRupiahString(x.ActualHppPerPortion),
			Note:                x.Note,
		}
		if x.EstimatedHpp != nil {
			row.HasEstimated = true
			row.EstimatedHpp = FormatRupiahString(*x.EstimatedHpp)
		}
		if x.VariancePerPortion != nil {
			if vr, ok := new(big.Rat).SetString(*x.VariancePerPortion); ok {
				row.VariancePerPortion = FormatRupiahSigned(vr)
				row.VarianceOver = vr.Sign() > 0
			}
		}
		out = append(out, row)
	}
	return out
}

func MaterialUsageViews(items []model.MaterialUsageDetail, parentTotalCost string) []MaterialUsageView {
	parentRat, _ := new(big.Rat).SetString(parentTotalCost)
	out := make([]MaterialUsageView, 0, len(items))
	for _, x := range items {
		kindLabel := "Bahan Baku"
		if x.Kind == "component" {
			kindLabel = "Komponen"
		}
		var share string
		if costRat, ok := new(big.Rat).SetString(x.TotalCost); ok && parentRat != nil && parentRat.Sign() > 0 {
			share = FormatSharePercent(costRat, parentRat)
		}

		batches := make([]BatchAllocationView, 0, len(x.BatchAllocations))
		for _, b := range x.BatchAllocations {
			batches = append(batches, BatchAllocationView{
				BatchID:      b.BatchID,
				ReceivedDate: timeutil.FormatDateID(b.ReceivedDate),
				Supplier:     b.Supplier,
				QtyTaken:     FormatQuantity(b.QtyTaken),
				UnitCost:     formatRupiahScale(b.UnitCost, 2, 4),
				Cost:         FormatRupiahString(b.Cost),
			})
		}

		comps := make([]ComponentAllocationView, 0, len(x.ComponentAllocations))
		for _, c := range x.ComponentAllocations {
			comps = append(comps, ComponentAllocationView{
				ComponentProductionID: c.ComponentProductionID,
				ProductionDate:        timeutil.FormatDateID(c.ProductionDate),
				ComponentName:         c.ComponentName,
				Unit:                  c.Unit,
				QtyTaken:              FormatQuantity(c.QtyTaken),
				UnitCost:              formatRupiahScale(c.UnitCost, 2, 4),
				Cost:                  FormatRupiahString(c.Cost),
			})
		}

		out = append(out, MaterialUsageView{
			ID:                   x.ID,
			UsageDate:            timeutil.FormatDateID(x.UsageDate),
			ProductionDate:       timeutil.FormatDateID(x.ProductionDate),
			Kind:                 x.Kind,
			KindLabel:            kindLabel,
			ItemName:             x.ItemName,
			Unit:                 x.Unit,
			Quantity:             FormatQuantity(x.Quantity),
			TotalCost:            FormatRupiahString(x.TotalCost),
			Share:                share,
			SourceLabel:          x.SourceLabel,
			Note:                 x.Note,
			BatchAllocations:     batches,
			ComponentAllocations: comps,
		})
	}
	return out
}

func UsageExecutionDetails(r *model.UsageReport) ([]ComponentUsageReportView, []ComponentProductionRow, []MenuProductionRow, []MaterialUsageView) {
	compUsages := make([]ComponentUsageReportView, 0, len(r.ComponentUsages))
	for _, c := range r.ComponentUsages {
		compUsages = append(compUsages, ComponentUsageReportView{
			ComponentRecipeID: c.ComponentRecipeID,
			ComponentName:     c.ComponentName,
			Unit:              c.Unit,
			ActualQty:         FormatQuantity(c.ActualQty),
			ActualCost:        FormatRupiahString(c.ActualCost),
		})
	}
	return compUsages,
		ComponentProductionRows(r.ComponentProductions),
		MenuProductionRows(r.MenuProductions),
		MaterialUsageViews(r.UsageLogs, "")
}

func PeriodUsageSummary(s *model.PeriodUsageSummary) PeriodUsageSummaryView {
	return PeriodUsageSummaryView{
		From:                s.From,
		To:                  s.To,
		IngredientCount:     s.IngredientCount,
		UsageTransactionQty: s.UsageTransactionQty,
		TotalIngredientCost: FormatRupiahString(s.TotalIngredientCost),
		TotalComponentCost:  FormatRupiahString(s.TotalComponentCost),
		MenuProductionCount: s.MenuProductionCount,
		CompProductionCount: s.CompProductionCount,
	}
}

func formatRupiahScale(raw string, minDec, maxDec int) string {
	r, ok := new(big.Rat).SetString(raw)
	if !ok {
		return raw
	}
	return FormatRupiah(r, minDec, maxDec)
}
