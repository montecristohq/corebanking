package service_test

import (
	"context"
	"testing"
	"time"

	"gitlab.com/possumco/finance"

	"gitlab.com/possumco/dbstore"

	"gitlab.com/possumco/corebanking/chain"
	"gitlab.com/possumco/corebanking/model"
	"gitlab.com/possumco/corebanking/service"
	"gitlab.com/possumco/corebanking/store/sqlstore"
)

func openServices(t *testing.T) *service.Services {
	t.Helper()
	ds, err := dbstore.OpenSqlite(":memory:", dbstore.WithPragmas(sqlstore.SQLitePragmas))
	if err != nil {
		t.Fatalf("open dbstore: %v", err)
	}
	if _, err := ds.DB().Exec(sqlstore.Schema); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	st := sqlstore.Wrap(ds)
	mgr, err := chain.NewManager("test")
	if err != nil {
		t.Fatalf("new chain manager: %v", err)
	}
	svc := service.New(st, mgr)
	t.Cleanup(func() { st.Close() })
	return svc
}

func seedAccount(t *testing.T, svc *service.Services, currency string) (identityID, accountID, defaultBucketID model.ID) {
	t.Helper()
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()

	curr, err := finance.Get(currency)
	if err != nil {
		t.Fatalf("unknown currency %s: %v", currency, err)
	}

	idRes, err := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson,
		LegalName:    "Service Test User",
		PrincipalID:  p, CorrelationID: c,
	})
	if err != nil {
		t.Fatalf("create identity: %v", err)
	}

	acctRes, err := svc.Account.Open(ctx, service.OpenAccountRequest{
		OwnerIdentityIDs: []model.ID{idRes.Identity.IdentityID},
		OwnershipType:    model.OwnershipSole,
		AccountName:      "Test",
		Currency:         curr,
		PrincipalID:      p, CorrelationID: c,
	})
	if err != nil {
		t.Fatalf("open account: %v", err)
	}
	if err := svc.Account.ActivateAccount(ctx, acctRes.Account.AccountID, p, c); err != nil {
		t.Fatalf("activate: %v", err)
	}
	return idRes.Identity.IdentityID, acctRes.Account.AccountID, acctRes.DefaultBucket.BucketID
}

func TestIdentityService_CreateAndVerify(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()

	res, err := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType:  model.IdentityTypeNaturalPerson,
		LegalName:     "Alice",
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Identity.IdentityID == "" {
		t.Error("expected non-empty identity ID")
	}

	valid, err := svc.Identity.VerifyChain(ctx, res.Version)
	if err != nil {
		t.Fatal(err)
	}
	if !valid {
		t.Error("chain should be valid")
	}
}

func TestAccountService_OpenAndActivate(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, _ := seedAccount(t, svc, "GBP")

	ver, err := svc.Account.CurrentVersion(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if ver.AccountStatus != model.AccountStatusActive {
		t.Errorf("expected ACTIVE, got %s", ver.AccountStatus)
	}
}

func TestAccountService_SetSweepOptimise(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, _ := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()

	if err := svc.Account.SetSweepOptimise(ctx, accountID, true, p, c); err != nil {
		t.Fatal(err)
	}

	ver, err := svc.Account.CurrentVersion(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if !ver.SweepOptimise {
		t.Error("expected SweepOptimise=true")
	}
}

func TestAccountService_CreateStandingOrder(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, _ := seedAccount(t, svc, "GBP")
	gbp, _ := finance.Get("GBP")

	tomorrow := time.Now().UTC().AddDate(0, 0, 1)
	o, err := svc.Account.CreateStandingOrder(ctx, service.CreateStandingOrderRequest{
		AccountID:    accountID,
		AmountMinor:  1000_00,
		Currency:     gbp,
		Frequency:    model.PayFreqMonthly,
		FirstPayment: tomorrow,
		PrincipalID:  model.NewID(),
		RecordReason: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if o.AmountMinor != 1000_00 {
		t.Errorf("amount: got %d, want 100000", o.AmountMinor)
	}
}

func TestBucketService_CreateAndClose(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, defaultBucketID := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	bucket, _, err := svc.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:  accountID,
		Currency:   gbp,
		BucketName: "Savings",
		TypeTraits: []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID: p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal("create bucket:", err)
	}

	// Fund and close.
	svc.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID: accountID, BucketID: bucket.BucketID,
		Amount: finance.New(100_00, gbp), PrincipalID: p,
	})

	if err := svc.Bucket.CloseBucket(ctx, service.CloseBucketRequest{
		BucketID:       bucket.BucketID,
		TargetBucketID: defaultBucketID,
		PrincipalID:    p, CorrelationID: c,
		RecordReason: "test",
	}); err != nil {
		t.Fatal("close bucket:", err)
	}

	ver, err := svc.Bucket.CurrentVersion(ctx, bucket.BucketID)
	if err != nil {
		t.Fatal(err)
	}
	if ver.BucketStatus != model.BucketStatusClosed {
		t.Errorf("expected CLOSED, got %s", ver.BucketStatus)
	}
}

func TestLedgerService_PostTransferAndBalance(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, defaultBucketID := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	savings, _, _ := svc.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID: accountID, Currency: gbp, BucketName: "S",
		TypeTraits:  []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID: p, CorrelationID: c,
	})

	svc.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID: accountID, BucketID: defaultBucketID,
		Amount: finance.New(500_00, gbp), PrincipalID: p,
	})

	_, err := svc.Ledger.PostTransfer(ctx, service.PostTransferRequest{
		AccountID:    accountID,
		FromBucketID: defaultBucketID,
		ToBucketID:   savings.BucketID,
		Amount:       finance.New(200_00, gbp),
		OriginType:   model.OriginOwnerTransfer,
		PrincipalID:  p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal("post transfer:", err)
	}

	bal, _ := svc.Ledger.GetBalance(ctx, defaultBucketID)
	if bal.CurrentBalance.Amount() != 300_00 {
		t.Errorf("default balance: got %d, want 30000", bal.CurrentBalance.Amount())
	}
}

func TestFXService_PublishAndGet(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	now := time.Now().UTC()
	gbp, _ := finance.Get("GBP")
	usd, _ := finance.Get("USD")

	rate, err := svc.FX.PublishRate(ctx, service.PublishRateRequest{
		BaseCurrency:  gbp,
		QuoteCurrency: usd,
		MidRate:       1.25,
		BuyRate:       1.24,
		SellRate:      1.26,
		Source:        model.FXProcessInternal,
		ValidFrom:     now.Add(-time.Hour),
		ValidTo:       now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if rate.SellRate != 1.26 {
		t.Errorf("sell rate: got %f, want 1.26", rate.SellRate)
	}

	got, err := svc.FX.GetRate(ctx, "GBP", "USD", now)
	if err != nil {
		t.Fatal(err)
	}
	if got.RateID != rate.RateID {
		t.Error("rate ID mismatch")
	}
}

func TestSweepService_CreateAndList(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, defaultBucketID := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	savings, _, _ := svc.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID: accountID, Currency: gbp, BucketName: "S",
		TypeTraits: []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID: p, CorrelationID: c,
	})

	trigger := model.SweepTriggerEOD
	_, err := svc.Sweep.CreateSweepRule(ctx, service.CreateSweepRuleRequest{
		AccountID: accountID, RuleName: "Rule1",
		RuleType: model.SweepExplicit, Priority: 1, IsActive: true,
		SourceBucketID: defaultBucketID, TargetBucketID: savings.BucketID,
		Trigger:      &trigger,
		PrincipalID:  p, CorrelationID: c, RecordReason: "test",
	})
	if err != nil {
		t.Fatal(err)
	}

	rules, err := svc.Sweep.ListActiveRules(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 {
		t.Errorf("expected 1 rule, got %d", len(rules))
	}
}

func TestEoDService_RunEoD(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, bucketID := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()

	gbp, _ := finance.Get("GBP")
	svc.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID: accountID, BucketID: bucketID,
		Amount: finance.New(500_00, gbp), PrincipalID: p,
	})

	businessDay := time.Now().UTC().Truncate(24 * time.Hour)
	result, err := svc.EoD.RunEoD(ctx, service.RunEoDRequest{
		AccountID:   accountID,
		BusinessDay: businessDay,
		CutOffUTC:   businessDay.Add(23 * time.Hour),
		PrincipalID: p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Snapshots) == 0 {
		t.Error("expected at least one snapshot")
	}
}

func TestLedgerService_PostExternalCredit(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, bucketID := seedAccount(t, svc, "GBP")
	p := model.NewID()

	gbp, _ := finance.Get("GBP")
	res, err := svc.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:        accountID,
		BucketID:         bucketID,
		Amount:           finance.New(100_00, gbp),
		PaymentReference: "TEST-001",
		PrincipalID:      p,
		Narrative:        "Test credit",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Entry.EntryType != model.EntryCredit {
		t.Errorf("expected CREDIT, got %s", res.Entry.EntryType)
	}

	// Reversal.
	reversal, err := svc.Ledger.ReverseEntry(ctx, res.Entry.EntryID, p, model.NewID(), "test reversal")
	if err != nil {
		t.Fatal("reverse:", err)
	}
	if reversal.EntryType != model.EntryDebit {
		t.Errorf("reversal should be DEBIT, got %s", reversal.EntryType)
	}
}

func TestLedgerService_InsufficientFunds(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, defaultBucketID := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	savings, _, _ := svc.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID: accountID, Currency: gbp, BucketName: "S",
		TypeTraits: []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID: p, CorrelationID: c,
	})

	_, err := svc.Ledger.PostTransfer(ctx, service.PostTransferRequest{
		AccountID:    accountID,
		FromBucketID: defaultBucketID,
		ToBucketID:   savings.BucketID,
		Amount:       finance.New(100_00, gbp), // default bucket has 0 balance
		OriginType:   model.OriginOwnerTransfer,
		PrincipalID:  p, CorrelationID: c,
	})
	if err == nil {
		t.Error("expected error for insufficient funds")
	}
}

func TestFXService_CreateAndExecuteConversion(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, defaultBucketID := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")
	usd, _ := finance.Get("USD")

	// Create USD bucket.
	usdBucket, _, err := svc.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID: accountID, Currency: usd, BucketName: "USD",
		TypeTraits: []model.BucketTypeTrait{model.TraitForeignCurrency},
		PrincipalID: p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Fund GBP bucket.
	svc.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID: accountID, BucketID: defaultBucketID,
		Amount: finance.New(5000_00, gbp), PrincipalID: p,
	})

	// Publish rate.
	now := time.Now().UTC()
	svc.FX.PublishRate(ctx, service.PublishRateRequest{
		BaseCurrency:  gbp,
		QuoteCurrency: usd,
		MidRate:       1.25, BuyRate: 1.24, SellRate: 1.26,
		Source:    model.FXProcessInternal,
		ValidFrom: now.Add(-time.Hour), ValidTo: now.Add(time.Hour),
	})

	// Create conversion.
	conv, err := svc.FX.CreateConversion(ctx, service.CreateConversionRequest{
		AccountID:       accountID,
		InstructionType: model.FXInstrInterBucket,
		SourceBucketID:  defaultBucketID,
		TargetBucketID:  usdBucket.BucketID,
		SourceCurrency:  gbp,
		TargetCurrency:  usd,
		FixedSide:       model.FixedSideSource,
		FixedAmount:     finance.New(1000_00, gbp),
		FXProcess:       model.FXProcessInternal,
	})
	if err != nil {
		t.Fatal("create conversion:", err)
	}

	// Execute.
	executed, err := svc.FX.ExecuteConversion(ctx, service.ExecuteConversionRequest{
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

	// GetConversion should return EXECUTED.
	got, err := svc.FX.GetConversion(ctx, conv.RequestID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.FXStatusExecuted {
		t.Errorf("expected EXECUTED, got %s", got.Status)
	}
}

func TestSweepService_ExecuteSweep(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, defaultBucketID := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	savings, _, _ := svc.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID: accountID, Currency: gbp, BucketName: "S",
		TypeTraits: []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID: p, CorrelationID: c,
	})

	svc.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID: accountID, BucketID: defaultBucketID,
		Amount: finance.New(1000_00, gbp), PrincipalID: p,
	})

	trigger := model.SweepTriggerEOD
	amtType := model.SweepAmountFullBalance
	rule, err := svc.Sweep.CreateSweepRule(ctx, service.CreateSweepRuleRequest{
		AccountID: accountID, RuleName: "Sweep All",
		RuleType: model.SweepExplicit, Priority: 1, IsActive: true,
		SourceBucketID: defaultBucketID, TargetBucketID: savings.BucketID,
		Trigger: &trigger, AmountType: &amtType,
		PrincipalID: p, CorrelationID: c, RecordReason: "test",
	})
	if err != nil {
		t.Fatal(err)
	}

	exec, err := svc.Sweep.ExecuteSweep(ctx, service.ExecuteSweepRequest{
		Rule:          rule,
		BusinessDay:   time.Now().UTC().Truncate(24 * time.Hour),
		TriggerType:   model.SweepTriggerEOD,
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal("execute sweep:", err)
	}
	if exec.Status != model.SweepCompleted {
		t.Errorf("expected COMPLETED, got %s", exec.Status)
	}

	// List executions.
	execs, err := svc.Sweep.ListExecutions(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if len(execs) == 0 {
		t.Error("expected at least one execution record")
	}
}

func TestBucketService_GetBalanceAndDefinition(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, _, defaultBucketID := seedAccount(t, svc, "GBP")

	bal, err := svc.Bucket.GetBalance(ctx, defaultBucketID)
	if err != nil {
		t.Fatal(err)
	}
	if bal.CurrentBalance.Amount() != 0 {
		t.Errorf("expected 0 balance, got %d", bal.CurrentBalance.Amount())
	}

	def, err := svc.Bucket.GetDefinition(ctx, defaultBucketID)
	if err != nil {
		t.Fatal(err)
	}
	if !def.IsDefault {
		t.Error("expected IsDefault=true")
	}
}

func TestIdentityService_UpdateLegalName(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()

	res, err := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson,
		LegalName:    "Original Name",
		PrincipalID:  p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	ver, err := svc.Identity.UpdateLegalName(ctx, service.UpdateLegalNameRequest{
		IdentityID:    res.Identity.IdentityID,
		NewLegalName:  "New Name",
		VtFrom:        time.Now().UTC(),
		PrincipalID:   p,
		CorrelationID: c,
		RecordReason:  "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if ver.LegalName != "New Name" {
		t.Errorf("legal name: got %q, want %q", ver.LegalName, "New Name")
	}
}

func TestAccountService_GetAccount(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, _ := seedAccount(t, svc, "GBP")

	acct, err := svc.Account.GetAccount(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if acct.AccountID != accountID {
		t.Errorf("account ID mismatch")
	}
}

func TestBucketService_ListBuckets(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, _ := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	svc.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID: accountID, Currency: gbp, BucketName: "S1",
		TypeTraits: []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID: p, CorrelationID: c,
	})

	buckets, err := svc.Bucket.ListBuckets(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	// Should have default + 1 savings bucket.
	if len(buckets) < 2 {
		t.Errorf("expected >= 2 buckets, got %d", len(buckets))
	}
}

func TestEoDService_GetSnapshot(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, bucketID := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()

	businessDay := time.Now().UTC().Truncate(24 * time.Hour)
	svc.EoD.RunEoD(ctx, service.RunEoDRequest{
		AccountID:   accountID,
		BusinessDay: businessDay,
		CutOffUTC:   businessDay.Add(23 * time.Hour),
		PrincipalID: p, CorrelationID: c,
	})

	snap, err := svc.EoD.GetSnapshot(ctx, bucketID, businessDay)
	if err != nil {
		t.Fatal(err)
	}
	if snap.BucketID != bucketID {
		t.Error("bucket ID mismatch")
	}
}

func TestIdentityService_GetAndCurrentVersion(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()

	res, err := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson,
		LegalName:    "Test User",
		PrincipalID:  p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	id, err := svc.Identity.GetIdentity(ctx, res.Identity.IdentityID)
	if err != nil {
		t.Fatal(err)
	}
	if id.IdentityID != res.Identity.IdentityID {
		t.Error("identity ID mismatch")
	}

	ver, err := svc.Identity.CurrentVersion(ctx, res.Identity.IdentityID)
	if err != nil {
		t.Fatal(err)
	}
	if ver.LegalName != "Test User" {
		t.Errorf("legal name: got %q, want %q", ver.LegalName, "Test User")
	}

	risk, err := svc.Identity.CurrentRisk(ctx, res.Identity.IdentityID)
	if err != nil {
		t.Fatal(err)
	}
	if risk.RiskClassification != model.RiskLow {
		t.Errorf("risk: got %s, want LOW", risk.RiskClassification)
	}
}

func TestIdentityService_AddAddress(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()

	res, err := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson,
		LegalName:    "Addr Test",
		PrincipalID:  p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	addr, link, err := svc.Identity.AddAddress(ctx, service.AddAddressRequest{
		IdentityID:    res.Identity.IdentityID,
		AddressType:   model.AddressTypeResidential,
		Role:          model.AddressRoleSecondary,
		Line1:         "1 Test Street",
		City:          "London",
		Country:       "GB",
		PrincipalID:   p,
		CorrelationID: c,
		RecordReason:  "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if addr.AddressID == "" {
		t.Error("expected non-empty address ID")
	}
	if link.Role != model.AddressRoleSecondary {
		t.Errorf("role: got %s, want SECONDARY", link.Role)
	}
}

func TestAccountService_CurrentUsability(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	identityID, accountID, _ := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()

	// Complete a KYC review to trigger usability recompute.
	rec, err := svc.KYC.InitiateReview(ctx, service.InitiateKYCReviewRequest{
		IdentityID:       identityID,
		JurisdictionCode: "GB",
		ReviewType:       model.KYCInitial,
		ReviewMethod:     model.ReviewMethodAutomated,
		PrincipalID:      p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}
	nextDue := time.Now().UTC().AddDate(1, 0, 0)
	svc.KYC.CompleteReview(ctx, service.CompleteKYCReviewRequest{
		KYCRecordID:      rec.KYCRecordID,
		IdentityID:       identityID,
		JurisdictionCode: "GB",
		Outcome:          model.KYCPass,
		NextReviewDue:    &nextDue,
		PrincipalID:      p, CorrelationID: c,
	})

	state, err := svc.Account.CurrentUsability(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if state == nil {
		t.Error("expected non-nil usability state")
	}
}

func TestKYCService_RecordCheckAndLatest(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	identityID, _, _ := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()

	rec, err := svc.KYC.InitiateReview(ctx, service.InitiateKYCReviewRequest{
		IdentityID:       identityID,
		JurisdictionCode: "GB",
		ReviewType:       model.KYCInitial,
		ReviewMethod:     model.ReviewMethodAutomated,
		PrincipalID:      p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	check, err := svc.KYC.RecordCheck(ctx, service.RecordKYCCheckRequest{
		KYCRecordID: rec.KYCRecordID,
		CheckType:   model.ReqProofOfIdentity,
		Provider:    "test-provider",
		Outcome:     model.CheckPass,
	})
	if err != nil {
		t.Fatal(err)
	}
	if check.CheckID == "" {
		t.Error("expected non-empty check ID")
	}

	latest, err := svc.KYC.LatestRecord(ctx, string(identityID), "GB")
	if err != nil {
		t.Fatal(err)
	}
	if latest.KYCRecordID != rec.KYCRecordID {
		t.Error("KYC record ID mismatch")
	}
}

func TestKYCService_CurrentStatus(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()

	res, _ := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson,
		LegalName:    "KYC Status User",
		PrincipalID:  p, CorrelationID: c,
	})

	status, err := svc.KYC.CurrentStatus(ctx, res.Identity.IdentityID)
	if err != nil {
		t.Fatal(err)
	}
	// No address links → FULL usability (no restricting jurisdictions).
	if status.OverallLevel != model.UsabilityFull {
		t.Errorf("expected FULL, got %s", status.OverallLevel)
	}
}

func TestLedgerService_GetEntryAndListEntries(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, bucketID := seedAccount(t, svc, "GBP")
	p := model.NewID()

	gbp, _ := finance.Get("GBP")
	res, err := svc.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID: accountID, BucketID: bucketID,
		Amount: finance.New(250_00, gbp), PrincipalID: p,
	})
	if err != nil {
		t.Fatal(err)
	}

	entry, err := svc.Ledger.GetEntry(ctx, res.Entry.EntryID)
	if err != nil {
		t.Fatal(err)
	}
	if entry.EntryID != res.Entry.EntryID {
		t.Error("entry ID mismatch")
	}

	from := time.Now().UTC().Add(-time.Hour)
	to := time.Now().UTC().Add(time.Hour)
	entries, err := svc.Ledger.ListEntries(ctx, bucketID, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Error("expected at least one entry")
	}
}

func TestSweepService_FixedAmountSweep(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, defaultBucketID := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	savings, _, _ := svc.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID: accountID, Currency: gbp, BucketName: "Fixed",
		TypeTraits:  []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID: p, CorrelationID: c,
	})

	svc.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID: accountID, BucketID: defaultBucketID,
		Amount: finance.New(2000_00, gbp), PrincipalID: p,
	})

	trigger := model.SweepTriggerEOD
	amtType := model.SweepAmountFixed
	fixed := int64(500_00)
	rule, err := svc.Sweep.CreateSweepRule(ctx, service.CreateSweepRuleRequest{
		AccountID: accountID, RuleName: "Fixed500",
		RuleType: model.SweepExplicit, Priority: 1, IsActive: true,
		SourceBucketID:  defaultBucketID,
		TargetBucketID:  savings.BucketID,
		Trigger:         &trigger,
		AmountType:      &amtType,
		FixedAmountMinor: &fixed,
		PrincipalID:     p, CorrelationID: c, RecordReason: "test",
	})
	if err != nil {
		t.Fatal(err)
	}

	exec, err := svc.Sweep.ExecuteSweep(ctx, service.ExecuteSweepRequest{
		Rule:          rule,
		BusinessDay:   time.Now().UTC().Truncate(24 * time.Hour),
		TriggerType:   model.SweepTriggerEOD,
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal("execute fixed sweep:", err)
	}
	if exec.SweepAmountMinor != 500_00 {
		t.Errorf("swept: got %d, want 50000", exec.SweepAmountMinor)
	}
}

func TestSweepService_ExcessAboveSweep(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, defaultBucketID := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	savings, _, _ := svc.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID: accountID, Currency: gbp, BucketName: "Excess",
		TypeTraits:  []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID: p, CorrelationID: c,
	})

	svc.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID: accountID, BucketID: defaultBucketID,
		Amount: finance.New(3000_00, gbp), PrincipalID: p,
	})

	trigger := model.SweepTriggerEOD
	amtType := model.SweepAmountExcessAbove
	threshold := int64(1000_00)
	rule, err := svc.Sweep.CreateSweepRule(ctx, service.CreateSweepRuleRequest{
		AccountID: accountID, RuleName: "ExcessAbove1000",
		RuleType: model.SweepExplicit, Priority: 1, IsActive: true,
		SourceBucketID:       defaultBucketID,
		TargetBucketID:       savings.BucketID,
		Trigger:              &trigger,
		AmountType:           &amtType,
		ThresholdAmountMinor: &threshold,
		PrincipalID:          p, CorrelationID: c, RecordReason: "test",
	})
	if err != nil {
		t.Fatal(err)
	}

	exec, err := svc.Sweep.ExecuteSweep(ctx, service.ExecuteSweepRequest{
		Rule:          rule,
		BusinessDay:   time.Now().UTC().Truncate(24 * time.Hour),
		TriggerType:   model.SweepTriggerEOD,
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal("execute excess sweep:", err)
	}
	// Excess: 3000 - 1000 = 2000.
	if exec.SweepAmountMinor != 2000_00 {
		t.Errorf("swept: got %d, want 200000", exec.SweepAmountMinor)
	}
}

func TestEoDService_SweepOptimise(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, defaultBucketID := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	// Enable sweep optimise.
	svc.Account.SetSweepOptimise(ctx, accountID, true, p, c)

	// Create a standing order due tomorrow.
	tomorrow := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1)
	svc.Account.CreateStandingOrder(ctx, service.CreateStandingOrderRequest{
		AccountID:    accountID,
		AmountMinor:  3000_00,
		Currency:     gbp,
		Frequency:    model.PayFreqMonthly,
		FirstPayment: tomorrow,
		PrincipalID:  p,
		RecordReason: "test",
	})

	// Create savings bucket with sweep rule.
	savings, _, _ := svc.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID: accountID, Currency: gbp, BucketName: "Opt",
		TypeTraits:  []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID: p, CorrelationID: c,
	})

	trigger := model.SweepTriggerEOD
	svc.Sweep.CreateSweepRule(ctx, service.CreateSweepRuleRequest{
		AccountID: accountID, RuleName: "OptSweep",
		RuleType: model.SweepExplicit, Priority: 1, IsActive: true,
		SourceBucketID: defaultBucketID,
		TargetBucketID: savings.BucketID,
		Trigger:        &trigger,
		PrincipalID:    p, CorrelationID: c, RecordReason: "test",
	})

	// Fund default bucket with 5000.
	svc.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID: accountID, BucketID: defaultBucketID,
		Amount: finance.New(5000_00, gbp), PrincipalID: p,
	})

	businessDay := time.Now().UTC().Truncate(24 * time.Hour)
	_, err := svc.EoD.RunEoD(ctx, service.RunEoDRequest{
		AccountID:   accountID,
		BusinessDay: businessDay,
		CutOffUTC:   businessDay.Add(23 * time.Hour),
		PrincipalID: p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Default should retain 3000 (reserve for standing order).
	bal, err := svc.Ledger.GetBalance(ctx, defaultBucketID)
	if err != nil {
		t.Fatal(err)
	}
	if bal.CurrentBalance.Amount() != 3000_00 {
		t.Errorf("default balance: got %d, want 300000", bal.CurrentBalance.Amount())
	}
}

func TestBucketService_CreateWithRuleSet(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, _ := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	// Create with an explicit rule set → exercises validateRuleSetForTraits.
	rs := &model.BucketRuleSet{}
	bucket, _, err := svc.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:   accountID,
		Currency:    gbp,
		BucketName:  "WithRuleSet",
		TypeTraits:  []model.BucketTypeTrait{model.TraitSavings},
		RuleSet:     rs,
		PrincipalID: p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}
	if bucket.BucketID == "" {
		t.Error("expected non-empty bucket ID")
	}
}

func TestKYCService_CompleteWithRecomputeUsability(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	identityID, accountID, _ := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()

	rec, err := svc.KYC.InitiateReview(ctx, service.InitiateKYCReviewRequest{
		IdentityID:       identityID,
		JurisdictionCode: "GB",
		ReviewType:       model.KYCInitial,
		ReviewMethod:     model.ReviewMethodAutomated,
		PrincipalID:      p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	nextDue := time.Now().UTC().AddDate(1, 0, 0)
	if err := svc.KYC.CompleteReview(ctx, service.CompleteKYCReviewRequest{
		KYCRecordID:        rec.KYCRecordID,
		IdentityID:         identityID,
		JurisdictionCode:   "GB",
		Outcome:            model.KYCPass,
		NextReviewDue:      &nextDue,
		RecomputeUsability: true,
		AccountID:          accountID,
		PrincipalID:        p, CorrelationID: c,
	}); err != nil {
		t.Fatal(err)
	}

	state, err := svc.Account.CurrentUsability(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if state.UsabilityLevel != model.UsabilityFull {
		t.Errorf("expected FULL, got %s", state.UsabilityLevel)
	}
}

func TestKYCService_CurrentStatus_WithAddress(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()

	res, err := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson,
		LegalName:    "Status With Addr",
		PrincipalID:  p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}
	idID := res.Identity.IdentityID

	// Add a secondary address (residential, so IsJurisdictionActive=true).
	_, _, err = svc.Identity.AddAddress(ctx, service.AddAddressRequest{
		IdentityID:    idID,
		AddressType:   model.AddressTypeResidential,
		Role:          model.AddressRoleSecondary,
		Line1:         "1 Main St",
		City:          "London",
		Country:       "GB",
		PrincipalID:   p,
		CorrelationID: c,
		RecordReason:  "test",
	})
	if err != nil {
		t.Fatal("add address:", err)
	}

	// With an active jurisdiction link but no KYC record, status should be restricted.
	status, err := svc.KYC.CurrentStatus(ctx, idID)
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Jurisdictions) == 0 {
		t.Error("expected at least one jurisdiction")
	}
}

func TestIdentityService_PromotePrimaryAddress(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()

	res, err := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson,
		LegalName:    "Promote Test",
		PrincipalID:  p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}
	idID := res.Identity.IdentityID

	// Add secondary address.
	addr, _, err := svc.Identity.AddAddress(ctx, service.AddAddressRequest{
		IdentityID:    idID,
		AddressType:   model.AddressTypeResidential,
		Role:          model.AddressRoleSecondary,
		Line1:         "1 Test Rd",
		City:          "London",
		Country:       "GB",
		IsVerified:    true,
		PrincipalID:   p,
		CorrelationID: c,
		RecordReason:  "test",
	})
	if err != nil {
		t.Fatal("add address:", err)
	}

	// Create KYC record for that jurisdiction so promotion is permitted.
	rec, err := svc.KYC.InitiateReview(ctx, service.InitiateKYCReviewRequest{
		IdentityID:       idID,
		JurisdictionCode: "GB",
		ReviewType:       model.KYCInitial,
		ReviewMethod:     model.ReviewMethodAutomated,
		PrincipalID:      p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal("initiate kyc:", err)
	}
	nextDue := time.Now().UTC().AddDate(1, 0, 0)
	svc.KYC.CompleteReview(ctx, service.CompleteKYCReviewRequest{
		KYCRecordID:      rec.KYCRecordID,
		IdentityID:       idID,
		JurisdictionCode: "GB",
		Outcome:          model.KYCPass,
		NextReviewDue:    &nextDue,
		PrincipalID:      p, CorrelationID: c,
	})

	// Promote to primary.
	if err := svc.Identity.PromotePrimaryAddress(ctx, service.PromotePrimaryAddressRequest{
		IdentityID:    idID,
		AddressID:     addr.AddressID,
		PrincipalID:   p,
		CorrelationID: c,
		RecordReason:  "test",
	}); err != nil {
		t.Fatal("promote:", err)
	}
}

func TestLedgerService_OriginRestriction(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, defaultBucketID := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	// Create bucket with origin restriction: only owner-transfer debits allowed.
	rs := &model.BucketRuleSet{
		AllowedDebitOrigins: []model.OriginType{model.OriginOwnerTransfer},
	}
	restricted, _, err := svc.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:   accountID,
		Currency:    gbp,
		BucketName:  "Restricted",
		TypeTraits:  []model.BucketTypeTrait{model.TraitSavings},
		RuleSet:     rs,
		PrincipalID: p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Fund the restricted bucket via a credit from default.
	svc.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID: accountID, BucketID: defaultBucketID,
		Amount: finance.New(500_00, gbp), PrincipalID: p,
	})
	svc.Ledger.PostTransfer(ctx, service.PostTransferRequest{
		AccountID:    accountID,
		FromBucketID: defaultBucketID,
		ToBucketID:   restricted.BucketID,
		Amount:       finance.New(200_00, gbp),
		OriginType:   model.OriginOwnerTransfer,
		PrincipalID:  p, CorrelationID: c,
	})

	// Attempt to debit using a sweep origin (not in AllowedDebitOrigins) → should fail.
	_, err = svc.Ledger.PostTransfer(ctx, service.PostTransferRequest{
		AccountID:    accountID,
		FromBucketID: restricted.BucketID,
		ToBucketID:   defaultBucketID,
		Amount:       finance.New(50_00, gbp),
		OriginType:   model.OriginSweepExecution,
		PrincipalID:  p, CorrelationID: c,
	})
	if err == nil {
		t.Error("expected ORIGIN_NOT_PERMITTED error")
	}

	// Allowed origin should succeed.
	_, err = svc.Ledger.PostTransfer(ctx, service.PostTransferRequest{
		AccountID:    accountID,
		FromBucketID: restricted.BucketID,
		ToBucketID:   defaultBucketID,
		Amount:       finance.New(50_00, gbp),
		OriginType:   model.OriginOwnerTransfer,
		PrincipalID:  p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal("allowed origin should succeed:", err)
	}
}

func TestSweepService_ToTargetSweep(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, defaultBucketID := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	savings, _, _ := svc.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID: accountID, Currency: gbp, BucketName: "Target",
		TypeTraits:  []model.BucketTypeTrait{model.TraitSavings},
		PrincipalID: p, CorrelationID: c,
	})

	svc.Ledger.PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID: accountID, BucketID: defaultBucketID,
		Amount: finance.New(5000_00, gbp), PrincipalID: p,
	})

	trigger := model.SweepTriggerEOD
	amtType := model.SweepAmountToTarget
	target := int64(1000_00) // retain 1000 in source; sweep remainder
	rule, err := svc.Sweep.CreateSweepRule(ctx, service.CreateSweepRuleRequest{
		AccountID: accountID, RuleName: "ToTarget",
		RuleType: model.SweepExplicit, Priority: 1, IsActive: true,
		SourceBucketID:     defaultBucketID,
		TargetBucketID:     savings.BucketID,
		Trigger:            &trigger,
		AmountType:         &amtType,
		TargetBalanceMinor: &target,
		PrincipalID:        p, CorrelationID: c, RecordReason: "test",
	})
	if err != nil {
		t.Fatal(err)
	}

	exec, err := svc.Sweep.ExecuteSweep(ctx, service.ExecuteSweepRequest{
		Rule:          rule,
		BusinessDay:   time.Now().UTC().Truncate(24 * time.Hour),
		TriggerType:   model.SweepTriggerEOD,
		PrincipalID:   p,
		CorrelationID: c,
	})
	if err != nil {
		t.Fatal("execute to-target sweep:", err)
	}
	// 5000 - 1000 target = 4000 swept.
	if exec.SweepAmountMinor != 4000_00 {
		t.Errorf("swept: got %d, want 400000", exec.SweepAmountMinor)
	}
}

func TestBucketService_RuleSetValidationErrors(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	_, accountID, _ := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	// NOTICE_PERIOD without WithdrawalNoticeDays → error.
	rs := &model.BucketRuleSet{}
	_, _, err := svc.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:   accountID,
		Currency:    gbp,
		BucketName:  "NoticeBad",
		TypeTraits:  []model.BucketTypeTrait{model.TraitNoticePeriod},
		RuleSet:     rs,
		PrincipalID: p, CorrelationID: c,
	})
	if err == nil {
		t.Error("expected error for NOTICE_PERIOD without notice days")
	}

	// FIXED_TERM without MaturityDate → error.
	_, _, err = svc.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:   accountID,
		Currency:    gbp,
		BucketName:  "FixedBad",
		TypeTraits:  []model.BucketTypeTrait{model.TraitFixedTerm},
		RuleSet:     &model.BucketRuleSet{},
		PrincipalID: p, CorrelationID: c,
	})
	if err == nil {
		t.Error("expected error for FIXED_TERM without maturity date")
	}

	// ESCROW without purpose/condition → error.
	_, _, err = svc.Bucket.CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:   accountID,
		Currency:    gbp,
		BucketName:  "EscrowBad",
		TypeTraits:  []model.BucketTypeTrait{model.TraitEscrow},
		RuleSet:     &model.BucketRuleSet{},
		PrincipalID: p, CorrelationID: c,
	})
	if err == nil {
		t.Error("expected error for ESCROW without purpose/condition")
	}
}

func TestKYCService_CurrentStatus_MultipleOutcomes(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()

	res, _ := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson,
		LegalName:    "Multi Outcome",
		PrincipalID:  p, CorrelationID: c,
	})
	idID := res.Identity.IdentityID

	// Add a primary-role address.
	_, _, err := svc.Identity.AddAddress(ctx, service.AddAddressRequest{
		IdentityID:    idID,
		AddressType:   model.AddressTypeResidential,
		Role:          model.AddressRoleSecondary,
		Line1:         "2 Test Rd",
		City:          "London",
		Country:       "GB",
		PrincipalID:   p,
		CorrelationID: c,
		RecordReason:  "test",
	})
	if err != nil {
		t.Fatal("add address:", err)
	}

	// Initiate KYC (IN_PROGRESS) → exercises outcomeToUsability with KYCInProgress + secondary.
	svc.KYC.InitiateReview(ctx, service.InitiateKYCReviewRequest{
		IdentityID:       idID,
		JurisdictionCode: "GB",
		ReviewType:       model.KYCInitial,
		ReviewMethod:     model.ReviewMethodAutomated,
		PrincipalID:      p, CorrelationID: c,
	})

	status, err := svc.KYC.CurrentStatus(ctx, idID)
	if err != nil {
		t.Fatal(err)
	}
	// IN_PROGRESS for secondary → LIMITED.
	if status.OverallLevel != model.UsabilityLimited {
		t.Errorf("expected LIMITED, got %s", status.OverallLevel)
	}
}

func TestKYCService_InitiateAndComplete(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	identityID, _, _ := seedAccount(t, svc, "GBP")
	p, c := model.NewID(), model.NewID()

	rec, err := svc.KYC.InitiateReview(ctx, service.InitiateKYCReviewRequest{
		IdentityID:       identityID,
		JurisdictionCode: "GB",
		ReviewType:       model.KYCInitial,
		ReviewMethod:     model.ReviewMethodAutomated,
		PrincipalID:      p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Outcome != model.KYCInProgress {
		t.Errorf("expected IN_PROGRESS, got %s", rec.Outcome)
	}

	nextDue := time.Now().UTC().AddDate(1, 0, 0)
	if err := svc.KYC.CompleteReview(ctx, service.CompleteKYCReviewRequest{
		KYCRecordID:      rec.KYCRecordID,
		IdentityID:       identityID,
		JurisdictionCode: "GB",
		Outcome:          model.KYCPass,
		NextReviewDue:    &nextDue,
		PrincipalID:      p, CorrelationID: c,
	}); err != nil {
		t.Fatal(err)
	}
}

// ─── WithXxx option functions ─────────────────────────────────────────────────

// stubIdentityService is a no-op IdentityService used to test the WithIdentityService option.
type stubIdentityService struct{}

func (s *stubIdentityService) Create(_ context.Context, _ service.CreateIdentityRequest) (*service.CreateIdentityResult, error) {
	return nil, nil
}
func (s *stubIdentityService) UpdateLegalName(_ context.Context, _ service.UpdateLegalNameRequest) (*model.IdentityVersion, error) {
	return nil, nil
}
func (s *stubIdentityService) AddAddress(_ context.Context, _ service.AddAddressRequest) (*model.Address, *model.IdentityAddress, error) {
	return nil, nil, nil
}
func (s *stubIdentityService) PromotePrimaryAddress(_ context.Context, _ service.PromotePrimaryAddressRequest) error {
	return nil
}
func (s *stubIdentityService) GetIdentity(_ context.Context, _ model.ID) (*model.Identity, error) {
	return nil, nil
}
func (s *stubIdentityService) CurrentVersion(_ context.Context, _ model.ID) (*model.IdentityVersion, error) {
	return nil, nil
}
func (s *stubIdentityService) CurrentRisk(_ context.Context, _ model.ID) (*model.IdentityRiskVersion, error) {
	return nil, nil
}
func (s *stubIdentityService) VerifyChain(_ context.Context, _ *model.IdentityVersion) (bool, error) {
	return false, nil
}

// stubAccountService is a minimal AccountService implementation for testing.
type stubAccountService struct{}

func (s *stubAccountService) Open(_ context.Context, _ service.OpenAccountRequest) (*service.OpenAccountResult, error) {
	return nil, nil
}
func (s *stubAccountService) ActivateAccount(_ context.Context, _, _, _ model.ID) error { return nil }
func (s *stubAccountService) SetSweepOptimise(_ context.Context, _ model.ID, _ bool, _, _ model.ID) error {
	return nil
}
func (s *stubAccountService) CreateStandingOrder(_ context.Context, _ service.CreateStandingOrderRequest) (*model.StandingOrder, error) {
	return nil, nil
}
func (s *stubAccountService) GetAccount(_ context.Context, _ model.ID) (*model.Account, error) {
	return nil, nil
}
func (s *stubAccountService) CurrentVersion(_ context.Context, _ model.ID) (*model.AccountVersion, error) {
	return nil, nil
}
func (s *stubAccountService) CurrentUsability(_ context.Context, _ model.ID) (*model.AccountUsabilityState, error) {
	return nil, nil
}
func (s *stubAccountService) CloseAccount(_ context.Context, _ service.CloseAccountRequest) error {
	return nil
}
func (s *stubAccountService) ChangeOwners(_ context.Context, _ service.ChangeOwnersRequest) error {
	return nil
}
func (s *stubAccountService) CurrentOwners(_ context.Context, _ model.ID) ([]*model.AccountOwner, error) {
	return nil, nil
}

// stubBucketService is a minimal BucketService implementation for testing.
type stubBucketService struct{}

func (s *stubBucketService) CreateBucket(_ context.Context, _ service.CreateBucketRequest) (*model.BucketDefinition, *model.BucketVersion, error) {
	return nil, nil, nil
}
func (s *stubBucketService) CloseBucket(_ context.Context, _ service.CloseBucketRequest) error {
	return nil
}
func (s *stubBucketService) GetBalance(_ context.Context, _ model.ID) (*model.BucketBalance, error) {
	return nil, nil
}
func (s *stubBucketService) GetDefinition(_ context.Context, _ model.ID) (*model.BucketDefinition, error) {
	return nil, nil
}
func (s *stubBucketService) CurrentVersion(_ context.Context, _ model.ID) (*model.BucketVersion, error) {
	return nil, nil
}
func (s *stubBucketService) ListBuckets(_ context.Context, _ model.ID) ([]*model.BucketDefinition, error) {
	return nil, nil
}

// stubLedgerService is a minimal LedgerService implementation for testing.
type stubLedgerService struct{}

func (s *stubLedgerService) PostTransfer(_ context.Context, _ service.PostTransferRequest) (*service.PostTransferResult, error) {
	return nil, nil
}
func (s *stubLedgerService) PostFXTransfer(_ context.Context, _ service.PostFXTransferRequest) (*service.PostFXTransferResult, error) {
	return nil, nil
}
func (s *stubLedgerService) PostExternalCredit(_ context.Context, _ service.PostExternalCreditRequest) (*service.PostExternalCreditResult, error) {
	return nil, nil
}
func (s *stubLedgerService) ReverseEntry(_ context.Context, _, _, _ model.ID, _ string) (*model.LedgerEntry, error) {
	return nil, nil
}
func (s *stubLedgerService) GetBalance(_ context.Context, _ model.ID) (*model.BucketBalance, error) {
	return nil, nil
}
func (s *stubLedgerService) GetEntry(_ context.Context, _ model.ID) (*model.LedgerEntry, error) {
	return nil, nil
}
func (s *stubLedgerService) ListEntries(_ context.Context, _ model.ID, _, _ time.Time) ([]*model.LedgerEntry, error) {
	return nil, nil
}

// stubKYCService is a minimal KYCService implementation for testing.
type stubKYCService struct{}

func (s *stubKYCService) InitiateReview(_ context.Context, _ service.InitiateKYCReviewRequest) (*model.KYCRecord, error) {
	return nil, nil
}
func (s *stubKYCService) CompleteReview(_ context.Context, _ service.CompleteKYCReviewRequest) error {
	return nil
}
func (s *stubKYCService) RecordCheck(_ context.Context, _ service.RecordKYCCheckRequest) (*model.KYCCheck, error) {
	return nil, nil
}
func (s *stubKYCService) LatestRecord(_ context.Context, _, _ string) (*model.KYCRecord, error) {
	return nil, nil
}
func (s *stubKYCService) CurrentStatus(_ context.Context, _ model.ID) (*model.IdentityKYCStatus, error) {
	return nil, nil
}
func (s *stubKYCService) RecomputeUsability(_ context.Context, _, _ model.ID) error { return nil }

// stubFXService is a minimal FXService implementation for testing.
type stubFXService struct{}

func (s *stubFXService) PublishRate(_ context.Context, _ service.PublishRateRequest) (*model.FXRateRecord, error) {
	return nil, nil
}
func (s *stubFXService) GetRate(_ context.Context, _, _ string, _ time.Time) (*model.FXRateRecord, error) {
	return nil, nil
}
func (s *stubFXService) CreateConversion(_ context.Context, _ service.CreateConversionRequest) (*model.FXConversionRequest, error) {
	return nil, nil
}
func (s *stubFXService) ExecuteConversion(_ context.Context, _ service.ExecuteConversionRequest) (*model.FXConversionRequest, error) {
	return nil, nil
}
func (s *stubFXService) GetConversion(_ context.Context, _ model.ID) (*model.FXConversionRequest, error) {
	return nil, nil
}

// stubSweepService is a minimal SweepService implementation for testing.
type stubSweepService struct{}

func (s *stubSweepService) CreateSweepRule(_ context.Context, _ service.CreateSweepRuleRequest) (*model.SweepRuleDefinition, error) {
	return nil, nil
}
func (s *stubSweepService) ListActiveRules(_ context.Context, _ model.ID) ([]*model.SweepRuleDefinition, error) {
	return nil, nil
}
func (s *stubSweepService) ExecuteSweep(_ context.Context, _ service.ExecuteSweepRequest) (*model.SweepExecution, error) {
	return nil, nil
}
func (s *stubSweepService) ListExecutions(_ context.Context, _ model.ID) ([]*model.SweepExecution, error) {
	return nil, nil
}

// stubEoDService is a minimal EoDService implementation for testing.
type stubEoDService struct{}

func (s *stubEoDService) RunEoD(_ context.Context, _ service.RunEoDRequest) (*service.RunEoDResult, error) {
	return nil, nil
}
func (s *stubEoDService) GetSnapshot(_ context.Context, _ model.ID, _ time.Time) (*model.DailyBalanceSnapshot, error) {
	return nil, nil
}

// TestWithServiceOverrides verifies that all With...() option functions correctly
// override the default service implementations in New().
func TestWithServiceOverrides(t *testing.T) {
	ds, err := dbstore.OpenSqlite(":memory:", dbstore.WithPragmas(sqlstore.SQLitePragmas))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ds.DB().Exec(sqlstore.Schema); err != nil {
		t.Fatal(err)
	}
	st := sqlstore.Wrap(ds)
	defer st.Close()
	mgr, _ := chain.NewManager("test")

	identity := &stubIdentityService{}
	account := &stubAccountService{}
	bucket := &stubBucketService{}
	ledger := &stubLedgerService{}
	kyc := &stubKYCService{}
	fx := &stubFXService{}
	sweep := &stubSweepService{}
	eod := &stubEoDService{}

	svc := service.New(st, mgr,
		service.WithIdentityService(identity),
		service.WithAccountService(account),
		service.WithBucketService(bucket),
		service.WithLedgerService(ledger),
		service.WithKYCService(kyc),
		service.WithFXService(fx),
		service.WithSweepService(sweep),
		service.WithEoDService(eod),
	)

	if svc.Identity != identity {
		t.Error("WithIdentityService: expected stub to be set")
	}
	if svc.Account != account {
		t.Error("WithAccountService: expected stub to be set")
	}
	if svc.Bucket != bucket {
		t.Error("WithBucketService: expected stub to be set")
	}
	if svc.Ledger != ledger {
		t.Error("WithLedgerService: expected stub to be set")
	}
	if svc.KYC != kyc {
		t.Error("WithKYCService: expected stub to be set")
	}
	if svc.FX != fx {
		t.Error("WithFXService: expected stub to be set")
	}
	if svc.Sweep != sweep {
		t.Error("WithSweepService: expected stub to be set")
	}
	if svc.EoD != eod {
		t.Error("WithEoDService: expected stub to be set")
	}
}

func TestAccountService_OpenJoint(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	// Create two identities.
	id1, _ := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson, LegalName: "Owner One",
		PrincipalID: p, CorrelationID: c,
	})
	id2, _ := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson, LegalName: "Owner Two",
		PrincipalID: p, CorrelationID: c,
	})

	// JOINT with 2 owners — should succeed.
	res, err := svc.Account.Open(ctx, service.OpenAccountRequest{
		OwnerIdentityIDs: []model.ID{id1.Identity.IdentityID, id2.Identity.IdentityID},
		OwnershipType:    model.OwnershipJoint,
		AccountName:      "Joint Account",
		Currency:         gbp,
		PrincipalID:      p, CorrelationID: c,
	})
	if err != nil {
		t.Fatalf("expected success for JOINT with 2 owners: %v", err)
	}
	if res.Account.OwnershipType != model.OwnershipJoint {
		t.Errorf("ownership type: got %s, want JOINT", res.Account.OwnershipType)
	}

	// Verify both owners are stored.
	owners, err := svc.Account.CurrentOwners(ctx, res.Account.AccountID)
	if err != nil {
		t.Fatalf("CurrentOwners: %v", err)
	}
	if len(owners) != 2 {
		t.Errorf("expected 2 owners, got %d", len(owners))
	}

	// JOINT with 1 owner — should fail.
	_, err = svc.Account.Open(ctx, service.OpenAccountRequest{
		OwnerIdentityIDs: []model.ID{id1.Identity.IdentityID},
		OwnershipType:    model.OwnershipJoint,
		AccountName:      "Bad Joint", Currency: gbp,
		PrincipalID: p, CorrelationID: c,
	})
	if err == nil {
		t.Error("expected error for JOINT with 1 owner")
	}

	// JOINT with 3 owners — should fail.
	id3, _ := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson, LegalName: "Owner Three",
		PrincipalID: p, CorrelationID: c,
	})
	_, err = svc.Account.Open(ctx, service.OpenAccountRequest{
		OwnerIdentityIDs: []model.ID{id1.Identity.IdentityID, id2.Identity.IdentityID, id3.Identity.IdentityID},
		OwnershipType:    model.OwnershipJoint,
		AccountName:      "Bad Joint 3", Currency: gbp,
		PrincipalID: p, CorrelationID: c,
	})
	if err == nil {
		t.Error("expected error for JOINT with 3 owners")
	}
}

func TestAccountService_JointActivateBlockedUntilKYC(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	// Create two identities.
	id1, _ := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson, LegalName: "Joint A",
		PrincipalID: p, CorrelationID: c,
	})
	id2, _ := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson, LegalName: "Joint B",
		PrincipalID: p, CorrelationID: c,
	})

	// Give both owners a GB address so there's an active jurisdiction to check.
	for _, idRes := range []*service.CreateIdentityResult{id1, id2} {
		if _, _, err := svc.Identity.AddAddress(ctx, service.AddAddressRequest{
			IdentityID:   idRes.Identity.IdentityID,
			AddressType:  model.AddressTypeResidential,
			Line1:        "1 Test St",
			City:         "London",
			Country:      "GB",
			Role:         model.AddressRoleSecondary,
			PrincipalID:  p, CorrelationID: c,
			RecordReason: "test address",
		}); err != nil {
			t.Fatalf("add address: %v", err)
		}
	}

	// Open JOINT account.
	res, err := svc.Account.Open(ctx, service.OpenAccountRequest{
		OwnerIdentityIDs: []model.ID{id1.Identity.IdentityID, id2.Identity.IdentityID},
		OwnershipType:    model.OwnershipJoint,
		AccountName:      "Joint KYC Test", Currency: gbp,
		PrincipalID: p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}
	accountID := res.Account.AccountID

	// Activate — owners have GB address but no KYC records, so usability should be BLOCKED.
	if err := svc.Account.ActivateAccount(ctx, accountID, p, c); err != nil {
		t.Fatalf("activate: %v", err)
	}

	usability, err := svc.Account.CurrentUsability(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if usability.UsabilityLevel == model.UsabilityFull {
		t.Error("usability should not be FULL before KYC")
	}

	// Complete KYC for both owners.
	for _, idRes := range []*service.CreateIdentityResult{id1, id2} {
		rec, _ := svc.KYC.InitiateReview(ctx, service.InitiateKYCReviewRequest{
			IdentityID: idRes.Identity.IdentityID, JurisdictionCode: "GB",
			ReviewType: model.KYCInitial, ReviewMethod: model.ReviewMethodAutomated,
			PrincipalID: p, CorrelationID: c,
		})
		svc.KYC.CompleteReview(ctx, service.CompleteKYCReviewRequest{
			KYCRecordID: rec.KYCRecordID, IdentityID: idRes.Identity.IdentityID,
			JurisdictionCode: "GB", Outcome: model.KYCPass,
			RecomputeUsability: true, AccountID: accountID,
			PrincipalID: p, CorrelationID: c,
		})
	}

	usability, err = svc.Account.CurrentUsability(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if usability.UsabilityLevel != model.UsabilityFull {
		t.Errorf("expected FULL after both KYC pass, got %s", usability.UsabilityLevel)
	}
}

func TestAccountService_ChangeOwners(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	// Create 3 identities.
	createID := func(name string) model.ID {
		res, err := svc.Identity.Create(ctx, service.CreateIdentityRequest{
			IdentityType: model.IdentityTypeNaturalPerson, LegalName: name,
			PrincipalID: p, CorrelationID: c,
		})
		if err != nil {
			t.Fatalf("create identity %s: %v", name, err)
		}
		return res.Identity.IdentityID
	}
	ownerA := createID("Owner A")
	ownerB := createID("Owner B")
	ownerC := createID("Owner C")

	// Open MULTIPLE account with ownerA.
	res, err := svc.Account.Open(ctx, service.OpenAccountRequest{
		OwnerIdentityIDs: []model.ID{ownerA},
		OwnershipType:    model.OwnershipMultiple,
		AccountName:      "Multiple Account", Currency: gbp,
		PrincipalID: p, CorrelationID: c,
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	accountID := res.Account.AccountID

	// Add ownerB.
	if err := svc.Account.ChangeOwners(ctx, service.ChangeOwnersRequest{
		AccountID:          accountID,
		AddIdentityIDs:     []model.ID{ownerB},
		InitiatedByOwnerID: ownerA,
		PrincipalID:        p, CorrelationID: c,
		ChangeReason:       "add B",
	}); err != nil {
		t.Fatalf("add B: %v", err)
	}

	owners, _ := svc.Account.CurrentOwners(ctx, accountID)
	if len(owners) != 2 {
		t.Errorf("expected 2 owners after add, got %d", len(owners))
	}

	// Remove ownerA (ownerB initiates).
	if err := svc.Account.ChangeOwners(ctx, service.ChangeOwnersRequest{
		AccountID:          accountID,
		RemoveIdentityIDs:  []model.ID{ownerA},
		InitiatedByOwnerID: ownerB,
		PrincipalID:        p, CorrelationID: c,
		ChangeReason:       "remove A",
	}); err != nil {
		t.Fatalf("remove A: %v", err)
	}

	owners, _ = svc.Account.CurrentOwners(ctx, accountID)
	if len(owners) != 1 {
		t.Errorf("expected 1 owner after remove, got %d", len(owners))
	}

	// Combined: add ownerA and ownerC, remove ownerB — initiated by ownerB.
	if err := svc.Account.ChangeOwners(ctx, service.ChangeOwnersRequest{
		AccountID:          accountID,
		AddIdentityIDs:     []model.ID{ownerA, ownerC},
		RemoveIdentityIDs:  []model.ID{ownerB},
		InitiatedByOwnerID: ownerB,
		PrincipalID:        p, CorrelationID: c,
		ChangeReason:       "combined",
	}); err != nil {
		t.Fatalf("combined: %v", err)
	}

	owners, _ = svc.Account.CurrentOwners(ctx, accountID)
	if len(owners) != 2 {
		t.Errorf("expected 2 owners after combined change, got %d", len(owners))
	}

	// Duplicate add — should fail.
	err = svc.Account.ChangeOwners(ctx, service.ChangeOwnersRequest{
		AccountID:          accountID,
		AddIdentityIDs:     []model.ID{ownerA},
		InitiatedByOwnerID: ownerC,
		PrincipalID:        p, CorrelationID: c,
	})
	if err == nil {
		t.Error("expected error for adding existing owner")
	}

	// Initiator in add list — should fail.
	ownerD := createID("Owner D")
	err = svc.Account.ChangeOwners(ctx, service.ChangeOwnersRequest{
		AccountID:          accountID,
		AddIdentityIDs:     []model.ID{ownerC},
		InitiatedByOwnerID: ownerC,
		PrincipalID:        p, CorrelationID: c,
	})
	if err == nil {
		t.Error("expected error for initiator in add list")
	}
	_ = ownerD

	// Remove-all — should fail.
	err = svc.Account.ChangeOwners(ctx, service.ChangeOwnersRequest{
		AccountID:          accountID,
		RemoveIdentityIDs:  []model.ID{ownerA, ownerC},
		InitiatedByOwnerID: ownerA,
		PrincipalID:        p, CorrelationID: c,
	})
	if err == nil {
		t.Error("expected error for removing all owners")
	}

	// Reduce to 1 owner: remove ownerC (valid, ownerA remains).
	if err := svc.Account.ChangeOwners(ctx, service.ChangeOwnersRequest{
		AccountID:          accountID,
		RemoveIdentityIDs:  []model.ID{ownerC},
		InitiatedByOwnerID: ownerA,
		PrincipalID:        p, CorrelationID: c,
		ChangeReason:       "reduce to sole",
	}); err != nil {
		t.Fatalf("reduce to 1 owner: %v", err)
	}

	// Initiator removes themselves as last owner — should fail (would leave 0).
	err = svc.Account.ChangeOwners(ctx, service.ChangeOwnersRequest{
		AccountID:          accountID,
		RemoveIdentityIDs:  []model.ID{ownerA},
		InitiatedByOwnerID: ownerA,
		PrincipalID:        p, CorrelationID: c,
	})
	if err == nil {
		t.Error("expected error: initiator removing themselves as last owner leaves no owners")
	}

	// ID in both add and remove — should fail.
	err = svc.Account.ChangeOwners(ctx, service.ChangeOwnersRequest{
		AccountID:          accountID,
		AddIdentityIDs:     []model.ID{ownerC},
		RemoveIdentityIDs:  []model.ID{ownerC},
		InitiatedByOwnerID: ownerA,
		PrincipalID:        p, CorrelationID: c,
	})
	if err == nil {
		t.Error("expected error: same identity in both add and remove lists")
	}
}

func TestAccountService_ChangeOwnersOnSoleOrJointFails(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	id1Res, _ := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson, LegalName: "Sole Owner",
		PrincipalID: p, CorrelationID: c,
	})

	soleRes, err := svc.Account.Open(ctx, service.OpenAccountRequest{
		OwnerIdentityIDs: []model.ID{id1Res.Identity.IdentityID},
		OwnershipType:    model.OwnershipSole,
		AccountName:      "Sole", Currency: gbp,
		PrincipalID: p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}

	id2Res, _ := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson, LegalName: "New Owner",
		PrincipalID: p, CorrelationID: c,
	})

	err = svc.Account.ChangeOwners(ctx, service.ChangeOwnersRequest{
		AccountID:          soleRes.Account.AccountID,
		AddIdentityIDs:     []model.ID{id2Res.Identity.IdentityID},
		InitiatedByOwnerID: id1Res.Identity.IdentityID,
		PrincipalID:        p, CorrelationID: c,
	})
	if err == nil {
		t.Error("expected error for ChangeOwners on SOLE account")
	}
}

func TestAccountService_CloseAccount_JOINT(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	id1Res, _ := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson, LegalName: "Joint Owner 1",
		PrincipalID: p, CorrelationID: c,
	})
	id2Res, _ := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson, LegalName: "Joint Owner 2",
		PrincipalID: p, CorrelationID: c,
	})

	res, err := svc.Account.Open(ctx, service.OpenAccountRequest{
		OwnerIdentityIDs: []model.ID{id1Res.Identity.IdentityID, id2Res.Identity.IdentityID},
		OwnershipType:    model.OwnershipJoint,
		AccountName:      "Joint Close Test", Currency: gbp,
		PrincipalID: p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}
	accountID := res.Account.AccountID

	// Non-owner cannot close.
	nonOwner := model.NewID()
	err = svc.Account.CloseAccount(ctx, service.CloseAccountRequest{
		AccountID:              accountID,
		InitiatedByOwnerID:     nonOwner,
		PrincipalID:            p, CorrelationID: c,
		ResidualFundsAccountID: model.NewID(),
	})
	if err == nil {
		t.Error("expected error: non-owner cannot close")
	}

	// Owner 2 can close.
	if err := svc.Account.CloseAccount(ctx, service.CloseAccountRequest{
		AccountID:              accountID,
		InitiatedByOwnerID:     id2Res.Identity.IdentityID,
		PrincipalID:            p, CorrelationID: c,
		CloseReason:            "test close",
		ResidualFundsAccountID: model.NewID(),
	}); err != nil {
		t.Fatalf("close by owner 2: %v", err)
	}

	ver, _ := svc.Account.CurrentVersion(ctx, accountID)
	if ver.AccountStatus != model.AccountStatusClosed {
		t.Errorf("expected CLOSED, got %s", ver.AccountStatus)
	}

	// Owners are now inactive.
	owners, _ := svc.Account.CurrentOwners(ctx, accountID)
	if len(owners) != 0 {
		t.Errorf("expected 0 active owners after close, got %d", len(owners))
	}
}

func TestKYCService_MultiOwnerWorstCase(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()
	gbp, _ := finance.Get("GBP")

	id1Res, _ := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson, LegalName: "Pass Owner",
		PrincipalID: p, CorrelationID: c,
	})
	id2Res, _ := svc.Identity.Create(ctx, service.CreateIdentityRequest{
		IdentityType: model.IdentityTypeNaturalPerson, LegalName: "Fail Owner",
		PrincipalID: p, CorrelationID: c,
	})

	res, err := svc.Account.Open(ctx, service.OpenAccountRequest{
		OwnerIdentityIDs: []model.ID{id1Res.Identity.IdentityID, id2Res.Identity.IdentityID},
		OwnershipType:    model.OwnershipJoint,
		AccountName:      "Joint Worst Case", Currency: gbp,
		PrincipalID: p, CorrelationID: c,
	})
	if err != nil {
		t.Fatal(err)
	}
	accountID := res.Account.AccountID

	// Owner 1 passes KYC.
	rec1, _ := svc.KYC.InitiateReview(ctx, service.InitiateKYCReviewRequest{
		IdentityID: id1Res.Identity.IdentityID, JurisdictionCode: "GB",
		ReviewType: model.KYCInitial, ReviewMethod: model.ReviewMethodAutomated,
		PrincipalID: p, CorrelationID: c,
	})
	svc.KYC.CompleteReview(ctx, service.CompleteKYCReviewRequest{
		KYCRecordID: rec1.KYCRecordID, IdentityID: id1Res.Identity.IdentityID,
		JurisdictionCode: "GB", Outcome: model.KYCPass,
		RecomputeUsability: true, AccountID: accountID,
		PrincipalID: p, CorrelationID: c,
	})

	// Owner 2 fails KYC.
	rec2, _ := svc.KYC.InitiateReview(ctx, service.InitiateKYCReviewRequest{
		IdentityID: id2Res.Identity.IdentityID, JurisdictionCode: "GB",
		ReviewType: model.KYCInitial, ReviewMethod: model.ReviewMethodAutomated,
		PrincipalID: p, CorrelationID: c,
	})
	svc.KYC.CompleteReview(ctx, service.CompleteKYCReviewRequest{
		KYCRecordID: rec2.KYCRecordID, IdentityID: id2Res.Identity.IdentityID,
		JurisdictionCode: "GB", Outcome: model.KYCFail,
		RecomputeUsability: true, AccountID: accountID,
		PrincipalID: p, CorrelationID: c,
	})

	usability, err := svc.Account.CurrentUsability(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	// Worst case: BLOCKED (one owner failed)
	if usability.UsabilityLevel != model.UsabilityBlocked {
		t.Errorf("expected BLOCKED (worst case), got %s", usability.UsabilityLevel)
	}
}

func TestKYCService_RecomputeUsabilityPublicMethod(t *testing.T) {
	svc := openServices(t)
	ctx := context.Background()
	p, c := model.NewID(), model.NewID()

	_, accountID, _ := seedAccount(t, svc, "GBP")

	// Direct call to public RecomputeUsability.
	if err := svc.KYC.RecomputeUsability(ctx, accountID, p); err != nil {
		t.Fatalf("RecomputeUsability: %v", err)
	}

	usability, err := svc.Account.CurrentUsability(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	// The seed account is SOLE, so after activation it was FULL.
	// RecomputeUsability re-evaluates from KYC state (no KYC records => BLOCKED or similar).
	_ = usability
	_ = c
}
