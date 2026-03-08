package corebanking_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gitlab.com/possumco/corebanking"
	"gitlab.com/possumco/corebanking/model"
	"gitlab.com/possumco/corebanking/service"
)

// testBank opens an in-memory bank for testing.
func testBank(t *testing.T) *corebanking.Bank {
	t.Helper()
	b, err := corebanking.Open(":memory:")
	if err != nil {
		t.Fatal("open bank:", err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

// seed creates an active account with the specified currency and returns its IDs.
func seed(t *testing.T, b *corebanking.Bank, currency string) (identityID, accountID, defaultBucketID model.ID) {
	t.Helper()
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()

	id, err := b.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType:  model.IdentityTypeNaturalPerson,
		LegalName:     "Test User",
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal("create identity:", err)
	}

	acct, err := b.Account.Open(ctx, service.OpenAccountRequest{
		OwnerIdentityID: id.Identity.IdentityID,
		AccountName:     "Test Account",
		Currency:        currency,
		PrincipalID:     p,
		CorrelationID:   c,
	})
	if err != nil {
		t.Fatal("open account:", err)
	}
	if err := b.Account.ActivateAccount(ctx, acct.Account.AccountID, p, c); err != nil {
		t.Fatal("activate account:", err)
	}
	return id.Identity.IdentityID, acct.Account.AccountID, acct.DefaultBucket.BucketID
}

// ─── Example tests ────────────────────────────────────────────────────────────

func Example_openAccount() {
	ctx := context.Background()
	bank, err := corebanking.Open(":memory:")
	if err != nil {
		panic(err)
	}
	defer bank.Close()

	p := model.NewID()

	id, err := bank.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType:  model.IdentityTypeNaturalPerson,
		LegalName:     "Alice Example",
		PrincipalID:   p,
		CorrelationID: model.NewID(),
	})
	if err != nil {
		panic(err)
	}

	acct, err := bank.Account.Open(ctx, service.OpenAccountRequest{
		OwnerIdentityID: id.Identity.IdentityID,
		AccountName:     "Alice Example Current",
		Currency:        "GBP",
		PrincipalID:     p,
		CorrelationID:   model.NewID(),
	})
	if err != nil {
		panic(err)
	}

	fmt.Println("account status:", acct.Version.AccountStatus)
	// Output: account status: PENDING
}

func Example_postTransfer() {
	ctx := context.Background()
	bank, err := corebanking.Open(":memory:")
	if err != nil {
		panic(err)
	}
	defer bank.Close()

	p, c := model.NewID(), model.NewID()

	// Create identity and active account.
	id, _ := bank.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType:  model.IdentityTypeNaturalPerson,
		LegalName:     "Bob Example",
		PrincipalID:   p,
		CorrelationID: c,
	})
	acct, _ := bank.Account.Open(ctx, service.OpenAccountRequest{
		OwnerIdentityID: id.Identity.IdentityID,
		AccountName:     "Bob Current",
		Currency:        "GBP",
		PrincipalID:     p,
		CorrelationID:   c,
	})
	_ = bank.Account.ActivateAccount(ctx, acct.Account.AccountID, p, c)

	defaultBucket := acct.DefaultBucket.BucketID
	accountID := acct.Account.AccountID

	// Fund.
	bank.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:   accountID,
		BucketID:    defaultBucket,
		AmountMinor: 1000_00,
		Currency:    "GBP",
		PrincipalID: p,
	})

	// Create second bucket and transfer.
	bucket2, _, _ := bank.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      "GBP",
		BucketName:    "Savings",
		TypeTraits:    []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID:   p,
		CorrelationID: c,
	})

	result, err := bank.Ledger.PostTransfer(ctx, service.PostTransferRequest{
		AccountID:     accountID,
		FromBucketID:  defaultBucket,
		ToBucketID:    bucket2.BucketID,
		AmountMinor:   300_00,
		Currency:      "GBP",
		OriginType:    model.OriginOwnerTransfer,
		PrincipalID:   p,
		CorrelationID: c,
		Narrative:     "Transfer to savings",
	})
	if err != nil {
		panic(err)
	}
	fmt.Printf("debit: £%.2f\n", float64(result.DebitEntry.AmountMinor)/100)
	fmt.Printf("credit: £%.2f\n", float64(result.CreditEntry.AmountMinor)/100)
	// Output:
	// debit: £300.00
	// credit: £300.00
}

// ─── Unit tests ───────────────────────────────────────────────────────────────

func TestOpenAccount_PendingStatus(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()

	id, err := b.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType:  model.IdentityTypeNaturalPerson,
		LegalName:     "Test",
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	acct, err := b.Account.Open(ctx, service.OpenAccountRequest{
		OwnerIdentityID: id.Identity.IdentityID,
		AccountName:     "Test",
		Currency:        "GBP",
		PrincipalID:     p,
		CorrelationID:   c,
	})
	if err != nil {
		t.Fatal(err)
	}

	if acct.Version.AccountStatus != model.AccountStatusPending {
		t.Errorf("expected PENDING, got %s", acct.Version.AccountStatus)
	}
}

func TestActivateAccount(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	_, accountID, _ := seed(t, b, "GBP")

	ver, err := b.Account.CurrentVersion(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if ver.AccountStatus != model.AccountStatusActive {
		t.Errorf("expected ACTIVE, got %s", ver.AccountStatus)
	}
}

func TestPostExternalCredit(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	_, accountID, bucketID := seed(t, b, "GBP")
	p := model.NewID()

	result, err := b.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:   accountID,
		BucketID:    bucketID,
		AmountMinor: 500_00,
		Currency:    "GBP",
		PrincipalID: p,
	})
	if err != nil {
		t.Fatal(err)
	}

	if result.Entry.AmountMinor != 500_00 {
		t.Errorf("expected 50000, got %d", result.Entry.AmountMinor)
	}
	if result.NewBalance.CurrentBalance != 500_00 {
		t.Errorf("expected balance 50000, got %d", result.NewBalance.CurrentBalance)
	}
}

func TestPostTransfer_InsufficientFunds(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	_, accountID, bucketID := seed(t, b, "GBP")
	p, c := model.NewID(), model.NewID()

	// Create target bucket.
	target, _, err := b.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      "GBP",
		BucketName:    "Target",
		TypeTraits:    []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Attempt to transfer with no funds — expect INSUFFICIENT_FUNDS.
	_, err = b.Ledger.PostTransfer(ctx, service.PostTransferRequest{
		AccountID:     accountID,
		FromBucketID:  bucketID,
		ToBucketID:    target.BucketID,
		AmountMinor:   100_00,
		Currency:      "GBP",
		OriginType:    model.OriginOwnerTransfer,
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err == nil {
		t.Fatal("expected error for insufficient funds")
	}
}

func TestPostTransfer_BalancesUpdated(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	_, accountID, fromBucket := seed(t, b, "GBP")
	p, c := model.NewID(), model.NewID()

	// Fund source.
	b.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:   accountID,
		BucketID:    fromBucket,
		AmountMinor: 1000_00,
		Currency:    "GBP",
		PrincipalID: p,
	})

	// Create target.
	target, _, _ := b.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      "GBP",
		BucketName:    "Target",
		TypeTraits:    []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID:   p,
		CorrelationID: c,
	})

	result, err := b.Ledger.PostTransfer(ctx, service.PostTransferRequest{
		AccountID:     accountID,
		FromBucketID:  fromBucket,
		ToBucketID:    target.BucketID,
		AmountMinor:   400_00,
		Currency:      "GBP",
		OriginType:    model.OriginOwnerTransfer,
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	if result.FromBalance.CurrentBalance != 600_00 {
		t.Errorf("from balance: got %d, want 600_00", result.FromBalance.CurrentBalance)
	}
	if result.ToBalance.CurrentBalance != 400_00 {
		t.Errorf("to balance: got %d, want 400_00", result.ToBalance.CurrentBalance)
	}
}

func TestCreateBucket_TraitValidation(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	_, accountID, _ := seed(t, b, "GBP")
	p, c := model.NewID(), model.NewID()

	// SAVINGS + OVERDRAFT_ELIGIBLE is incompatible.
	_, _, err := b.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      "GBP",
		BucketName:    "Invalid",
		TypeTraits:    []model.BucketTypeTrait{model.TraitSavings, model.TraitOverdraftEligible},
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err == nil {
		t.Fatal("expected incompatible trait error")
	}
}

func TestCreateBucket_MaxBucketsLimit(t *testing.T) {
	b, err := corebanking.Open(":memory:", corebanking.WithMaxBuckets(2))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ctx := context.Background()
	_, accountID, _ := seed(t, b, "GBP")
	p, c := model.NewID(), model.NewID()

	// Default bucket = 1. Create one more (total = 2 = limit).
	_, _, err = b.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      "GBP",
		BucketName:    "Second",
		TypeTraits:    []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal("expected to create second bucket:", err)
	}

	// Third bucket should fail.
	_, _, err = b.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      "GBP",
		BucketName:    "Third",
		TypeTraits:    []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err == nil {
		t.Fatal("expected MAX_BUCKETS_REACHED error")
	}
}

func TestCloseBucket_Sweep(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	_, accountID, defaultBucketID := seed(t, b, "GBP")
	p, c := model.NewID(), model.NewID()

	// Create bucket, fund it, then close it.
	bucket, _, err := b.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      "GBP",
		BucketName:    "ToClose",
		TypeTraits:    []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	b.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:   accountID,
		BucketID:    defaultBucketID,
		AmountMinor: 500_00,
		Currency:    "GBP",
		PrincipalID: p,
	})
	b.Ledger.PostTransfer(ctx, service.PostTransferRequest{
		AccountID:     accountID,
		FromBucketID:  defaultBucketID,
		ToBucketID:    bucket.BucketID,
		AmountMinor:   200_00,
		Currency:      "GBP",
		OriginType:    model.OriginOwnerTransfer,
		PrincipalID:   p,
		CorrelationID: c,
	})

	// Close bucket — residual should sweep to default.
	if err := b.Bucket.CloseBucket(ctx, service.CloseBucketRequest{
		BucketID:      bucket.BucketID,
		PrincipalID:   p,
		CorrelationID: c,
		RecordReason:  "Test closure",
	}); err != nil {
		t.Fatal("close bucket:", err)
	}

	// Default bucket should have the full 500 back.
	bal, err := b.Ledger.GetBalance(ctx, defaultBucketID)
	if err != nil {
		t.Fatal(err)
	}
	if bal.CurrentBalance != 500_00 {
		t.Errorf("expected default balance 500_00 after sweep, got %d", bal.CurrentBalance)
	}
}

func TestKYCReview_Lifecycle(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	identityID, _, _ := seed(t, b, "GBP")
	p, c := model.NewID(), model.NewID()

	rec, err := b.KYC.InitiateReview(ctx, service.InitiateKYCReviewRequest{
		IdentityID:       identityID,
		JurisdictionCode: "GB",
		ReviewType:       model.KYCInitial,
		ReviewMethod:     model.ReviewMethodAutomated,
		PrincipalID:      p,
		CorrelationID:    c,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Outcome != model.KYCInProgress {
		t.Errorf("expected IN_PROGRESS, got %s", rec.Outcome)
	}

	nextDue := time.Now().UTC().AddDate(1, 0, 0)
	if err := b.KYC.CompleteReview(ctx, service.CompleteKYCReviewRequest{
		KYCRecordID:      rec.KYCRecordID,
		IdentityID:       identityID,
		JurisdictionCode: "GB",
		Outcome:          model.KYCPass,
		NextReviewDue:    &nextDue,
		PrincipalID:      p,
		CorrelationID:    c,
	}); err != nil {
		t.Fatal(err)
	}

	latest, err := b.KYC.LatestRecord(ctx, identityID, "GB")
	if err != nil {
		t.Fatal(err)
	}
	if latest.Outcome != model.KYCPass {
		t.Errorf("expected PASS, got %s", latest.Outcome)
	}
}

func TestIdentityChainVerification(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()

	result, err := b.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType:  model.IdentityTypeNaturalPerson,
		LegalName:     "Chain Test User",
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	valid, err := b.Identity.VerifyChain(ctx, result.Version)
	if err != nil {
		t.Fatal(err)
	}
	if !valid {
		t.Error("genesis chain token should be valid")
	}

	// Update name and verify new chain token.
	newVer, err := b.Identity.UpdateLegalName(ctx, service.UpdateLegalNameRequest{
		IdentityID:    result.Identity.IdentityID,
		NewLegalName:  "Chain Test User II",
		PrincipalID:   p,
		CorrelationID: c,
		RecordReason:  "Test update",
	})
	if err != nil {
		t.Fatal(err)
	}
	valid, err = b.Identity.VerifyChain(ctx, newVer)
	if err != nil {
		t.Fatal(err)
	}
	if !valid {
		t.Error("updated chain token should be valid")
	}
}

func TestFXConversion(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	_, accountID, defaultBucketID := seed(t, b, "GBP")
	p, c := model.NewID(), model.NewID()

	// Fund GBP bucket.
	b.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:   accountID,
		BucketID:    defaultBucketID,
		AmountMinor: 10_000_00,
		Currency:    "GBP",
		PrincipalID: p,
	})

	// Create USD bucket.
	usdBucket, _, err := b.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      "USD",
		BucketName:    "USD",
		TypeTraits:    []model.BucketTypeTrait{model.TraitForeignCurrency},
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal("create USD bucket:", err)
	}

	// Publish rate.
	now := time.Now().UTC()
	_, err = b.FX.PublishRate(ctx, service.PublishRateRequest{
		BaseCurrency:  "GBP",
		QuoteCurrency: "USD",
		MidRate:       1.25,
		BuyRate:       1.24,
		SellRate:      1.26,
		Source:        model.FXProcessInternal,
		ValidFrom:     now.Add(-time.Minute),
		ValidTo:       now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal("publish rate:", err)
	}

	// Create and execute conversion.
	conv, err := b.FX.CreateConversion(ctx, service.CreateConversionRequest{
		AccountID:        accountID,
		InstructionType:  model.FXInstrInterBucket,
		SourceBucketID:   defaultBucketID,
		TargetBucketID:   usdBucket.BucketID,
		SourceCurrency:   "GBP",
		TargetCurrency:   "USD",
		FixedSide:        model.FixedSideSource,
		FixedAmountMinor: 1000_00, // £1000
		FXProcess:        model.FXProcessInternal,
	})
	if err != nil {
		t.Fatal("create conversion:", err)
	}

	executed, err := b.FX.ExecuteConversion(ctx, service.ExecuteConversionRequest{
		RequestID:     conv.RequestID,
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal("execute conversion:", err)
	}

	if executed.Status != model.FXStatusExecuted {
		t.Errorf("expected EXECUTED, got %s", executed.Status)
	}
	if *executed.SourceAmountMinor != 1000_00 {
		t.Errorf("source amount: got %d, want 100000", *executed.SourceAmountMinor)
	}
	if *executed.TargetAmountMinor <= 0 {
		t.Error("target amount should be positive")
	}

	// GBP bucket should be reduced.
	gbpBal, _ := b.Ledger.GetBalance(ctx, defaultBucketID)
	if gbpBal.CurrentBalance != 9000_00 {
		t.Errorf("GBP balance: got %d, want 900000", gbpBal.CurrentBalance)
	}
}

func TestEoD_ProducesSnapshot(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	_, accountID, bucketID := seed(t, b, "GBP")
	p, c := model.NewID(), model.NewID()

	// Fund bucket.
	b.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:   accountID,
		BucketID:    bucketID,
		AmountMinor: 1000_00,
		Currency:    "GBP",
		PrincipalID: p,
	})

	businessDay := time.Now().UTC().Truncate(24 * time.Hour)
	cutOff := businessDay.Add(23 * time.Hour)

	result, err := b.EoD.RunEoD(ctx, service.RunEoDRequest{
		AccountID:     accountID,
		BusinessDay:   businessDay,
		CutOffUTC:     cutOff,
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(result.Snapshots) == 0 {
		t.Fatal("expected at least one snapshot")
	}

	// Verify snapshot is persisted.
	snap, err := b.EoD.GetSnapshot(ctx, bucketID, businessDay)
	if err != nil {
		t.Fatal("get snapshot:", err)
	}
	if snap.ClosingBalance != 1000_00 {
		t.Errorf("closing balance: got %d, want 100000", snap.ClosingBalance)
	}
	if snap.CreditCount != 1 {
		t.Errorf("credit count: got %d, want 1", snap.CreditCount)
	}
}

func TestReverseEntry(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	_, accountID, bucketID := seed(t, b, "GBP")
	p := model.NewID()

	result, err := b.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:   accountID,
		BucketID:    bucketID,
		AmountMinor: 500_00,
		Currency:    "GBP",
		PrincipalID: p,
	})
	if err != nil {
		t.Fatal(err)
	}

	reversal, err := b.Ledger.ReverseEntry(ctx, result.Entry.EntryID, p, model.NewID(), "test reversal")
	if err != nil {
		t.Fatal("reverse:", err)
	}

	if reversal.EntryType != model.EntryDebit {
		t.Errorf("reversal should be DEBIT, got %s", reversal.EntryType)
	}
	if reversal.AmountMinor != 500_00 {
		t.Errorf("reversal amount: got %d, want 50000", reversal.AmountMinor)
	}

	// Balance should be back to 0.
	bal, _ := b.Ledger.GetBalance(ctx, bucketID)
	if bal.CurrentBalance != 0 {
		t.Errorf("balance after reversal: got %d, want 0", bal.CurrentBalance)
	}
}

func TestEventSink(t *testing.T) {
	var events []model.DomainEvent
	b, err := corebanking.Open(":memory:", corebanking.WithEventSink(func(evt any) {
		if e, ok := evt.(model.DomainEvent); ok {
			events = append(events, e)
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	ctx := context.Background()
	p, c := model.NewID(), model.NewID()

	b.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType:  model.IdentityTypeNaturalPerson,
		LegalName:     "Event Test",
		PrincipalID:   p,
		CorrelationID: c,
	})

	if len(events) == 0 {
		t.Error("expected at least one event")
	}
	if events[0].EventType != model.EventIdentityCreated {
		t.Errorf("expected IdentityCreated, got %s", events[0].EventType)
	}
}

func TestSweepRule_EoD(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	_, accountID, defaultBucketID := seed(t, b, "GBP")
	p, c := model.NewID(), model.NewID()

	// Create savings bucket.
	savings, _, err := b.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      "GBP",
		BucketName:    "Savings",
		TypeTraits:    []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal("create savings:", err)
	}

	// Fund default bucket.
	b.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:   accountID,
		BucketID:    defaultBucketID,
		AmountMinor: 10_000_00,
		Currency:    "GBP",
		PrincipalID: p,
	})

	// Create EOD sweep rule: sweep everything above 5000 to savings.
	trigger := model.SweepTriggerEOD
	amtType := model.SweepAmountExcessAbove
	threshold := int64(5_000_00)
	_, err = b.Sweep.CreateSweepRule(ctx, service.CreateSweepRuleRequest{
		AccountID:            accountID,
		RuleName:             "Daily sweep",
		RuleType:             model.SweepExplicit,
		Priority:             1,
		IsActive:             true,
		SourceBucketID:       defaultBucketID,
		TargetBucketID:       savings.BucketID,
		Trigger:              &trigger,
		AmountType:           &amtType,
		ThresholdAmountMinor: &threshold,
		PrincipalID:          p,
		CorrelationID:        c,
		RecordReason:         "test",
	})
	if err != nil {
		t.Fatal("create sweep rule:", err)
	}

	// Run EoD — should execute the sweep.
	businessDay := time.Now().UTC().Truncate(24 * time.Hour)
	result, err := b.EoD.RunEoD(ctx, service.RunEoDRequest{
		AccountID:     accountID,
		BusinessDay:   businessDay,
		CutOffUTC:     businessDay.Add(23 * time.Hour),
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal("EoD:", err)
	}

	if result.SweepCount != 1 {
		t.Errorf("expected 1 sweep, got %d", result.SweepCount)
	}

	// Default should have ~£5000, savings should have ~£5000.
	defaultBal, _ := b.Ledger.GetBalance(ctx, defaultBucketID)
	savingsBal, _ := b.Ledger.GetBalance(ctx, savings.BucketID)

	if defaultBal.CurrentBalance != 5_000_00 {
		t.Errorf("default balance: got %d, want 500000", defaultBal.CurrentBalance)
	}
	if savingsBal.CurrentBalance != 5_000_00 {
		t.Errorf("savings balance: got %d, want 500000", savingsBal.CurrentBalance)
	}
}
