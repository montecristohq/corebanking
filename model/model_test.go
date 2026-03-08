package model_test

import (
	"testing"
	"time"

	"gitlab.com/possumco/corebanking/model"
)

func TestNewID(t *testing.T) {
	id1 := model.NewID()
	id2 := model.NewID()
	if id1 == "" {
		t.Error("NewID returned empty string")
	}
	if id1 == id2 {
		t.Error("NewID generated duplicate IDs")
	}
}

func TestNow(t *testing.T) {
	before := time.Now().UTC().Add(-time.Second)
	now := model.Now()
	after := time.Now().UTC().Add(time.Second)
	if now.Before(before) || now.After(after) {
		t.Errorf("Now() = %v, want time between %v and %v", now, before, after)
	}
}

func TestAvailableBalance(t *testing.T) {
	cases := []struct {
		current, reserved, overdraft int64
		want                         int64
	}{
		{1000, 200, 0, 800},
		{500, 0, 0, 500},
		{0, 0, 0, 0},
		{100, 500, 0, -400}, // AvailableBalance does not floor at 0
		{100, 200, 500, 400}, // overdraft extends availability
	}
	for _, tc := range cases {
		got := model.AvailableBalance(tc.current, tc.reserved, tc.overdraft)
		if got != tc.want {
			t.Errorf("AvailableBalance(%d, %d, %d) = %d, want %d",
				tc.current, tc.reserved, tc.overdraft, got, tc.want)
		}
	}
}

func TestValidateTraits_Valid(t *testing.T) {
	cases := [][]model.BucketTypeTrait{
		{model.TraitTransactional},
		{model.TraitSavings},
		{model.TraitSavings, model.TraitNoticePeriod},
		{model.TraitSavings, model.TraitFixedTerm},
		{model.TraitForeignCurrency},
		{},
	}
	for _, traits := range cases {
		if err := model.ValidateTraits(traits); err != nil {
			t.Errorf("ValidateTraits(%v) unexpected error: %v", traits, err)
		}
	}
}

func TestValidateTraits_Invalid(t *testing.T) {
	cases := [][]model.BucketTypeTrait{
		{model.TraitSavings, model.TraitOverdraftEligible},   // incompatible
		{model.TraitFixedTerm, model.TraitOverdraftEligible}, // incompatible
		{model.TraitEscrow, model.TraitOverdraftEligible},    // incompatible
	}
	for _, traits := range cases {
		if err := model.ValidateTraits(traits); err == nil {
			t.Errorf("ValidateTraits(%v) expected error, got nil", traits)
		}
	}
}

func TestHasTraitSet(t *testing.T) {
	traits := []model.BucketTypeTrait{model.TraitSavings, model.TraitNoticePeriod}
	set := model.HasTraitSet(traits)
	if !set[model.TraitSavings] {
		t.Error("expected TraitSavings in set")
	}
	if !set[model.TraitNoticePeriod] {
		t.Error("expected TraitNoticePeriod in set")
	}
	if set[model.TraitTransactional] {
		t.Error("unexpected TraitTransactional in set")
	}
}

func TestHasTrait(t *testing.T) {
	traits := []model.BucketTypeTrait{model.TraitSavings}
	if !model.HasTrait(traits, model.TraitSavings) {
		t.Error("expected HasTrait=true for TraitSavings")
	}
	if model.HasTrait(traits, model.TraitTransactional) {
		t.Error("expected HasTrait=false for TraitTransactional")
	}
}

func TestKYCOutcome_IsPass(t *testing.T) {
	if !model.KYCPass.IsPass() {
		t.Error("KYCPass.IsPass() should be true")
	}
	if model.KYCFail.IsPass() {
		t.Error("KYCFail.IsPass() should be false")
	}
	if model.KYCInProgress.IsPass() {
		t.Error("KYCInProgress.IsPass() should be false")
	}
}

func TestAccrualBasis_DivisorDays(t *testing.T) {
	cases := []struct {
		basis model.AccrualBasis
		want  int
	}{
		{model.AccrualACT365, 365},
		{model.AccrualACT360, 360},
		{model.Accrual30360, 360},
	}
	for _, tc := range cases {
		got := tc.basis.DivisorDays()
		if got != tc.want {
			t.Errorf("AccrualBasis(%q).DivisorDays() = %d, want %d", tc.basis, got, tc.want)
		}
	}
}

func TestAddressType_IsJurisdictionDefining(t *testing.T) {
	if !model.AddressTypeResidential.IsJurisdictionDefining() {
		t.Error("AddressTypeResidential should be jurisdiction-defining")
	}
	if model.AddressTypeCorrespondence.IsJurisdictionDefining() {
		t.Error("AddressTypeCorrespondence should not be jurisdiction-defining")
	}
}

func TestBiTemporalRecord_IsCurrent(t *testing.T) {
	now := time.Now().UTC()
	past := now.Add(-time.Hour)

	active := model.BiTemporalRecord{VtFrom: past, StFrom: past}
	if !active.IsCurrent() {
		t.Error("expected IsCurrent()=true for open-ended record")
	}

	end := now.Add(-time.Minute)
	closed := model.BiTemporalRecord{VtFrom: past, StFrom: past, VtTo: &end, StTo: &end}
	if closed.IsCurrent() {
		t.Error("expected IsCurrent()=false for closed record")
	}
}

func TestBiTemporalRecord_IsValidAt(t *testing.T) {
	now := time.Now().UTC()
	past := now.Add(-2 * time.Hour)
	middle := now.Add(-time.Hour)

	rec := model.BiTemporalRecord{VtFrom: past, StFrom: past}
	if !rec.IsValidAt(middle) {
		t.Error("expected IsValidAt=true for open-ended record")
	}

	end := now.Add(-30 * time.Minute)
	rec.VtTo = &end
	if rec.IsValidAt(now) {
		t.Error("expected IsValidAt=false when now is after VtTo")
	}
	if !rec.IsValidAt(middle) {
		t.Error("expected IsValidAt=true when middle is before VtTo")
	}
}

func TestNewEvent(t *testing.T) {
	src := model.NewID()
	prin := model.NewID()
	corr := model.NewID()

	evt := model.NewEvent(model.EventIdentityCreated, src, prin, corr, map[string]any{"key": "val"})
	if evt.EventType != model.EventIdentityCreated {
		t.Errorf("EventType: got %q, want %q", evt.EventType, model.EventIdentityCreated)
	}
	if evt.SourceID != src {
		t.Errorf("SourceID: got %q, want %q", evt.SourceID, src)
	}
	if evt.OccurredAt.IsZero() {
		t.Error("OccurredAt should not be zero")
	}
}
