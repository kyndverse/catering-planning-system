package service

import "testing"

func TestComputeActualHppPerPortion(t *testing.T) {
	hpp, err := ComputeActualHppPerPortion("1050000", 100)
	if err != nil {
		t.Fatal(err)
	}
	if hpp != "10500" {
		t.Fatalf("hpp = %s, want 10500", hpp)
	}

	hpp, err = ComputeActualHppPerPortion("100000", 3)
	if err != nil {
		t.Fatal(err)
	}
	if hpp != "33333.33" {
		t.Fatalf("hpp = %s, want 33333.33", hpp)
	}

	if _, err := ComputeActualHppPerPortion("100000", 0); err == nil {
		t.Fatal("expected error for zero portions")
	}
	if _, err := ComputeActualHppPerPortion("-100", 10); err == nil {
		t.Fatal("expected error for negative cost")
	}
}
