// Command retail demonstrates a retail banking scenario: identity creation,
// KYC, account opening, bucket management, and everyday transactions.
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

	// Open an in-memory bank for the demo.
	st, err := dbstore.OpenSqlite(":memory:", dbstore.WithPragmas(sqlstore.SQLitePragmas))
	if err != nil {
		log.Fatal(err)
	}
	if _, err := st.DB().Exec(sqlstore.Schema); err != nil {
		log.Fatal(err)
	}
	bank, err := corebanking.Open(st,
		corebanking.WithMaxBuckets(10),
		corebanking.WithEventSink(func(evt any) {
			if e, ok := evt.(model.DomainEvent); ok {
				log.Printf("event: %s source=%s", e.EventType, e.SourceID)
			}
		}),
	)
	if err != nil {
		log.Fatal(err)
	}
	defer bank.Close()

	principal := model.NewID()
	correlation := model.NewID()

	// ─── 1. Create identity ────────────────────────────────────────────────

	idResult, err := bank.Identity().Create(ctx, service.CreateIdentityRequest{
		IdentityType:       model.IdentityTypeNaturalPerson,
		LegalName:          "Jane Smith",
		DisplayName:        "Jane",
		ContactEmail:       "jane@example.com",
		ContactPhone:       "+44 7700 900000",
		PrincipalID:        principal,
		CorrelationID:      correlation,
		RiskClassification: model.RiskLow,
	})
	if err != nil {
		log.Fatal("create identity:", err)
	}
	identityID := idResult.Identity.IdentityID
	fmt.Printf("Identity created: %s (%s)\n", idResult.Version.LegalName, identityID)

	// ─── 2. Initiate KYC ───────────────────────────────────────────────────

	kycRecord, err := bank.KYC().InitiateReview(ctx, service.InitiateKYCReviewRequest{
		IdentityID:       identityID,
		JurisdictionCode: "GB",
		ReviewType:       model.KYCInitial,
		ReviewMethod:     model.ReviewMethodAutomated,
		PrincipalID:      principal,
		CorrelationID:    correlation,
	})
	if err != nil {
		log.Fatal("initiate KYC:", err)
	}
	fmt.Printf("KYC review initiated: %s (outcome: %s)\n", kycRecord.KYCRecordID, kycRecord.Outcome)

	// Complete KYC with a pass.
	if err := bank.KYC().CompleteReview(ctx, service.CompleteKYCReviewRequest{
		KYCRecordID:       kycRecord.KYCRecordID,
		IdentityID:        identityID,
		JurisdictionCode:  "GB",
		Outcome:           model.KYCPass,
		OutcomeReason:     "All checks passed",
		VerificationLevel: "ENHANCED",
		PrincipalID:       principal,
		CorrelationID:     correlation,
	}); err != nil {
		log.Fatal("complete KYC:", err)
	}
	fmt.Println("KYC completed: PASS")

	// ─── 3. Open account ───────────────────────────────────────────────────

	acctResult, err := bank.Account().Open(ctx, service.OpenAccountRequest{
		OwnerIdentityID: identityID,
		AccountName:     "Jane Smith Current",
		ProductCode:     "RETAIL_CURRENT",
		Currency:        "GBP",
		PrincipalID:     principal,
		CorrelationID:   correlation,
	})
	if err != nil {
		log.Fatal("open account:", err)
	}
	accountID := acctResult.Account.AccountID
	defaultBucketID := acctResult.DefaultBucket.BucketID
	fmt.Printf("Account opened: %s (status: %s)\n", accountID, acctResult.Version.AccountStatus)

	// Activate account.
	if err := bank.Account().ActivateAccount(ctx, accountID, principal, correlation); err != nil {
		log.Fatal("activate account:", err)
	}
	fmt.Println("Account activated: ACTIVE")

	// ─── 4. Create a savings bucket ───────────────────────────────────────

	minBalance := int64(100_00) // £100.00
	savingsBucket, _, err := bank.Bucket().CreateBucket(ctx, service.CreateBucketRequest{
		AccountID:  accountID,
		Currency:   "GBP",
		BucketName: "Easy Access Savings",
		TypeTraits: []model.BucketTypeTrait{model.TraitSavings},
		RuleSet: &model.BucketRuleSet{
			Description: "Easy access savings rules",
			MinBalance:  &minBalance,
		},
		DisplayOrder:  1,
		PrincipalID:   principal,
		CorrelationID: correlation,
	})
	if err != nil {
		log.Fatal("create savings bucket:", err)
	}
	fmt.Printf("Savings bucket created: %s\n", savingsBucket.BucketID)

	// ─── 5. Fund the account (external credit) ────────────────────────────

	gbp, _ := finance.Get("GBP")
	creditResult, err := bank.Ledger().PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:        accountID,
		BucketID:         defaultBucketID,
		Amount:           finance.New(2500_00, gbp), // £2,500.00
		PaymentReference: "SALARY/MARCH",
		PrincipalID:      principal,
		CorrelationID:    correlation,
		Narrative:        "Salary payment",
	})
	if err != nil {
		log.Fatal("post credit:", err)
	}
	fmt.Printf("Credit posted: £%.2f → bucket %s\n",
		float64(creditResult.Entry.AmountMinor)/100, defaultBucketID)

	// ─── 6. Transfer to savings ───────────────────────────────────────────

	transferResult, err := bank.Ledger().PostTransfer(ctx, service.PostTransferRequest{
		AccountID:     accountID,
		FromBucketID:  defaultBucketID,
		ToBucketID:    savingsBucket.BucketID,
		Amount:        finance.New(500_00, gbp), // £500.00
		OriginType:    model.OriginOwnerTransfer,
		PrincipalID:   principal,
		CorrelationID: correlation,
		Narrative:     "Transfer to savings",
	})
	if err != nil {
		log.Fatal("transfer:", err)
	}
	fmt.Printf("Transfer: £%.2f → savings (tx: %s)\n",
		float64(transferResult.DebitEntry.AmountMinor)/100, transferResult.Transaction.TransactionID)

	// ─── 7. Check balances ────────────────────────────────────────────────

	currentBal, _ := bank.Ledger().GetBalance(ctx, defaultBucketID)
	savingsBal, _ := bank.Ledger().GetBalance(ctx, savingsBucket.BucketID)
	fmt.Printf("Current account balance: £%.2f\n", float64(currentBal.CurrentBalance)/100)
	fmt.Printf("Savings balance:         £%.2f\n", float64(savingsBal.CurrentBalance)/100)

	// ─── 8. Run End-of-Day ────────────────────────────────────────────────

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
	fmt.Printf("EoD completed: %d snapshots produced\n", len(eodResult.Snapshots))

	for _, snap := range eodResult.Snapshots {
		fmt.Printf("  bucket %s: open=£%.2f close=£%.2f credits=%d debits=%d\n",
			snap.BucketID[:8],
			float64(snap.OpeningBalance)/100,
			float64(snap.ClosingBalance)/100,
			snap.CreditCount,
			snap.DebitCount,
		)
	}
}
