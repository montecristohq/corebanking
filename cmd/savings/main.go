// Command savings demonstrates a savings platform scenario: fixed-term deposits,
// notice accounts, sweep rules, FX buckets, and interest accrual.
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"gitlab.com/possumco/dbstore"
	"gitlab.com/possumco/finance"

	"gitlab.com/possumco/corebanking"
	"gitlab.com/possumco/corebanking/model"
	"gitlab.com/possumco/corebanking/service"
	"gitlab.com/possumco/corebanking/store/sqlstore"
)

func main() {
	ctx := context.Background()

	st, err := dbstore.OpenSqlite(":memory:", dbstore.WithPragmas(sqlstore.SQLitePragmas), dbstore.WithSchema(sqlstore.Schema))
	if err != nil {
		log.Fatal(err)
	}

	bank, err := corebanking.Open(st, corebanking.WithMaxBuckets(20))
	if err != nil {
		log.Fatal(err)
	}
	defer bank.Close()

	principal := model.NewID()
	correlation := model.NewID()

	// ─── Setup: identity + account ────────────────────────────────────────

	idResult, err := bank.Identity().Create(ctx, service.CreateIdentityRequest{
		IdentityType:  model.IdentityTypeNaturalPerson,
		LegalName:     "Robert Chen",
		PrincipalID:   principal,
		CorrelationID: correlation,
	})
	if err != nil {
		log.Fatal(err)
	}

	acctResult, err := bank.Account().Open(ctx, service.OpenAccountRequest{
		OwnerIdentityIDs: []model.ID{idResult.Identity.IdentityID},
		AccountName:      "Robert Chen Savings",
		ProductCode:      "SAVINGS_PLATFORM",
		Currency:         "GBP",
		PrincipalID:      principal,
		CorrelationID:    correlation,
	})
	if err != nil {
		log.Fatal(err)
	}
	accountID := acctResult.Account.AccountID
	defaultBucketID := acctResult.DefaultBucket.BucketID

	if err := bank.Account().ActivateAccount(ctx, accountID, principal, correlation); err != nil {
		log.Fatal(err)
	}

	gbp, _ := finance.Get("GBP")

	// Fund the default bucket.
	_, err = bank.Ledger().PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:   accountID,
		BucketID:    defaultBucketID,
		Amount:      finance.New(100_000_00, gbp), // £100,000.00
		PrincipalID: principal,
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Funded account with £100,000.00\n")

	// ─── 1. Notice account (90-day notice period) ─────────────────────────

	noticeDays := 90
	noticeBucket, _, err := bank.Bucket().CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:  accountID,
		Currency:   "GBP",
		BucketName: "90-Day Notice Account",
		TypeTraits: []model.BucketTypeTrait{model.TraitSavings, model.TraitNoticePeriod},
		RuleSet: &model.BucketRuleSet{
			Description:          "90-day notice savings",
			WithdrawalNoticeDays: &noticeDays,
		},
		DisplayOrder:  1,
		PrincipalID:   principal,
		CorrelationID: correlation,
	})
	if err != nil {
		log.Fatal("create notice bucket:", err)
	}
	fmt.Printf("Notice account created: %s\n", noticeBucket.BucketID[:8])

	// Transfer to notice account.
	_, err = bank.Ledger().PostTransfer(ctx, service.PostTransferRequest{
		AccountID:     accountID,
		FromBucketID:  defaultBucketID,
		ToBucketID:    noticeBucket.BucketID,
		Amount:        finance.New(20_000_00, gbp), // £20,000.00
		OriginType:    model.OriginOwnerTransfer,
		PrincipalID:   principal,
		CorrelationID: correlation,
		Narrative:     "Fund notice account",
	})
	if err != nil {
		log.Fatal("fund notice account:", err)
	}
	fmt.Printf("Transferred £20,000 to notice account\n")

	// ─── 2. Fixed-term deposit (12 months) ────────────────────────────────

	maturityDate := time.Now().UTC().AddDate(1, 0, 0)
	fixedTermBucket, _, err := bank.Bucket().CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:  accountID,
		Currency:   "GBP",
		BucketName: "12-Month Fixed Term",
		TypeTraits: []model.BucketTypeTrait{model.TraitSavings, model.TraitFixedTerm},
		RuleSet: &model.BucketRuleSet{
			Description:  "12-month fixed term deposit",
			MaturityDate: &maturityDate,
		},
		DisplayOrder:  2,
		PrincipalID:   principal,
		CorrelationID: correlation,
	})
	if err != nil {
		log.Fatal("create fixed term bucket:", err)
	}
	fmt.Printf("Fixed-term bucket created: %s (matures: %s)\n",
		fixedTermBucket.BucketID[:8], maturityDate.Format("2006-01-02"))

	_, err = bank.Ledger().PostTransfer(ctx, service.PostTransferRequest{
		AccountID:     accountID,
		FromBucketID:  defaultBucketID,
		ToBucketID:    fixedTermBucket.BucketID,
		Amount:        finance.New(50_000_00, gbp), // £50,000.00
		OriginType:    model.OriginOwnerTransfer,
		PrincipalID:   principal,
		CorrelationID: correlation,
		Narrative:     "Fund fixed-term deposit",
	})
	if err != nil {
		log.Fatal("fund fixed term:", err)
	}
	fmt.Printf("Transferred £50,000 to fixed-term deposit\n")

	// ─── 3. Sweep rule: excess from default to notice account ────────────

	trigger := model.SweepTriggerEOD
	amountType := model.SweepAmountExcessAbove
	threshold := int64(5_000_00) // keep £5,000 in current
	_, err = bank.Sweep().CreateSweepRule(ctx, service.CreateSweepRuleRequest{
		AccountID:            accountID,
		RuleName:             "Sweep excess to notice account",
		RuleType:             model.SweepExplicit,
		Priority:             1,
		IsActive:             true,
		SourceBucketID:       defaultBucketID,
		TargetBucketID:       noticeBucket.BucketID,
		Trigger:              &trigger,
		AmountType:           &amountType,
		ThresholdAmountMinor: &threshold,
		PrincipalID:          principal,
		CorrelationID:        correlation,
		RecordReason:         "Automatic excess sweep",
	})
	if err != nil {
		log.Fatal("create sweep rule:", err)
	}
	fmt.Printf("Sweep rule created: excess above £5,000 → notice account at EoD\n")

	// ─── 4. FX bucket (USD savings) ───────────────────────────────────────

	fxBucket, _, err := bank.Bucket().CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:     accountID,
		Currency:      "USD",
		BucketName:    "USD Savings",
		TypeTraits:    []model.BucketTypeTrait{model.TraitSavings, model.TraitForeignCurrency},
		DisplayOrder:  3,
		PrincipalID:   principal,
		CorrelationID: correlation,
	})
	if err != nil {
		log.Fatal("create FX bucket:", err)
	}
	fmt.Printf("USD bucket created: %s\n", fxBucket.BucketID[:8])

	// Publish a GBP/USD rate.
	now := time.Now().UTC()
	_, err = bank.FX().PublishRate(ctx, service.PublishRateRequest{
		BaseCurrency:  "GBP",
		QuoteCurrency: "USD",
		MidRate:       1.2650,
		BuyRate:       1.2620,
		SellRate:      1.2680,
		SpreadBps:     47,
		Source:        model.FXProcessInternal,
		ValidFrom:     now.Add(-time.Minute),
		ValidTo:       now.Add(time.Hour),
	})
	if err != nil {
		log.Fatal("publish rate:", err)
	}
	fmt.Printf("GBP/USD rate published: 1.2650\n")

	// Create and execute a GBP→USD FX conversion.
	conv, err := bank.FX().CreateConversion(ctx, service.CreateConversionRequest{
		AccountID:             accountID,
		TriggeringInstruction: model.NewID(),
		InstructionType:       model.FXInstrInterBucket,
		SourceBucketID:        defaultBucketID,
		TargetBucketID:        fxBucket.BucketID,
		SourceCurrency:        "GBP",
		TargetCurrency:        "USD",
		FixedSide:             model.FixedSideSource,
		FixedAmount:           finance.New(5_000_00, gbp), // £5,000.00
		FXProcess:             model.FXProcessInternal,
	})
	if err != nil {
		log.Fatal("create conversion:", err)
	}

	executed, err := bank.FX().ExecuteConversion(ctx, service.ExecuteConversionRequest{
		RequestID:     conv.RequestID,
		PrincipalID:   principal,
		CorrelationID: correlation,
	})
	if err != nil {
		log.Fatal("execute conversion:", err)
	}
	fmt.Printf("FX conversion executed: £%d → $%d (rate: %.4f)\n",
		*executed.SourceAmountMinor/100,
		*executed.TargetAmountMinor/100,
		*executed.AppliedRate,
	)

	// ─── 5. Run End-of-Day (triggers sweep) ──────────────────────────────

	businessDay := time.Now().UTC().Truncate(24 * time.Hour)
	cutOff := businessDay.Add(23*time.Hour + 59*time.Minute + 59*time.Second)

	eodResult, err := bank.EoD().RunEoD(ctx, service.RunEoDRequest{
		AccountID:     accountID,
		BusinessDay:   businessDay,
		CutOffUTC:     cutOff,
		PrincipalID:   principal,
		CorrelationID: correlation,
	})
	if err != nil {
		log.Fatal("EoD:", err)
	}
	fmt.Printf("\nEoD completed: %d snapshots, %d sweeps executed\n",
		len(eodResult.Snapshots), eodResult.SweepCount)

	// Print final balances.
	fmt.Println("\nFinal balances:")
	buckets, _ := bank.Bucket().ListBuckets(ctx, accountID)
	for _, b := range buckets {
		bal, _ := bank.Ledger().GetBalance(ctx, b.BucketID)
		name := "Default"
		if ver, err := bank.Bucket().CurrentVersion(ctx, b.BucketID); err == nil {
			name = ver.BucketName
		}
		fmt.Printf("  %-30s %s %12.2f\n", name, b.Currency,
			float64(bal.CurrentBalance)/100)
	}
}
