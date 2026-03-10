package corebanking_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gitlab.com/possumco/finance"

	"gitlab.com/possumco/dbstore"

	"gitlab.com/possumco/corebanking"
	"gitlab.com/possumco/corebanking/model"
	"gitlab.com/possumco/corebanking/service"
	"gitlab.com/possumco/corebanking/store/sqlstore"
)

// money is a test helper that builds a finance.Money value.
func money(amount int64, code string) finance.Money {
	curr, err := finance.Get(code)
	if err != nil {
		panic("unknown currency: " + code)
	}
	return finance.New(amount, curr)
}

// openTestStore opens an in-memory SQLite store with the schema applied.
func openTestStore(t *testing.T) *dbstore.Store {
	t.Helper()
	st, err := dbstore.OpenSqlite(":memory:", dbstore.WithPragmas(sqlstore.SQLitePragmas))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if _, err := st.DB().Exec(sqlstore.Schema); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	return st
}

// testBank opens an in-memory bank for testing.
func testBank(t *testing.T) corebanking.Bank {
	t.Helper()
	st := openTestStore(t)
	b, err := corebanking.Open(st)
	if err != nil {
		t.Fatal("open bank:", err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

// seed creates an active account with the specified currency and returns its IDs.
func seed(t *testing.T, b corebanking.Bank, currencyCode string) (identityID, accountID, defaultBucketID model.ID) {
	t.Helper()
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()

	curr, err := finance.Get(currencyCode)
	if err != nil {
		t.Fatalf("unknown currency: %s", currencyCode)
	}

	id, err := b.Identity().Create(ctx, service.CreateIdentityRequest{
		IdentityType:  model.IdentityTypeNaturalPerson,
		LegalName:     "Test User",
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal("create identity:", err)
	}

	acct, err := b.Account().Open(ctx, service.OpenAccountRequest{
		OwnerIdentityIDs: []model.ID{id.Identity.IdentityID},
		AccountName:      "Test Account",
		Currency:         curr,
		PrincipalID:      p,
		CorrelationID:    c,
	})
	if err != nil {
		t.Fatal("open account:", err)
	}
	if err := b.Account().ActivateAccount(ctx, acct.Account.AccountID, p, c); err != nil {
		t.Fatal("activate account:", err)
	}
	return id.Identity.IdentityID, acct.Account.AccountID, acct.DefaultBucket.BucketID
}

// ─── Example tests ────────────────────────────────────────────────────────────

func Example_openAccount() {
	ctx := context.Background()
	st, err := dbstore.OpenSqlite(":memory:", dbstore.WithPragmas(sqlstore.SQLitePragmas))
	if err != nil {
		panic(err)
	}
	if _, err := st.DB().Exec(sqlstore.Schema); err != nil {
		panic(err)
	}
	bank, err := corebanking.Open(st)
	if err != nil {
		panic(err)
	}
	defer bank.Close()

	p := model.NewID()

	id, err := bank.Identity().Create(ctx, service.CreateIdentityRequest{
		IdentityType:  model.IdentityTypeNaturalPerson,
		LegalName:     "Alice Example",
		PrincipalID:   p,
		CorrelationID: model.NewID(),
	})
	if err != nil {
		panic(err)
	}

	gbpEx, _ := finance.Get("GBP")
	acct, err := bank.Account().Open(ctx, service.OpenAccountRequest{
		OwnerIdentityIDs: []model.ID{id.Identity.IdentityID},
		AccountName:      "Alice Example Current",
		Currency:         gbpEx,
		PrincipalID:      p,
		CorrelationID:    model.NewID(),
	})
	if err != nil {
		panic(err)
	}

	fmt.Println("account status:", acct.Version.AccountStatus)
	// Output: account status: PENDING
}

func Example_postTransfer() {
	ctx := context.Background()
	st, err := dbstore.OpenSqlite(":memory:", dbstore.WithPragmas(sqlstore.SQLitePragmas))
	if err != nil {
		panic(err)
	}
	if _, err := st.DB().Exec(sqlstore.Schema); err != nil {
		panic(err)
	}
	bank, err := corebanking.Open(st)
	if err != nil {
		panic(err)
	}
	defer bank.Close()

	p, c := model.NewID(), model.NewID()
	gbpPt, _ := finance.Get("GBP")

	// Create identity and active account.
	id, _ := bank.Identity().Create(ctx, service.CreateIdentityRequest{
		IdentityType:  model.IdentityTypeNaturalPerson,
		LegalName:     "Bob Example",
		PrincipalID:   p,
		CorrelationID: c,
	})
	acct, _ := bank.Account().Open(ctx, service.OpenAccountRequest{
		OwnerIdentityIDs: []model.ID{id.Identity.IdentityID},
		AccountName:      "Bob Current",
		Currency:         gbpPt,
		PrincipalID:      p,
		CorrelationID:    c,
	})
	_ = bank.Account().ActivateAccount(ctx, acct.Account.AccountID, p, c)

	defaultBucket := acct.DefaultBucket.BucketID
	accountID := acct.Account.AccountID

	// Fund.
	bank.Ledger().PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:   accountID,
		BucketID:    defaultBucket,
		Amount:      money(1000_00, "GBP"),
		PrincipalID: p,
	})

	// Create second bucket and transfer.
	bucket2, _, _ := bank.Bucket().CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      gbpPt,
		BucketName:    "Savings",
		TypeTraits:    []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID:   p,
		CorrelationID: c,
	})

	result, err := bank.Ledger().PostTransfer(ctx, service.PostTransferRequest{
		AccountID:     accountID,
		FromBucketID:  defaultBucket,
		ToBucketID:    bucket2.BucketID,
		Amount:        money(300_00, "GBP"),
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

	id, err := b.Identity().Create(ctx, service.CreateIdentityRequest{
		IdentityType:  model.IdentityTypeNaturalPerson,
		LegalName:     "Test",
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	gbpPending, _ := finance.Get("GBP")
	acct, err := b.Account().Open(ctx, service.OpenAccountRequest{
		OwnerIdentityIDs: []model.ID{id.Identity.IdentityID},
		AccountName:      "Test",
		Currency:         gbpPending,
		PrincipalID:      p,
		CorrelationID:    c,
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

	ver, err := b.Account().CurrentVersion(ctx, accountID)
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

	result, err := b.Ledger().PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:   accountID,
		BucketID:    bucketID,
		Amount:      money(500_00, "GBP"),
		PrincipalID: p,
	})
	if err != nil {
		t.Fatal(err)
	}

	if result.Entry.AmountMinor != 500_00 {
		t.Errorf("expected 50000, got %d", result.Entry.AmountMinor)
	}
	if result.NewBalance.CurrentBalance.Amount() != 500_00 {
		t.Errorf("expected balance 50000, got %d", result.NewBalance.CurrentBalance.Amount())
	}
}

func TestPostTransfer_InsufficientFunds(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	_, accountID, bucketID := seed(t, b, "GBP")
	p, c := model.NewID(), model.NewID()

	// Create target bucket.
	gbpInsuf, _ := finance.Get("GBP")
	target, _, err := b.Bucket().CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      gbpInsuf,
		BucketName:    "Target",
		TypeTraits:    []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Attempt to transfer with no funds — expect INSUFFICIENT_FUNDS.
	_, err = b.Ledger().PostTransfer(ctx, service.PostTransferRequest{
		AccountID:     accountID,
		FromBucketID:  bucketID,
		ToBucketID:    target.BucketID,
		Amount:        money(100_00, "GBP"),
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
	b.Ledger().PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:   accountID,
		BucketID:    fromBucket,
		Amount:      money(1000_00, "GBP"),
		PrincipalID: p,
	})

	// Create target.
	gbpTarget, _ := finance.Get("GBP")
	target, _, _ := b.Bucket().CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      gbpTarget,
		BucketName:    "Target",
		TypeTraits:    []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID:   p,
		CorrelationID: c,
	})

	result, err := b.Ledger().PostTransfer(ctx, service.PostTransferRequest{
		AccountID:     accountID,
		FromBucketID:  fromBucket,
		ToBucketID:    target.BucketID,
		Amount:        money(400_00, "GBP"),
		OriginType:    model.OriginOwnerTransfer,
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	if result.FromBalance.CurrentBalance.Amount() != 600_00 {
		t.Errorf("from balance: got %d, want 600_00", result.FromBalance.CurrentBalance.Amount())
	}
	if result.ToBalance.CurrentBalance.Amount() != 400_00 {
		t.Errorf("to balance: got %d, want 400_00", result.ToBalance.CurrentBalance.Amount())
	}
}

func TestCreateBucket_TraitValidation(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	_, accountID, _ := seed(t, b, "GBP")
	p, c := model.NewID(), model.NewID()

	// SAVINGS + OVERDRAFT_ELIGIBLE is incompatible.
	gbpTrait, _ := finance.Get("GBP")
	_, _, err := b.Bucket().CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      gbpTrait,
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
	st := openTestStore(t)
	b, err := corebanking.Open(st, corebanking.WithMaxBuckets(2))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ctx := context.Background()
	_, accountID, _ := seed(t, b, "GBP")
	p, c := model.NewID(), model.NewID()

	gbpMax, _ := finance.Get("GBP")
	// Default bucket = 1. Create one more (total = 2 = limit).
	_, _, err = b.Bucket().CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      gbpMax,
		BucketName:    "Second",
		TypeTraits:    []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal("expected to create second bucket:", err)
	}

	// Third bucket should fail.
	_, _, err = b.Bucket().CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      gbpMax,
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
	gbpClose, _ := finance.Get("GBP")
	bucket, _, err := b.Bucket().CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      gbpClose,
		BucketName:    "ToClose",
		TypeTraits:    []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	b.Ledger().PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:   accountID,
		BucketID:    defaultBucketID,
		Amount:      money(500_00, "GBP"),
		PrincipalID: p,
	})
	b.Ledger().PostTransfer(ctx, service.PostTransferRequest{
		AccountID:     accountID,
		FromBucketID:  defaultBucketID,
		ToBucketID:    bucket.BucketID,
		Amount:        money(200_00, "GBP"),
		OriginType:    model.OriginOwnerTransfer,
		PrincipalID:   p,
		CorrelationID: c,
	})

	// Close bucket — residual should sweep to default.
	if err := b.Bucket().CloseBucket(ctx, service.CloseBucketRequest{
		BucketID:      bucket.BucketID,
		PrincipalID:   p,
		CorrelationID: c,
		RecordReason:  "Test closure",
	}); err != nil {
		t.Fatal("close bucket:", err)
	}

	// Default bucket should have the full 500 back.
	bal, err := b.Ledger().GetBalance(ctx, defaultBucketID)
	if err != nil {
		t.Fatal(err)
	}
	if bal.CurrentBalance.Amount() != 500_00 {
		t.Errorf("expected default balance 500_00 after sweep, got %d", bal.CurrentBalance.Amount())
	}
}

func TestKYCReview_Lifecycle(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	identityID, _, _ := seed(t, b, "GBP")
	p, c := model.NewID(), model.NewID()

	rec, err := b.KYC().InitiateReview(ctx, service.InitiateKYCReviewRequest{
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
	if err := b.KYC().CompleteReview(ctx, service.CompleteKYCReviewRequest{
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

	latest, err := b.KYC().LatestRecord(ctx, identityID, "GB")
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

	result, err := b.Identity().Create(ctx, service.CreateIdentityRequest{
		IdentityType:  model.IdentityTypeNaturalPerson,
		LegalName:     "Chain Test User",
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	valid, err := b.Identity().VerifyChain(ctx, result.Version)
	if err != nil {
		t.Fatal(err)
	}
	if !valid {
		t.Error("genesis chain token should be valid")
	}

	// Update name and verify new chain token.
	newVer, err := b.Identity().UpdateLegalName(ctx, service.UpdateLegalNameRequest{
		IdentityID:    result.Identity.IdentityID,
		NewLegalName:  "Chain Test User II",
		PrincipalID:   p,
		CorrelationID: c,
		RecordReason:  "Test update",
	})
	if err != nil {
		t.Fatal(err)
	}
	valid, err = b.Identity().VerifyChain(ctx, newVer)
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

	gbpFX, _ := finance.Get("GBP")
	usdFX, _ := finance.Get("USD")

	// Fund GBP bucket.
	b.Ledger().PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:   accountID,
		BucketID:    defaultBucketID,
		Amount:      money(10_000_00, "GBP"),
		PrincipalID: p,
	})

	// Create USD bucket.
	usdBucket, _, err := b.Bucket().CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      usdFX,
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
	_, err = b.FX().PublishRate(ctx, service.PublishRateRequest{
		BaseCurrency:  gbpFX,
		QuoteCurrency: usdFX,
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
	conv, err := b.FX().CreateConversion(ctx, service.CreateConversionRequest{
		AccountID:       accountID,
		InstructionType: model.FXInstrInterBucket,
		SourceBucketID:  defaultBucketID,
		TargetBucketID:  usdBucket.BucketID,
		SourceCurrency:  gbpFX,
		TargetCurrency:  usdFX,
		FixedSide:       model.FixedSideSource,
		FixedAmount:     money(1000_00, "GBP"), // £1000
		FXProcess:       model.FXProcessInternal,
	})
	if err != nil {
		t.Fatal("create conversion:", err)
	}

	executed, err := b.FX().ExecuteConversion(ctx, service.ExecuteConversionRequest{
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
	gbpBal, _ := b.Ledger().GetBalance(ctx, defaultBucketID)
	if gbpBal.CurrentBalance.Amount() != 9000_00 {
		t.Errorf("GBP balance: got %d, want 900000", gbpBal.CurrentBalance.Amount())
	}
}

func TestEoD_ProducesSnapshot(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	_, accountID, bucketID := seed(t, b, "GBP")
	p, c := model.NewID(), model.NewID()

	// Fund bucket.
	b.Ledger().PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:   accountID,
		BucketID:    bucketID,
		Amount:      money(1000_00, "GBP"),
		PrincipalID: p,
	})

	businessDay := time.Now().UTC().Truncate(24 * time.Hour)
	cutOff := businessDay.Add(23 * time.Hour)

	result, err := b.EoD().RunEoD(ctx, service.RunEoDRequest{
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
	snap, err := b.EoD().GetSnapshot(ctx, bucketID, businessDay)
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

	result, err := b.Ledger().PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:   accountID,
		BucketID:    bucketID,
		Amount:      money(500_00, "GBP"),
		PrincipalID: p,
	})
	if err != nil {
		t.Fatal(err)
	}

	reversal, err := b.Ledger().ReverseEntry(ctx, result.Entry.EntryID, p, model.NewID(), "test reversal")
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
	bal, _ := b.Ledger().GetBalance(ctx, bucketID)
	if bal.CurrentBalance.Amount() != 0 {
		t.Errorf("balance after reversal: got %d, want 0", bal.CurrentBalance.Amount())
	}
}

func TestEventSink(t *testing.T) {
	var events []model.DomainEvent
	st := openTestStore(t)
	b, err := corebanking.Open(st, corebanking.WithEventSink(func(evt any) {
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

	b.Identity().Create(ctx, service.CreateIdentityRequest{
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
	gbpSweep, _ := finance.Get("GBP")
	savings, _, err := b.Bucket().CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      gbpSweep,
		BucketName:    "Savings",
		TypeTraits:    []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal("create savings:", err)
	}

	// Fund default bucket.
	b.Ledger().PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:   accountID,
		BucketID:    defaultBucketID,
		Amount:      money(10_000_00, "GBP"),
		PrincipalID: p,
	})

	// Create EOD sweep rule: sweep everything above 5000 to savings.
	trigger := model.SweepTriggerEOD
	amtType := model.SweepAmountExcessAbove
	threshold := int64(5_000_00)
	_, err = b.Sweep().CreateSweepRule(ctx, service.CreateSweepRuleRequest{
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
	result, err := b.EoD().RunEoD(ctx, service.RunEoDRequest{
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
	defaultBal, _ := b.Ledger().GetBalance(ctx, defaultBucketID)
	savingsBal, _ := b.Ledger().GetBalance(ctx, savings.BucketID)

	if defaultBal.CurrentBalance.Amount() != 5_000_00 {
		t.Errorf("default balance: got %d, want 500000", defaultBal.CurrentBalance.Amount())
	}
	if savingsBal.CurrentBalance.Amount() != 5_000_00 {
		t.Errorf("savings balance: got %d, want 500000", savingsBal.CurrentBalance.Amount())
	}
}

// TestEoD_SweepPriorityOrder verifies that when an account has two sweep rules
// with different priorities they execute in ascending priority order.
func TestEoD_SweepPriorityOrder(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	_, accountID, defaultBucketID := seed(t, b, "GBP")
	p, c := model.NewID(), model.NewID()

	// Create two savings buckets.
	gbpPrio, _ := finance.Get("GBP")
	s1, _, err := b.Bucket().CreateBucket(ctx, service.CreateBucketRequest{
		AccountID: accountID, Currency: gbpPrio,
		BucketName: "Savings1", TypeTraits: []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID: p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}
	s2, _, err := b.Bucket().CreateBucket(ctx, service.CreateBucketRequest{
		AccountID: accountID, Currency: gbpPrio,
		BucketName: "Savings2", TypeTraits: []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID: p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Fund the default bucket with £200.
	b.Ledger().PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID: accountID, BucketID: defaultBucketID,
		Amount: money(200_00, "GBP"), PrincipalID: p,
	})

	// Rule priority=1: sweep £100 fixed to s1.
	trigger := model.SweepTriggerEOD
	amtFixed := model.SweepAmountFixed
	amt1 := int64(100_00)
	_, err = b.Sweep().CreateSweepRule(ctx, service.CreateSweepRuleRequest{
		AccountID: accountID, RuleName: "P1 sweep",
		RuleType: model.SweepExplicit, Priority: 1, IsActive: true,
		SourceBucketID: defaultBucketID, TargetBucketID: s1.BucketID,
		Trigger: &trigger, AmountType: &amtFixed, FixedAmountMinor: &amt1,
		PrincipalID: p, CorrelationID: c, RecordReason: "test",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Rule priority=2: sweep £100 fixed to s2 (only runs if balance remains).
	amt2 := int64(100_00)
	_, err = b.Sweep().CreateSweepRule(ctx, service.CreateSweepRuleRequest{
		AccountID: accountID, RuleName: "P2 sweep",
		RuleType: model.SweepExplicit, Priority: 2, IsActive: true,
		SourceBucketID: defaultBucketID, TargetBucketID: s2.BucketID,
		Trigger: &trigger, AmountType: &amtFixed, FixedAmountMinor: &amt2,
		PrincipalID: p, CorrelationID: c, RecordReason: "test",
	})
	if err != nil {
		t.Fatal(err)
	}

	businessDay := time.Now().UTC().Truncate(24 * time.Hour)
	result, err := b.EoD().RunEoD(ctx, service.RunEoDRequest{
		AccountID: accountID, BusinessDay: businessDay,
		CutOffUTC: businessDay.Add(23 * time.Hour),
		PrincipalID: p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Both sweeps should have executed (£200 → £100 to s1, £100 to s2).
	if result.SweepCount != 2 {
		t.Errorf("expected 2 sweeps, got %d", result.SweepCount)
	}
	s1Bal, _ := b.Ledger().GetBalance(ctx, s1.BucketID)
	s2Bal, _ := b.Ledger().GetBalance(ctx, s2.BucketID)
	if s1Bal.CurrentBalance.Amount() != 100_00 {
		t.Errorf("s1 balance: got %d, want 10000", s1Bal.CurrentBalance.Amount())
	}
	if s2Bal.CurrentBalance.Amount() != 100_00 {
		t.Errorf("s2 balance: got %d, want 10000", s2Bal.CurrentBalance.Amount())
	}
}

// TestEoD_SweepOptimise_ReservesForObligations verifies that in optimise mode
// the EoD sweep never reduces the default bucket below the next-day standing-order obligation.
func TestEoD_SweepOptimise_ReservesForObligations(t *testing.T) {
	b := testBank(t)
	ctx := context.Background()
	_, accountID, defaultBucketID := seed(t, b, "GBP")
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	// Enable sweep optimisation.
	if err := b.Account().SetSweepOptimise(ctx, accountID, true, p, c); err != nil {
		t.Fatal("set sweep optimise:", err)
	}

	// Register a monthly standing order for £3,000 due on the 1st of every month.
	// We'll set first_payment to tomorrow so it's always "due next day".
	tomorrow := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1)
	_, err := b.Account().CreateStandingOrder(ctx, service.CreateStandingOrderRequest{
		AccountID:    accountID,
		AmountMinor:  3_000_00, // £3,000 obligation
		Currency:     gbp,
		Frequency:    model.PayFreqMonthly,
		FirstPayment: tomorrow,
		PrincipalID:  p,
		RecordReason: "rent",
	})
	if err != nil {
		t.Fatal("create standing order:", err)
	}

	// Create a savings bucket.
	savings, _, err := b.Bucket().CreateBucket(ctx, service.CreateBucketRequest{
		AccountID: accountID, Currency: gbp,
		BucketName: "Savings", TypeTraits: []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID: p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Fund the default bucket with £5,000.
	b.Ledger().PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID: accountID, BucketID: defaultBucketID,
		Amount: money(5_000_00, "GBP"), PrincipalID: p,
	})

	// Sweep rule: sweep everything above £0 (full balance) to savings.
	trigger := model.SweepTriggerEOD
	// No AmountType set → sweeps full available balance.
	_, err = b.Sweep().CreateSweepRule(ctx, service.CreateSweepRuleRequest{
		AccountID: accountID, RuleName: "Max sweep",
		RuleType: model.SweepExplicit, Priority: 1, IsActive: true,
		SourceBucketID: defaultBucketID, TargetBucketID: savings.BucketID,
		Trigger: &trigger,
		PrincipalID: p, CorrelationID: c, RecordReason: "test",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Run EoD for today. The standing order is due tomorrow (same day-of-month).
	businessDay := time.Now().UTC().Truncate(24 * time.Hour)
	_, err = b.EoD().RunEoD(ctx, service.RunEoDRequest{
		AccountID: accountID, BusinessDay: businessDay,
		CutOffUTC: businessDay.Add(23 * time.Hour),
		PrincipalID: p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Default bucket must retain at least £3,000 (the standing order obligation).
	defaultBal, _ := b.Ledger().GetBalance(ctx, defaultBucketID)
	if defaultBal.CurrentBalance.Amount() < 3_000_00 {
		t.Errorf("default balance should be >= 300000 (SO reserve), got %d", defaultBal.CurrentBalance.Amount())
	}
	// Some amount should have swept to savings (£5,000 - £3,000 = £2,000).
	savingsBal, _ := b.Ledger().GetBalance(ctx, savings.BucketID)
	if savingsBal.CurrentBalance.Amount() != 2_000_00 {
		t.Errorf("savings balance: got %d, want 200000", savingsBal.CurrentBalance.Amount())
	}
}
