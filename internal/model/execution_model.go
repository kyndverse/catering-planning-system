package model

import "time"

type ComponentStockSummary struct {
	RecipeID       int64
	RecipeName     string
	Type           string
	YieldQty       string
	YieldUnit      string
	StockQty       string
	AvgUnitCost    string
	ActiveBatches  int
	LastProduction *time.Time
}

type ComponentRecipeOption struct {
	ID        int64
	Name      string
	Type      string
	YieldQty  string
	YieldUnit string
	StockQty  string
}

type RecipeDirectItem struct {
	Kind           string // "ingredient" | "component"
	TargetID       int64
	Name           string
	Unit           string
	QtyPerYield    string
	AvailableStock string
}

type ProductionPlannedItem struct {
	Kind           string // "ingredient" | "component"
	TargetID       int64
	Name           string
	Unit           string
	PlannedQty     string
	ActualQty      string
	AvailableStock string
}

type CreateComponentProductionRequest struct {
	RecipeID       string   `form:"recipe_id" validate:"required"`
	ProductionDate string   `form:"production_date" validate:"required"`
	TargetQty      string   `form:"target_qty" validate:"required"`
	ActualQty      string   `form:"actual_qty" validate:"required"`
	Note           string   `form:"note"`
	Item           []string `form:"item"`
	Quantity       []string `form:"quantity"`
}

type ComponentProductionSummary struct {
	ID             int64
	RecipeID       int64
	RecipeName     string
	RecipeType     string
	YieldUnit      string
	ProductionDate time.Time
	TargetQty      string
	ActualQty      string
	RemainingQty   string
	TotalCost      string
	UnitCost       string
	Note           string
}

type ComponentProductionDetail struct {
	Summary ComponentProductionSummary
	Usages  []MaterialUsageDetail
}

type CreateMenuProductionRequest struct {
	ProductionDate string   `form:"production_date" validate:"required"`
	MenuID         string   `form:"menu_id" validate:"required"`
	TargetPortions string   `form:"target_portions" validate:"required"`
	ActualPortions string   `form:"actual_portions" validate:"required"`
	Note           string   `form:"note"`
	Item           []string `form:"item"`
	Quantity       []string `form:"quantity"`
}

type MenuProductionSummary struct {
	ID                  int64
	MenuID              int64
	MenuName            string
	ProductionDate      time.Time
	TargetPortions      int
	ActualPortions      int
	TotalCost           string
	ActualHppPerPortion string
	EstimatedHpp        *string
	VariancePerPortion  *string
	Note                string
}

type MenuProductionDetail struct {
	Summary MenuProductionSummary
	Usages  []MaterialUsageDetail
}

type MaterialUsageDetail struct {
	ID                   int64
	UsageDate            time.Time
	ProductionDate       time.Time
	Kind                 string // "ingredient" | "component"
	ItemName             string
	Unit                 string
	Quantity             string
	TotalCost            string
	SourceLabel          string
	Note                 string
	BatchAllocations     []BatchAllocationDetail
	ComponentAllocations []ComponentAllocationDetail
}

type BatchAllocationDetail struct {
	BatchID      int64
	ReceivedDate time.Time
	Supplier     string
	QtyTaken     string
	UnitCost     string
	Cost         string
}

type ComponentAllocationDetail struct {
	ComponentProductionID int64
	ProductionDate        time.Time
	ComponentName         string
	Unit                  string
	QtyTaken              string
	UnitCost              string
	Cost                  string
}

type ComponentUsageReportRow struct {
	ComponentRecipeID int64
	ComponentName     string
	Unit              string
	ActualQty         string
	ActualCost        string
}

type PeriodUsageSummary struct {
	From                 string
	To                   string
	IngredientCount      int
	UsageTransactionQty  int
	TotalIngredientCost  string
	TotalComponentCost   string
	MenuProductionCount  int
	CompProductionCount  int
}
