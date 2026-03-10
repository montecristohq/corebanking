// Command multiowner demonstrates a MULTIPLE ownership account lifecycle:
// a partnership account is founded by Alice, joined by Bob, then has ownership
// transferred to Bob and Carol when Alice exits — all in atomic operations.
//
// The scenario also shows how KYC completion gates account usability: adding an
// owner whose KYC is IN_PROGRESS immediately restricts the account, and
// completing their review restores full access.
package main

import (
	"context"
	"fmt"
	"log"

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
	st, err := dbstore.OpenSqlite(":memory:", dbstore.WithPragmas(sqlstore.SQLitePragmas), dbstore.WithSchema(sqlstore.Schema))
	if err != nil {
		log.Fatal(err)
	}

	bank, err := corebanking.Open(st,
		corebanking.WithMaxBuckets(10),
		corebanking.WithEventSink(func(evt any) {
			if e, ok := evt.(model.DomainEvent); ok {
				log.Printf("  event: %s source=%s", e.EventType, e.SourceID)
			}
		}),
	)
	if err != nil {
		log.Fatal(err)
	}
	defer bank.Close()

	principal := model.NewID() // support staff / system acting as executor
	correlation := model.NewID()
	gbp, _ := finance.Get("GBP")

	// ─── Helper: create a named identity ──────────────────────────────────

	createIdentity := func(name string) model.ID {
		res, err := bank.Identity().Create(ctx, service.CreateIdentityRequest{
			IdentityType:       model.IdentityTypeNaturalPerson,
			LegalName:          name,
			PrincipalID:        principal,
			CorrelationID:      correlation,
			RiskClassification: model.RiskLow,
		})
		if err != nil {
			log.Fatalf("create identity %s: %v", name, err)
		}
		return res.Identity.IdentityID
	}

	// ─── Helper: run KYC for an identity and optionally recompute usability ──

	passKYC := func(identityID, accountID model.ID) {
		rec, err := bank.KYC().InitiateReview(ctx, service.InitiateKYCReviewRequest{
			IdentityID:       identityID,
			JurisdictionCode: "GB",
			ReviewType:       model.KYCInitial,
			ReviewMethod:     model.ReviewMethodAutomated,
			PrincipalID:      principal,
			CorrelationID:    correlation,
		})
		if err != nil {
			log.Fatalf("initiate KYC for %s: %v", identityID, err)
		}
		if err := bank.KYC().CompleteReview(ctx, service.CompleteKYCReviewRequest{
			KYCRecordID:        rec.KYCRecordID,
			IdentityID:         identityID,
			JurisdictionCode:   "GB",
			Outcome:            model.KYCPass,
			VerificationLevel:  "STANDARD",
			RecomputeUsability: accountID != "",
			AccountID:          accountID,
			PrincipalID:        principal,
			CorrelationID:      correlation,
		}); err != nil {
			log.Fatalf("complete KYC for %s: %v", identityID, err)
		}
	}

	initiateKYC := func(identityID model.ID) model.ID {
		rec, err := bank.KYC().InitiateReview(ctx, service.InitiateKYCReviewRequest{
			IdentityID:       identityID,
			JurisdictionCode: "GB",
			ReviewType:       model.KYCInitial,
			ReviewMethod:     model.ReviewMethodAutomated,
			PrincipalID:      principal,
			CorrelationID:    correlation,
		})
		if err != nil {
			log.Fatalf("initiate KYC for %s: %v", identityID, err)
		}
		return rec.KYCRecordID
	}

	completeKYC := func(kycRecordID, identityID, accountID model.ID) {
		if err := bank.KYC().CompleteReview(ctx, service.CompleteKYCReviewRequest{
			KYCRecordID:        kycRecordID,
			IdentityID:         identityID,
			JurisdictionCode:   "GB",
			Outcome:            model.KYCPass,
			VerificationLevel:  "STANDARD",
			RecomputeUsability: true,
			AccountID:          accountID,
			PrincipalID:        principal,
			CorrelationID:      correlation,
		}); err != nil {
			log.Fatalf("complete KYC for %s: %v", identityID, err)
		}
	}

	printOwners := func(accountID model.ID) {
		owners, err := bank.Account().CurrentOwners(ctx, accountID)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("  current owners (%d):\n", len(owners))
		for _, o := range owners {
			fmt.Printf("    identity=%s added_by=%s\n", o.IdentityID[:8], o.AddedBy[:8])
		}
	}

	printUsability := func(accountID model.ID) {
		u, err := bank.Account().CurrentUsability(ctx, accountID)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("  usability: %s\n", u.UsabilityLevel)
	}

	// ═══════════════════════════════════════════════════════════════════════
	// PHASE 1 — Alice founds the partnership account
	// ═══════════════════════════════════════════════════════════════════════

	fmt.Println("── Phase 1: Alice founds the account ──────────────────────────────")

	aliceID := createIdentity("Alice Founder")
	fmt.Printf("Alice created: %s\n", aliceID[:8])

	// Alice must pass KYC before the account can reach FULL usability.
	passKYC(aliceID, "")
	fmt.Println("Alice KYC: PASS")

	// Open a MULTIPLE ownership account with Alice as the sole initial owner.
	acctResult, err := bank.Account().Open(ctx, service.OpenAccountRequest{
		OwnerIdentityIDs: []model.ID{aliceID},
		OwnershipType:    model.OwnershipMultiple,
		AccountName:      "Founders Partnership Account",
		ProductCode:      "PARTNERSHIP_CURRENT",
		Currency:         "GBP",
		PrincipalID:      principal,
		CorrelationID:    correlation,
	})
	if err != nil {
		log.Fatal("open account:", err)
	}
	accountID := acctResult.Account.AccountID
	defaultBucketID := acctResult.DefaultBucket.BucketID
	fmt.Printf("Account opened: %s (type: %s, status: %s)\n",
		accountID[:8], acctResult.Account.OwnershipType, acctResult.Version.AccountStatus)

	// Activate: for MULTIPLE accounts usability is derived from KYC, not forced.
	if err := bank.Account().ActivateAccount(ctx, accountID, principal, correlation); err != nil {
		log.Fatal("activate:", err)
	}
	fmt.Print("After activation ")
	printUsability(accountID) // FULL — Alice has a PASS

	// Seed the account with an initial deposit.
	_, err = bank.Ledger().PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:        accountID,
		BucketID:         defaultBucketID,
		Amount:           finance.New(50_000_00, gbp), // £50,000
		PaymentReference: "INITIAL/CAPITAL",
		PrincipalID:      principal,
		CorrelationID:    correlation,
		Narrative:        "Initial partnership capital",
	})
	if err != nil {
		log.Fatal("credit:", err)
	}
	fmt.Printf("Initial capital deposited: £50,000.00\n")

	// ═══════════════════════════════════════════════════════════════════════
	// PHASE 2 — Bob joins; KYC gates usability until his review passes
	// ═══════════════════════════════════════════════════════════════════════

	fmt.Println("\n── Phase 2: Bob joins as partner ──────────────────────────────────")

	bobID := createIdentity("Bob Partner")
	fmt.Printf("Bob created: %s\n", bobID[:8])

	// Bob's KYC review is opened before he is added, so the account will
	// immediately reflect the IN_PROGRESS state.
	bobKYCID := initiateKYC(bobID)
	fmt.Println("Bob KYC: IN_PROGRESS")

	// Alice adds Bob. ChangeOwners calls RecomputeUsability, which picks up
	// Bob's IN_PROGRESS KYC record and downgrades the account.
	if err := bank.Account().ChangeOwners(ctx, service.ChangeOwnersRequest{
		AccountID:          accountID,
		AddIdentityIDs:     []model.ID{bobID},
		InitiatedByOwnerID: aliceID,
		PrincipalID:        principal,
		CorrelationID:      correlation,
		ChangeReason:       "Bob joins as founding partner",
	}); err != nil {
		log.Fatal("add Bob:", err)
	}
	fmt.Print("After adding Bob (KYC pending) ")
	printUsability(accountID) // INBOUND_ONLY — Bob's KYC in progress
	printOwners(accountID)

	// Bob's KYC passes — usability is restored.
	completeKYC(bobKYCID, bobID, accountID)
	fmt.Println("Bob KYC: PASS")
	fmt.Print("After Bob KYC passes ")
	printUsability(accountID) // FULL — both owners have PASS

	// ═══════════════════════════════════════════════════════════════════════
	// PHASE 3 — Ownership transfer: Alice exits, Carol takes over
	// ═══════════════════════════════════════════════════════════════════════

	fmt.Println("\n── Phase 3: Alice exits; Carol takes over ──────────────────────────")

	carolID := createIdentity("Carol Successor")
	fmt.Printf("Carol created: %s\n", carolID[:8])

	// Carol's KYC is initiated before she joins.
	carolKYCID := initiateKYC(carolID)
	fmt.Println("Carol KYC: IN_PROGRESS")

	// Alice atomically removes herself and adds Carol in a single call.
	// Note: Alice (InitiatedByOwnerID) appears in RemoveIdentityIDs — an owner
	// may remove themselves as part of a batch change.
	if err := bank.Account().ChangeOwners(ctx, service.ChangeOwnersRequest{
		AccountID:          accountID,
		AddIdentityIDs:     []model.ID{carolID},
		RemoveIdentityIDs:  []model.ID{aliceID},
		InitiatedByOwnerID: aliceID,
		PrincipalID:        principal,
		CorrelationID:      correlation,
		ChangeReason:       "Alice transfers ownership to Carol",
	}); err != nil {
		log.Fatal("transfer ownership:", err)
	}
	fmt.Println("Ownership transferred atomically (add Carol, remove Alice)")
	printOwners(accountID) // [Bob, Carol]
	fmt.Print("After transfer (Carol KYC pending) ")
	printUsability(accountID) // INBOUND_ONLY — Carol's KYC in progress

	// Carol's review completes.
	completeKYC(carolKYCID, carolID, accountID)
	fmt.Println("Carol KYC: PASS")
	fmt.Print("After Carol KYC passes ")
	printUsability(accountID) // FULL — Bob and Carol both have PASS

	// ═══════════════════════════════════════════════════════════════════════
	// PHASE 4 — Operational use and account closure
	// ═══════════════════════════════════════════════════════════════════════

	fmt.Println("\n── Phase 4: Final transaction and closure ──────────────────────────")

	// Any owner can operate the account; here Bob posts a payment.
	_, err = bank.Ledger().PostExternalCredit(ctx, service.PostExternalCreditRequest{
		AccountID:        accountID,
		BucketID:         defaultBucketID,
		Amount:           finance.New(5_000_00, gbp), // £5,000
		PaymentReference: "CLIENT/PAYMENT",
		PrincipalID:      bobID,
		CorrelationID:    correlation,
		Narrative:        "Client payment received by Bob",
	})
	if err != nil {
		log.Fatal("credit:", err)
	}
	bal, _ := bank.Ledger().GetBalance(ctx, defaultBucketID)
	fmt.Printf("Client payment received; balance: £%.2f\n", float64(bal.CurrentBalance)/100)

	// Bob initiates account closure. Any current owner can close a MULTIPLE
	// account. residualFundsAccountID records where remaining funds should go.
	residualFundsAccountID := model.NewID() // external account reference
	if err := bank.Account().CloseAccount(ctx, service.CloseAccountRequest{
		AccountID:              accountID,
		InitiatedByOwnerID:     bobID,
		PrincipalID:            principal,
		CorrelationID:          correlation,
		CloseReason:            "Partnership wound down",
		ResidualFundsAccountID: residualFundsAccountID,
	}); err != nil {
		log.Fatal("close account:", err)
	}

	ver, _ := bank.Account().CurrentVersion(ctx, accountID)
	fmt.Printf("Account closed: status=%s residual_funds_account=%s\n",
		ver.AccountStatus, ver.ResidualFundsAccountID[:8])

	// Ownership records are all closed by CloseAccount.
	owners, _ := bank.Account().CurrentOwners(ctx, accountID)
	fmt.Printf("Active owners after close: %d\n", len(owners))

	fmt.Println("\nDone.")
}
