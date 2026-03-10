package sqlstore_test

import (
	"context"
	"testing"
	"time"

	"gitlab.com/possumco/dbstore"
	"gitlab.com/possumco/finance"

	"gitlab.com/possumco/corebanking/model"
	"gitlab.com/possumco/corebanking/store/sqlstore"
)

// testGBP is a test helper that returns the GBP currency.
func testGBP(t *testing.T) finance.Currency {
	t.Helper()
	gbp, err := finance.Get("GBP")
	if err != nil {
		t.Fatal("unknown currency: GBP")
	}
	return gbp
}

func openStore(t *testing.T) *sqlstore.Store {
	t.Helper()
	ds, err := dbstore.OpenSqlite(":memory:", dbstore.WithPragmas(sqlstore.SQLitePragmas))
	if err != nil {
		t.Fatalf("open dbstore: %v", err)
	}
	if _, err := ds.DB().Exec(sqlstore.Schema); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	s := sqlstore.Wrap(ds)
	t.Cleanup(func() { s.Close() })
	return s
}

func TestOpen_InMemory(t *testing.T) {
	s := openStore(t)
	if s == nil {
		t.Fatal("expected non-nil store")
	}
}

func TestInsertAndGetIdentity(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()

	id := &model.Identity{
		IdentityID:   model.NewID(),
		IdentityType: model.IdentityTypeNaturalPerson,
		CreatedAt:    now,
		CreatedBy:    p,
	}
	if err := s.InsertIdentity(ctx, id); err != nil {
		t.Fatalf("InsertIdentity: %v", err)
	}

	got, err := s.GetIdentity(ctx, id.IdentityID)
	if err != nil {
		t.Fatalf("GetIdentity: %v", err)
	}
	if got.IdentityID != id.IdentityID {
		t.Errorf("IdentityID: got %q, want %q", got.IdentityID, id.IdentityID)
	}
}

func TestInsertAndCurrentIdentityVersion(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()

	idID := model.NewID()
	id := &model.Identity{IdentityID: idID, IdentityType: model.IdentityTypeNaturalPerson, CreatedAt: now, CreatedBy: p}
	s.InsertIdentity(ctx, id)

	ver := &model.IdentityVersion{
		VersionID:  model.NewID(),
		IdentityID: idID,
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom: now, StFrom: now,
			RecordedBy: p, RecordReason: "test",
		},
		LegalName:  "Test User",
		ChainToken: "token",
	}
	if err := s.InsertIdentityVersion(ctx, ver); err != nil {
		t.Fatalf("InsertIdentityVersion: %v", err)
	}

	got, err := s.CurrentIdentityVersion(ctx, idID)
	if err != nil {
		t.Fatalf("CurrentIdentityVersion: %v", err)
	}
	if got.LegalName != "Test User" {
		t.Errorf("LegalName: got %q, want %q", got.LegalName, "Test User")
	}
}

func TestInsertAndGetAccount(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()

	// Insert identity first (FK).
	idID := model.NewID()
	s.InsertIdentity(ctx, &model.Identity{IdentityID: idID, IdentityType: model.IdentityTypeNaturalPerson, CreatedAt: now, CreatedBy: p})

	bucketID := model.NewID()
	accountID := model.NewID()

	acct := &model.Account{
		AccountID:       accountID,
		OwnershipType:   model.OwnershipSole,
		DefaultBucketID: bucketID,
		OpenedAt:        now,
		CreatedAt:       now,
		CreatedBy:       p,
	}
	av := &model.AccountVersion{
		VersionID: model.NewID(),
		AccountID: accountID,
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom: now, StFrom: now,
			RecordedBy: p, RecordReason: "test",
		},
		AccountName:   "Test",
		AccountStatus: model.AccountStatusPending,
		ProductCode:   "STD",
		ChainToken:    "tok",
	}
	def := &model.BucketDefinition{
		BucketID: bucketID, AccountID: accountID,
		Currency: "GBP", IsDefault: true,
		OpenedAt: now, CreatedAt: now, CreatedBy: p,
	}
	bv := &model.BucketVersion{
		VersionID: model.NewID(), BucketID: bucketID,
		BiTemporalRecord: model.BiTemporalRecord{VtFrom: now, StFrom: now, RecordedBy: p},
		BucketName: "Default", BucketStatus: model.BucketStatusActive,
		TypeTraits: []model.BucketTypeTrait{model.TraitTransactional},
		RuleSetID:  model.NewID(), ChainToken: "tok",
	}
	gbp := testGBP(t)
	bal := &model.BucketBalance{
		BalanceID:        model.NewID(), BucketID: bucketID, AccountID: accountID,
		StFrom:           now,
		CurrentBalance:   finance.New(0, gbp),
		AvailableBalance: finance.New(0, gbp),
		ReservedAmount:   finance.New(0, gbp),
		AccruedInterest:  finance.New(0, gbp),
		AccruedFees:      finance.New(0, gbp),
	}

	if err := s.InsertBucketRuleSet(ctx, &model.BucketRuleSet{RuleSetID: bv.RuleSetID, CreatedAt: now, CreatedBy: p}); err != nil {
		t.Fatal(err)
	}
	owners := []*model.AccountOwner{{
		OwnerRecordID: model.NewID(),
		AccountID:     accountID,
		IdentityID:    idID,
		StFrom:        now,
		AddedBy:       p,
		AddReason:     "test",
	}}
	if err := s.InsertAccountWithDefaultBucket(ctx, acct, av, owners, def, bv, bal); err != nil {
		t.Fatalf("InsertAccountWithDefaultBucket: %v", err)
	}

	got, err := s.GetAccount(ctx, accountID)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if got.AccountID != accountID {
		t.Errorf("AccountID: got %q, want %q", got.AccountID, accountID)
	}

	ver, err := s.CurrentAccountVersion(ctx, accountID)
	if err != nil {
		t.Fatalf("CurrentAccountVersion: %v", err)
	}
	if ver.AccountName != "Test" {
		t.Errorf("AccountName: got %q, want %q", ver.AccountName, "Test")
	}
}

func TestActiveStandingOrders_Empty(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()

	orders, err := s.ActiveStandingOrders(ctx, model.NewID())
	if err != nil {
		t.Fatal(err)
	}
	if len(orders) != 0 {
		t.Errorf("expected 0 orders, got %d", len(orders))
	}
}

func TestActiveDirectDebitMandates_Empty(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()

	mandates, err := s.ActiveDirectDebitMandates(ctx, model.NewID())
	if err != nil {
		t.Fatal(err)
	}
	if len(mandates) != 0 {
		t.Errorf("expected 0 mandates, got %d", len(mandates))
	}
}

func TestActiveSweepRules_Empty(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()

	// Non-existent account should return empty (no FK required for query).
	rules, err := s.ActiveSweepRules(ctx, model.NewID())
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 0 {
		t.Errorf("expected 0 rules, got %d", len(rules))
	}
}

func TestInsertAndGetFXRate(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	rate := &model.FXRateRecord{
		RateID:        model.NewID(),
		BaseCurrency:  "GBP",
		QuoteCurrency: "USD",
		MidRate:       1.25,
		BuyRate:       1.24,
		SellRate:      1.26,
		Source:        model.FXProcessInternal,
		ValidFrom:     now.Add(-time.Hour),
		ValidTo:       now.Add(time.Hour),
		CreatedAt:     now,
	}
	if err := s.InsertFXRateRecord(ctx, rate); err != nil {
		t.Fatalf("InsertFXRateRecord: %v", err)
	}

	got, err := s.BestFXRate(ctx, "GBP", "USD", now.Format(time.RFC3339Nano))
	if err != nil {
		t.Fatalf("BestFXRate: %v", err)
	}
	if got.SellRate != 1.26 {
		t.Errorf("SellRate: got %f, want 1.26", got.SellRate)
	}
}

// seedFullAccount inserts an identity and account with default bucket,
// returning identityID, accountID, bucketID.
func seedFullAccount(t *testing.T, s *sqlstore.Store) (idID, accountID, bucketID model.ID) {
	t.Helper()
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()

	idID = model.NewID()
	s.InsertIdentity(ctx, &model.Identity{
		IdentityID:   idID,
		IdentityType: model.IdentityTypeNaturalPerson,
		CreatedAt:    now,
		CreatedBy:    p,
	})

	bucketID = model.NewID()
	accountID = model.NewID()
	rsID := model.NewID()
	s.InsertBucketRuleSet(ctx, &model.BucketRuleSet{RuleSetID: rsID, CreatedAt: now, CreatedBy: p})
	seedOwners := []*model.AccountOwner{{
		OwnerRecordID: model.NewID(),
		AccountID:     accountID,
		IdentityID:    idID,
		StFrom:        now,
		AddedBy:       p,
		AddReason:     "seed",
	}}
	s.InsertAccountWithDefaultBucket(ctx,
		&model.Account{AccountID: accountID, OwnershipType: model.OwnershipSole, DefaultBucketID: bucketID, OpenedAt: now, CreatedAt: now, CreatedBy: p},
		&model.AccountVersion{VersionID: model.NewID(), AccountID: accountID, BiTemporalRecord: model.BiTemporalRecord{VtFrom: now, StFrom: now, RecordedBy: p}, AccountName: "Test", AccountStatus: model.AccountStatusActive, ProductCode: "STD", ChainToken: "tok"},
		seedOwners,
		&model.BucketDefinition{BucketID: bucketID, AccountID: accountID, Currency: "GBP", IsDefault: true, OpenedAt: now, CreatedAt: now, CreatedBy: p},
		&model.BucketVersion{VersionID: model.NewID(), BucketID: bucketID, BiTemporalRecord: model.BiTemporalRecord{VtFrom: now, StFrom: now, RecordedBy: p}, BucketName: "Default", BucketStatus: model.BucketStatusActive, TypeTraits: []model.BucketTypeTrait{model.TraitTransactional}, RuleSetID: rsID, ChainToken: "tok"},
		func() *model.BucketBalance {
			gbp, _ := finance.Get("GBP")
			return &model.BucketBalance{
				BalanceID:        model.NewID(), BucketID: bucketID, AccountID: accountID,
				StFrom:           now,
				CurrentBalance:   finance.New(0, gbp),
				AvailableBalance: finance.New(0, gbp),
				ReservedAmount:   finance.New(0, gbp),
				AccruedInterest:  finance.New(0, gbp),
				AccruedFees:      finance.New(0, gbp),
			}
		}(),
	)
	return idID, accountID, bucketID
}

func TestInsertAccount_Direct(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()

	idID := model.NewID()
	s.InsertIdentity(ctx, &model.Identity{IdentityID: idID, IdentityType: model.IdentityTypeNaturalPerson, CreatedAt: now, CreatedBy: p})

	bucketID := model.NewID()
	accountID := model.NewID()

	acct := &model.Account{AccountID: accountID, OwnershipType: model.OwnershipSole, DefaultBucketID: bucketID, OpenedAt: now, CreatedAt: now, CreatedBy: p}
	av := &model.AccountVersion{
		VersionID: model.NewID(), AccountID: accountID,
		BiTemporalRecord: model.BiTemporalRecord{VtFrom: now, StFrom: now, RecordedBy: p, RecordReason: "test"},
		AccountName:      "Direct", AccountStatus: model.AccountStatusPending,
		ProductCode: "STD", ChainToken: "tok",
	}
	if err := s.InsertAccount(ctx, acct, av); err != nil {
		t.Fatalf("InsertAccount: %v", err)
	}

	got, err := s.GetAccount(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if got.AccountID != accountID {
		t.Error("account ID mismatch")
	}
}

func TestAccountsByOwner(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	idID, accountID, _ := seedFullAccount(t, s)

	ids, err := s.AccountsByOwner(ctx, idID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) == 0 {
		t.Error("expected at least one account")
	}
	_ = accountID
}

func TestLastAccountVersion(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	_, accountID, _ := seedFullAccount(t, s)

	ver, err := s.LastAccountVersion(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if ver.AccountID != accountID {
		t.Error("account ID mismatch")
	}
}

func TestCloseAccountVersionAndInsertNew(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	_, accountID, _ := seedFullAccount(t, s)

	cur, err := s.CurrentAccountVersion(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}

	now := model.Now()
	if err := s.CloseAccountVersion(ctx, cur.VersionID, now, now); err != nil {
		t.Fatalf("CloseAccountVersion: %v", err)
	}

	// Insert a new version.
	p := model.NewID()
	newVer := &model.AccountVersion{
		VersionID: model.NewID(), AccountID: accountID,
		BiTemporalRecord: model.BiTemporalRecord{VtFrom: now, StFrom: now, RecordedBy: p},
		AccountName:      "Updated", AccountStatus: model.AccountStatusActive,
		ProductCode: "STD", ChainToken: "tok2",
	}
	if err := s.InsertAccountVersion(ctx, newVer); err != nil {
		t.Fatalf("InsertAccountVersion: %v", err)
	}
}

func TestUpsertAndCurrentAccountUsability(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	_, accountID, _ := seedFullAccount(t, s)

	now := model.Now()
	state := &model.AccountUsabilityState{
		StateID:        model.NewID(),
		AccountID:      accountID,
		ComputedAt:     now,
		UsabilityLevel: model.UsabilityFull,
		StFrom:         now,
	}
	if err := s.UpsertAccountUsability(ctx, state); err != nil {
		t.Fatalf("UpsertAccountUsability: %v", err)
	}

	got, err := s.CurrentAccountUsability(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if got.UsabilityLevel != model.UsabilityFull {
		t.Errorf("level: got %s, want FULL", got.UsabilityLevel)
	}
}

func TestSetDefaultBucket(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	_, accountID, _ := seedFullAccount(t, s)

	// Just verify it doesn't error (updating to same value is valid).
	acct, _ := s.GetAccount(ctx, accountID)
	if err := s.SetDefaultBucket(ctx, accountID, acct.DefaultBucketID); err != nil {
		t.Fatal(err)
	}
}

func TestInsertBucketAndGetDefinition(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	_, accountID, _ := seedFullAccount(t, s)

	p := model.NewID()
	now := model.Now()
	rsID := model.NewID()
	s.InsertBucketRuleSet(ctx, &model.BucketRuleSet{RuleSetID: rsID, CreatedAt: now, CreatedBy: p})

	bucketID := model.NewID()
	def := &model.BucketDefinition{
		BucketID: bucketID, AccountID: accountID, Currency: "GBP",
		IsDefault: false, OpenedAt: now, CreatedAt: now, CreatedBy: p,
	}
	ver := &model.BucketVersion{
		VersionID: model.NewID(), BucketID: bucketID,
		BiTemporalRecord: model.BiTemporalRecord{VtFrom: now, StFrom: now, RecordedBy: p},
		BucketName: "Savings", BucketStatus: model.BucketStatusActive,
		TypeTraits: []model.BucketTypeTrait{model.TraitSavings},
		RuleSetID:  rsID, ChainToken: "tok",
	}
	gbpForBucket := testGBP(t)
	bal := &model.BucketBalance{
		BalanceID:        model.NewID(), BucketID: bucketID, AccountID: accountID,
		StFrom:           now,
		CurrentBalance:   finance.New(0, gbpForBucket),
		AvailableBalance: finance.New(0, gbpForBucket),
		ReservedAmount:   finance.New(0, gbpForBucket),
		AccruedInterest:  finance.New(0, gbpForBucket),
		AccruedFees:      finance.New(0, gbpForBucket),
	}
	if err := s.InsertBucket(ctx, def, ver, bal); err != nil {
		t.Fatalf("InsertBucket: %v", err)
	}

	gotDef, err := s.GetBucketDefinition(ctx, bucketID)
	if err != nil {
		t.Fatal(err)
	}
	if gotDef.BucketID != bucketID {
		t.Error("bucket ID mismatch")
	}

	buckets, err := s.AccountBuckets(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	// Should have default + savings.
	if len(buckets) < 2 {
		t.Errorf("expected >= 2 buckets, got %d", len(buckets))
	}
}

func TestCurrentAndLastBucketVersion(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	_, _, bucketID := seedFullAccount(t, s)

	ver, err := s.CurrentBucketVersion(ctx, bucketID)
	if err != nil {
		t.Fatal(err)
	}
	if ver.BucketID != bucketID {
		t.Error("bucket ID mismatch")
	}

	last, err := s.LastBucketVersion(ctx, bucketID)
	if err != nil {
		t.Fatal(err)
	}
	if last.VersionID != ver.VersionID {
		t.Error("version ID mismatch")
	}
}

func TestCloseBucketVersionAndInsertNew(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	_, accountID, bucketID := seedFullAccount(t, s)

	cur, err := s.CurrentBucketVersion(ctx, bucketID)
	if err != nil {
		t.Fatal(err)
	}

	now := model.Now()
	if err := s.CloseBucketVersion(ctx, cur.VersionID, now, now); err != nil {
		t.Fatalf("CloseBucketVersion: %v", err)
	}

	// Insert replacement.
	p := model.NewID()
	newVer := &model.BucketVersion{
		VersionID: model.NewID(), BucketID: bucketID,
		BiTemporalRecord: model.BiTemporalRecord{VtFrom: now, StFrom: now, RecordedBy: p},
		BucketName:   "Default-v2", BucketStatus: model.BucketStatusActive,
		TypeTraits:   []model.BucketTypeTrait{model.TraitTransactional},
		RuleSetID:    cur.RuleSetID, ChainToken: "tok2",
	}
	if err := s.InsertBucketVersion(ctx, newVer); err != nil {
		t.Fatalf("InsertBucketVersion: %v", err)
	}
	_ = accountID
}

func TestCurrentBucketBalanceAndUpdate(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	_, accountID, bucketID := seedFullAccount(t, s)

	bal, err := s.CurrentBucketBalance(ctx, bucketID)
	if err != nil {
		t.Fatal(err)
	}
	if bal.CurrentBalance.Amount() != 0 {
		t.Errorf("initial balance should be 0, got %d", bal.CurrentBalance.Amount())
	}

	gbpBal := testGBP(t)
	now := model.Now()
	tx, err := s.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	newBal := &model.BucketBalance{
		BalanceID:        model.NewID(), BucketID: bucketID, AccountID: accountID,
		StFrom:           now,
		CurrentBalance:   finance.New(500_00, gbpBal),
		AvailableBalance: finance.New(500_00, gbpBal),
		ReservedAmount:   finance.New(0, gbpBal),
		AccruedInterest:  finance.New(0, gbpBal),
		AccruedFees:      finance.New(0, gbpBal),
	}
	if err := s.UpdateBucketBalance(ctx, tx, newBal); err != nil {
		tx.Rollback()
		t.Fatalf("UpdateBucketBalance: %v", err)
	}
	tx.Commit()

	got, err := s.CurrentBucketBalance(ctx, bucketID)
	if err != nil {
		t.Fatal(err)
	}
	if got.CurrentBalance.Amount() != 500_00 {
		t.Errorf("balance: got %d, want 50000", got.CurrentBalance.Amount())
	}

	bals, err := s.AccountBucketBalances(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if len(bals) == 0 {
		t.Error("expected at least one balance")
	}
}

func TestGetBucketRuleSet(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()

	rsID := model.NewID()
	if err := s.InsertBucketRuleSet(ctx, &model.BucketRuleSet{RuleSetID: rsID, CreatedAt: now, CreatedBy: p, Description: "test"}); err != nil {
		t.Fatal(err)
	}

	rs, err := s.GetBucketRuleSet(ctx, rsID)
	if err != nil {
		t.Fatal(err)
	}
	if rs.RuleSetID != rsID {
		t.Error("rule set ID mismatch")
	}
}

func TestInterestStructure(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()

	is := &model.InterestStructure{
		StructureID:      model.NewID(),
		CreatedAt:        now,
		CreatedBy:        p,
		Description:      "4.25% flat",
		StructureType:    model.InterestCreditFlat,
		Tiers:            []model.InterestTier{{FromBalance: 0, AnnualRate: 0.0425}},
		AccrualBasis:     model.AccrualACT365,
		PaymentFrequency: model.PayFreqMonthly,
		RateType:         model.RateFixed,
	}
	if err := s.InsertInterestStructure(ctx, is); err != nil {
		t.Fatalf("InsertInterestStructure: %v", err)
	}

	got, err := s.GetInterestStructure(ctx, is.StructureID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tiers) != 1 {
		t.Errorf("tiers: got %d, want 1", len(got.Tiers))
	}
}

func TestOverdraftConfig(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()

	oc := &model.OverdraftConfig{
		ConfigID:              model.NewID(),
		CreatedAt:             now,
		CreatedBy:             p,
		Description:           "standard overdraft",
		AuthorisedLimit:       500_00,
		BufferAmount:          10_00,
		UnauthorisedThreshold: 600_00,
		GracePeriodHours:      24,
	}
	if err := s.InsertOverdraftConfig(ctx, oc); err != nil {
		t.Fatalf("InsertOverdraftConfig: %v", err)
	}

	got, err := s.GetOverdraftConfig(ctx, oc.ConfigID)
	if err != nil {
		t.Fatal(err)
	}
	if got.AuthorisedLimit != 500_00 {
		t.Errorf("limit: got %d, want 50000", got.AuthorisedLimit)
	}
}

func TestDailyBalanceSnapshot(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	_, accountID, bucketID := seedFullAccount(t, s)

	day := time.Now().UTC().Truncate(24 * time.Hour)
	snap := &model.DailyBalanceSnapshot{
		SnapshotID:     model.NewID(),
		BucketID:       bucketID,
		AccountID:      accountID,
		BusinessDay:    day,
		OpeningBalance: 0,
		ClosingBalance: 1000_00,
		Currency:       "GBP",
		ProducedAt:     model.Now(),
		StFrom:         model.Now(),
	}
	if err := s.InsertDailyBalanceSnapshot(ctx, snap); err != nil {
		t.Fatalf("InsertDailyBalanceSnapshot: %v", err)
	}

	got, err := s.SnapshotForDay(ctx, bucketID, day)
	if err != nil {
		t.Fatal(err)
	}
	if got.ClosingBalance != 1000_00 {
		t.Errorf("closing balance: got %d, want 100000", got.ClosingBalance)
	}
}

func TestInsertAddressAndGet(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()

	addr := &model.Address{
		AddressID: model.NewID(),
		BiTemporalRecord: model.BiTemporalRecord{VtFrom: now, StFrom: now, RecordedBy: p},
		AddressType:      model.AddressTypeResidential,
		Line1:            "1 Test St",
		City:             "London",
		Country:          "GB",
		JurisdictionCode: "GB",
	}
	if err := s.InsertAddress(ctx, addr); err != nil {
		t.Fatalf("InsertAddress: %v", err)
	}

	got, err := s.GetAddress(ctx, addr.AddressID)
	if err != nil {
		t.Fatal(err)
	}
	if got.AddressID != addr.AddressID {
		t.Error("address ID mismatch")
	}
}

func TestIdentityAddressOperations(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()

	idID, _, _ := seedFullAccount(t, s)

	addr := &model.Address{
		AddressID: model.NewID(),
		BiTemporalRecord: model.BiTemporalRecord{VtFrom: now, StFrom: now, RecordedBy: p},
		AddressType:      model.AddressTypeResidential,
		Line1:            "2 Test Rd",
		City:             "London",
		Country:          "GB",
		JurisdictionCode: "GB",
	}
	s.InsertAddress(ctx, addr)

	link := &model.IdentityAddress{
		LinkID: model.NewID(), IdentityID: idID, AddressID: addr.AddressID,
		BiTemporalRecord: model.BiTemporalRecord{VtFrom: now, StFrom: now, RecordedBy: p},
		Role:                 model.AddressRolePrimary,
		IsJurisdictionActive: true,
	}
	if err := s.InsertIdentityAddress(ctx, link); err != nil {
		t.Fatalf("InsertIdentityAddress: %v", err)
	}

	primary, err := s.CurrentPrimaryAddress(ctx, idID)
	if err != nil {
		t.Fatal(err)
	}
	if primary.AddressID != addr.AddressID {
		t.Error("address ID mismatch")
	}

	links, err := s.CurrentAddresses(ctx, idID)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) == 0 {
		t.Error("expected at least one address link")
	}

	// SecondaryAddressExists with secondary address.
	addr2 := &model.Address{
		AddressID: model.NewID(),
		BiTemporalRecord: model.BiTemporalRecord{VtFrom: now, StFrom: now, RecordedBy: p},
		AddressType:      model.AddressTypeResidential, City: "Manchester", Country: "GB",
		JurisdictionCode: "GB",
	}
	s.InsertAddress(ctx, addr2)
	link2 := &model.IdentityAddress{
		LinkID: model.NewID(), IdentityID: idID, AddressID: addr2.AddressID,
		BiTemporalRecord: model.BiTemporalRecord{VtFrom: now, StFrom: now, RecordedBy: p},
		Role:                 model.AddressRoleSecondary,
		IsJurisdictionActive: true,
	}
	s.InsertIdentityAddress(ctx, link2)

	exists, err := s.SecondaryAddressExists(ctx, idID, addr2.AddressID)
	if err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Error("expected secondary address to exist")
	}

	// Close the primary link.
	if err := s.CloseIdentityAddress(ctx, link.LinkID, now, now); err != nil {
		t.Fatalf("CloseIdentityAddress: %v", err)
	}
}

func TestIdentityRiskVersion(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()

	idID, _, _ := seedFullAccount(t, s)

	rv := &model.IdentityRiskVersion{
		RiskVersionID: model.NewID(),
		IdentityID:    idID,
		BiTemporalRecord: model.BiTemporalRecord{VtFrom: now, StFrom: now, RecordedBy: p},
		RiskClassification:  model.RiskLow,
		ClassificationBasis: "test",
		ChainToken:          "tok",
	}
	if err := s.InsertIdentityRiskVersion(ctx, rv); err != nil {
		t.Fatalf("InsertIdentityRiskVersion: %v", err)
	}

	cur, err := s.CurrentIdentityRiskVersion(ctx, idID)
	if err != nil {
		t.Fatal(err)
	}
	if cur.RiskClassification != model.RiskLow {
		t.Errorf("risk: got %s, want LOW", cur.RiskClassification)
	}

	// Close.
	if err := s.CloseIdentityRiskVersion(ctx, rv.RiskVersionID, now); err != nil {
		t.Fatalf("CloseIdentityRiskVersion: %v", err)
	}
}

func TestKYCRecordOperations(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()

	idID, _, _ := seedFullAccount(t, s)

	rec := &model.KYCRecord{
		KYCRecordID:      model.NewID(),
		IdentityID:       idID,
		JurisdictionCode: "GB",
		ReviewType:       model.KYCInitial,
		InitiatedAt:      now,
		Outcome:          model.KYCInProgress,
		ReviewMethod:     model.ReviewMethodAutomated,
		StFrom:           now,
	}
	if err := s.InsertKYCRecord(ctx, rec); err != nil {
		t.Fatalf("InsertKYCRecord: %v", err)
	}

	nextDue := now.Add(365 * 24 * time.Hour)
	if err := s.CompleteKYCRecord(ctx, rec.KYCRecordID, model.KYCPass, "", "ENHANCED", now, &nextDue); err != nil {
		t.Fatalf("CompleteKYCRecord: %v", err)
	}

	latest, err := s.LatestKYCRecord(ctx, idID, "GB")
	if err != nil {
		t.Fatal(err)
	}
	if latest.KYCRecordID != rec.KYCRecordID {
		t.Error("KYC record ID mismatch")
	}

	exists, err := s.KYCRecordExistsForJurisdiction(ctx, idID, "GB")
	if err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Error("expected KYC record to exist for jurisdiction GB")
	}

	// Insert a KYC check.
	check := &model.KYCCheck{
		CheckID:     model.NewID(),
		KYCRecordID: rec.KYCRecordID,
		CheckType:   model.ReqProofOfIdentity,
		Outcome:     model.CheckPass,
		StFrom:      now,
	}
	if err := s.InsertKYCCheck(ctx, check); err != nil {
		t.Fatalf("InsertKYCCheck: %v", err)
	}

	_ = p
}

func TestFXConversionRequest(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	_, accountID, defaultBucketID := seedFullAccount(t, s)

	// Insert rate first.
	rateID := model.NewID()
	s.InsertFXRateRecord(ctx, &model.FXRateRecord{
		RateID:        rateID,
		BaseCurrency:  "GBP",
		QuoteCurrency: "USD",
		MidRate:       1.25, BuyRate: 1.24, SellRate: 1.26,
		Source:    model.FXProcessInternal,
		ValidFrom: now.Add(-time.Hour), ValidTo: now.Add(time.Hour),
		CreatedAt: now,
	})

	req := &model.FXConversionRequest{
		RequestID:        model.NewID(),
		AccountID:        accountID,
		InstructionType:  model.FXInstrInterBucket,
		SourceBucketID:   defaultBucketID,
		TargetBucketID:   defaultBucketID,
		SourceCurrency:   "GBP",
		TargetCurrency:   "USD",
		FixedSide:        model.FixedSideSource,
		FixedAmountMinor: 1000_00,
		FXProcess:        model.FXProcessInternal,
		RateRecordID:     rateID,
		Status:           model.FXStatusPendingRate,
	}
	if err := s.InsertFXConversionRequest(ctx, req); err != nil {
		t.Fatalf("InsertFXConversionRequest: %v", err)
	}

	got, err := s.GetFXConversionRequest(ctx, req.RequestID)
	if err != nil {
		t.Fatal(err)
	}
	if got.RequestID != req.RequestID {
		t.Error("request ID mismatch")
	}

	req.Status = model.FXStatusExecuted
	if err := s.UpdateFXConversionStatus(ctx, req); err != nil {
		t.Fatalf("UpdateFXConversionStatus: %v", err)
	}
}

func TestPriorIdentityVersion(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()

	idID := model.NewID()
	s.InsertIdentity(ctx, &model.Identity{IdentityID: idID, IdentityType: model.IdentityTypeNaturalPerson, CreatedAt: now, CreatedBy: p})

	ver1 := &model.IdentityVersion{
		VersionID: model.NewID(), IdentityID: idID,
		BiTemporalRecord: model.BiTemporalRecord{VtFrom: now, StFrom: now, RecordedBy: p, RecordReason: "v1"},
		LegalName: "Name 1", ChainToken: "tok1",
	}
	s.InsertIdentityVersion(ctx, ver1)

	later := now.Add(time.Second)
	ver2 := &model.IdentityVersion{
		VersionID: model.NewID(), IdentityID: idID,
		BiTemporalRecord: model.BiTemporalRecord{VtFrom: later, StFrom: later, RecordedBy: p, RecordReason: "v2"},
		LegalName: "Name 2", ChainToken: "tok2",
	}
	s.InsertIdentityVersion(ctx, ver2)

	prior, err := s.PriorIdentityVersion(ctx, idID, later)
	if err != nil {
		t.Fatal(err)
	}
	if prior.LegalName != "Name 1" {
		t.Errorf("prior legal name: got %q, want %q", prior.LegalName, "Name 1")
	}
}

func TestInsertStandingOrderAndList(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()
	_, accountID, _ := seedFullAccount(t, s)

	tomorrow := now.Add(24 * time.Hour)
	o := &model.StandingOrder{
		OrderID:   model.NewID(),
		AccountID: accountID,
		BiTemporalRecord: model.BiTemporalRecord{VtFrom: now, StFrom: now, RecordedBy: p, RecordReason: "test"},
		PayeeIdentifier: map[string]string{"sort_code": "12-34-56", "account_number": "12345678"},
		AmountMinor:     500_00,
		Currency:        "GBP",
		Frequency:       model.PayFreqMonthly,
		FirstPayment:    tomorrow,
	}
	if err := s.InsertStandingOrder(ctx, o); err != nil {
		t.Fatalf("InsertStandingOrder: %v", err)
	}

	orders, err := s.ActiveStandingOrders(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if len(orders) != 1 {
		t.Errorf("expected 1 order, got %d", len(orders))
	}
	if orders[0].AmountMinor != 500_00 {
		t.Errorf("amount: got %d, want 50000", orders[0].AmountMinor)
	}
}

func TestLedgerPostTransactionAndGet(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()
	_, accountID, bucketID := seedFullAccount(t, s)

	txID := model.NewID()
	entryID := model.NewID()
	tx := &model.Transaction{
		TransactionID: txID,
		AccountID:     accountID,
		OriginType:    model.OriginExternalCredit,
		InitiatedBy:   p,
		InitiatedAt:   now,
		Status:        model.TxStatusSettled,
		EntryIDs:      []model.ID{entryID},
		StFrom:        now,
	}
	entry := &model.LedgerEntry{
		EntryID:         entryID,
		BucketID:        bucketID,
		AccountID:       accountID,
		TransactionID:   txID,
		EntryType:       model.EntryCredit,
		AmountMinor:     100_00,
		Currency:        "GBP",
		OriginType:      model.OriginExternalCredit,
		PrincipalID:     p,
		BalanceBefore:   0,
		BalanceAfter:    100_00,
		ValueDate:       now,
		BookingDatetime: now,
		StFrom:          now,
		ChainToken:      "tok",
	}
	gbpTx := testGBP(t)
	newBal := &model.BucketBalance{
		BalanceID:        model.NewID(), BucketID: bucketID, AccountID: accountID,
		StFrom:           now,
		CurrentBalance:   finance.New(100_00, gbpTx),
		AvailableBalance: finance.New(100_00, gbpTx),
		ReservedAmount:   finance.New(0, gbpTx),
		AccruedInterest:  finance.New(0, gbpTx),
		AccruedFees:      finance.New(0, gbpTx),
	}

	if err := s.PostTransaction(ctx, tx, []*model.LedgerEntry{entry}, []*model.BucketBalance{newBal}); err != nil {
		t.Fatalf("PostTransaction: %v", err)
	}

	gotEntry, err := s.GetLedgerEntry(ctx, entryID)
	if err != nil {
		t.Fatal(err)
	}
	if gotEntry.AmountMinor != 100_00 {
		t.Errorf("amount: got %d, want 10000", gotEntry.AmountMinor)
	}

	gotTx, err := s.GetTransaction(ctx, txID)
	if err != nil {
		t.Fatal(err)
	}
	if gotTx.TransactionID != txID {
		t.Error("transaction ID mismatch")
	}

	entries, err := s.BucketLedgerEntries(ctx, bucketID, now.Add(-time.Hour), now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Error("expected at least one entry")
	}
}

func TestSweepRuleAndExecution(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()
	_, accountID, bucketID := seedFullAccount(t, s)

	trigger := model.SweepTriggerEOD
	rule := &model.SweepRuleDefinition{
		RuleID:    model.NewID(),
		AccountID: accountID,
		BiTemporalRecord: model.BiTemporalRecord{VtFrom: now, StFrom: now, RecordedBy: p, RecordReason: "test"},
		RuleName:       "Rule1",
		RuleType:       model.SweepExplicit,
		IsActive:       true,
		Priority:       1,
		SourceBucketID: bucketID,
		TargetBucketID: bucketID,
		Trigger:        &trigger,
	}
	if err := s.InsertSweepRuleDefinition(ctx, rule); err != nil {
		t.Fatalf("InsertSweepRuleDefinition: %v", err)
	}

	rules, err := s.ActiveSweepRules(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 {
		t.Errorf("expected 1 rule, got %d", len(rules))
	}

	// Insert sweep execution.
	exec := &model.SweepExecution{
		ExecutionID:    model.NewID(),
		RuleID:         rule.RuleID,
		RuleVtFrom:     now,
		AccountID:      accountID,
		SourceBucketID: bucketID,
		TargetBucketID: bucketID,
		TriggerType:    model.SweepTriggerEOD,
		SweepAmountMinor: 100_00,
		SourceCurrency: "GBP",
		TargetCurrency: "GBP",
		ExecutedAt:     now,
		BusinessDay:    now,
		Status:         model.SweepCompleted,
		StFrom:         now,
	}
	if err := s.InsertSweepExecution(ctx, exec); err != nil {
		t.Fatalf("InsertSweepExecution: %v", err)
	}

	execs, err := s.SweepExecutionsForAccount(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if len(execs) != 1 {
		t.Errorf("expected 1 execution, got %d", len(execs))
	}

	// Close the rule.
	closeTime := model.NewID()
	if err := s.CloseSweepRuleDefinition(ctx, rule.RuleID, closeTime, closeTime); err != nil {
		t.Fatalf("CloseSweepRuleDefinition: %v", err)
	}
}

func TestCloseIdentityVersion(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()

	idID := model.NewID()
	s.InsertIdentity(ctx, &model.Identity{IdentityID: idID, IdentityType: model.IdentityTypeNaturalPerson, CreatedAt: now, CreatedBy: p})
	ver := &model.IdentityVersion{
		VersionID: model.NewID(), IdentityID: idID,
		BiTemporalRecord: model.BiTemporalRecord{VtFrom: now, StFrom: now, RecordedBy: p},
		LegalName: "Test", ChainToken: "tok1",
	}
	s.InsertIdentityVersion(ctx, ver)

	last, err := s.LastIdentityVersion(ctx, idID)
	if err != nil {
		t.Fatal(err)
	}
	if last.LegalName != "Test" {
		t.Errorf("legal name: got %q, want %q", last.LegalName, "Test")
	}

	if err := s.CloseIdentityVersion(ctx, ver.VersionID, now, now); err != nil {
		t.Fatalf("CloseIdentityVersion: %v", err)
	}
}

func TestUpdateTransactionStatusAndMarkReversed(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := model.NewID()
	now := model.Now()
	_, accountID, bucketID := seedFullAccount(t, s)

	txID := model.NewID()
	entryID := model.NewID()
	tx := &model.Transaction{
		TransactionID: txID, AccountID: accountID,
		OriginType: model.OriginExternalCredit, InitiatedBy: p,
		InitiatedAt: now, Status: model.TxStatusPending,
		EntryIDs: []model.ID{entryID}, StFrom: now,
	}
	entry := &model.LedgerEntry{
		EntryID: entryID, BucketID: bucketID, AccountID: accountID,
		TransactionID: txID, EntryType: model.EntryCredit,
		AmountMinor: 200_00, Currency: "GBP",
		OriginType: model.OriginExternalCredit, PrincipalID: p,
		ValueDate: now, BookingDatetime: now, StFrom: now, ChainToken: "tok",
	}
	gbpRev := testGBP(t)
	newBal := &model.BucketBalance{
		BalanceID:        model.NewID(), BucketID: bucketID, AccountID: accountID,
		StFrom:           now,
		CurrentBalance:   finance.New(200_00, gbpRev),
		AvailableBalance: finance.New(200_00, gbpRev),
		ReservedAmount:   finance.New(0, gbpRev),
		AccruedInterest:  finance.New(0, gbpRev),
		AccruedFees:      finance.New(0, gbpRev),
	}
	s.PostTransaction(ctx, tx, []*model.LedgerEntry{entry}, []*model.BucketBalance{newBal})

	settled := now.Add(time.Second)
	if err := s.UpdateTransactionStatus(ctx, txID, model.TxStatusSettled, &settled); err != nil {
		t.Fatalf("UpdateTransactionStatus: %v", err)
	}

	// MarkEntryReversed.
	reversalID := model.NewID()
	if err := s.MarkEntryReversed(ctx, entryID, reversalID); err != nil {
		t.Fatalf("MarkEntryReversed: %v", err)
	}
}

func TestInsertAndCurrentAccountOwners(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	idID, accountID, _ := seedFullAccount(t, s)

	now := model.Now()
	p := model.NewID()

	// The seed already created one owner. Verify it's returned.
	owners, err := s.CurrentAccountOwners(ctx, accountID)
	if err != nil {
		t.Fatalf("CurrentAccountOwners: %v", err)
	}
	if len(owners) != 1 {
		t.Errorf("expected 1 owner from seed, got %d", len(owners))
	}
	if owners[0].IdentityID != idID {
		t.Errorf("identity ID: got %s, want %s", owners[0].IdentityID, idID)
	}

	// Add a second identity.
	id2 := model.NewID()
	s.InsertIdentity(ctx, &model.Identity{IdentityID: id2, IdentityType: model.IdentityTypeNaturalPerson, CreatedAt: now, CreatedBy: p})
	ao := &model.AccountOwner{
		OwnerRecordID:         model.NewID(),
		AccountID:             accountID,
		IdentityID:            id2,
		StFrom:                now,
		AddInitiatedByOwnerID: idID,
		AddedBy:               p,
		AddReason:             "test add",
	}
	if err := s.InsertAccountOwner(ctx, ao); err != nil {
		t.Fatalf("InsertAccountOwner: %v", err)
	}

	owners, err = s.CurrentAccountOwners(ctx, accountID)
	if err != nil {
		t.Fatalf("CurrentAccountOwners after add: %v", err)
	}
	if len(owners) != 2 {
		t.Errorf("expected 2 owners, got %d", len(owners))
	}
}

func TestCloseAccountOwner(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	idID, accountID, _ := seedFullAccount(t, s)

	now := model.Now()

	owners, _ := s.CurrentAccountOwners(ctx, accountID)
	if len(owners) != 1 {
		t.Fatalf("expected 1 owner, got %d", len(owners))
	}

	if err := s.CloseAccountOwner(ctx, owners[0].OwnerRecordID, now, idID, idID, "closing"); err != nil {
		t.Fatalf("CloseAccountOwner: %v", err)
	}

	active, _ := s.CurrentAccountOwners(ctx, accountID)
	if len(active) != 0 {
		t.Errorf("expected 0 active owners after close, got %d", len(active))
	}
}

func TestAccountsByOwnerViaOwnerTable(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	idID, _, _ := seedFullAccount(t, s)

	ids, err := s.AccountsByOwner(ctx, idID)
	if err != nil {
		t.Fatalf("AccountsByOwner: %v", err)
	}
	if len(ids) != 1 {
		t.Errorf("expected 1 account, got %d", len(ids))
	}
}
