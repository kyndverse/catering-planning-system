package service

import (
	"golang-web/internal/model"
	"testing"
)

func TestScaleRecipeItems(t *testing.T) {
	items := []model.RecipeDirectItem{
		{Kind: "ingredient", TargetID: 1, Name: "Bawang Merah", Unit: "g", QtyPerYield: "500", AvailableStock: "2000"},
		{Kind: "component", TargetID: 2, Name: "Kaldu Ayam", Unit: "ml", QtyPerYield: "250", AvailableStock: "1000"},
	}

	scaled, err := ScaleRecipeItems("1000", "2500", items)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(scaled) != 2 {
		t.Fatalf("len = %d, want 2", len(scaled))
	}
	if scaled[0].PlannedQty != "1250" || scaled[0].ActualQty != "1250" {
		t.Fatalf("item[0] = %+v", scaled[0])
	}
	if scaled[1].PlannedQty != "625" || scaled[1].Kind != "component" {
		t.Fatalf("item[1] = %+v", scaled[1])
	}
}

func TestParseMaterialUsageInputs(t *testing.T) {
	inputs, msg := ParseMaterialUsageInputs(
		[]string{"ingredient:1", "component:2", "ingredient:3"},
		[]string{"1500", "0", "250.5"},
	)
	if msg != "" {
		t.Fatalf("unexpected msg: %s", msg)
	}
	if len(inputs) != 2 {
		t.Fatalf("len = %d, want 2 (0-qty line should be skipped)", len(inputs))
	}
	if inputs[0].Kind != UsageKindIngredient || inputs[0].TargetID != 1 || inputs[0].Quantity != "1500" {
		t.Fatalf("inputs[0] = %+v", inputs[0])
	}
	if inputs[1].Kind != UsageKindComponent || inputs[1].TargetID != 2 || inputs[1].Quantity != "250.5" {
		t.Fatalf("inputs[1] = %+v", inputs[1])
	}

	if _, msg := ParseMaterialUsageInputs([]string{"ingredient:1"}, []string{"0"}); msg == "" {
		t.Fatal("expected error when all lines are zero")
	}
	if _, msg := ParseMaterialUsageInputs([]string{"ingredient:1"}, []string{"-5"}); msg == "" {
		t.Fatal("expected error for negative quantity")
	}
}

func TestComputeUnitCost(t *testing.T) {
	got, err := ComputeUnitCost("50000", "950")
	if err != nil {
		t.Fatal(err)
	}
	if got != "52.631579" {
		t.Fatalf("unitCost = %s, want 52.631579", got)
	}
}
