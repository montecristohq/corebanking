// Command compliance demonstrates compliance and audit use cases: KYC lifecycle
// management, chain verification, risk classification, and address management.
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"gitlab.com/possumco/dbstore"

	"gitlab.com/possumco/corebanking"
	"gitlab.com/possumco/corebanking/model"
	"gitlab.com/possumco/corebanking/service"
	"gitlab.com/possumco/corebanking/store/sqlstore"
)

func main() {
	ctx := context.Background()

	st, err := dbstore.OpenSqlite(":memory:", dbstore.WithPragmas(sqlstore.SQLitePragmas))
	if err != nil {
		log.Fatal(err)
	}
	if _, err := st.DB().Exec(sqlstore.Schema); err != nil {
		log.Fatal(err)
	}
	bank, err := corebanking.Open(st)
	if err != nil {
		log.Fatal(err)
	}
	defer bank.Close()

	principal := model.NewID()
	correlation := model.NewID()

	// ─── 1. Create a high-risk identity ───────────────────────────────────

	idResult, err := bank.Identity().Create(ctx, service.CreateIdentityRequest{
		IdentityType:       model.IdentityTypeNaturalPerson,
		LegalName:          "Alexandre Dupont",
		DisplayName:        "Alex",
		ContactEmail:       "alex@example.com",
		PrincipalID:        principal,
		CorrelationID:      correlation,
		RiskClassification: model.RiskHigh,
	})
	if err != nil {
		log.Fatal("create identity:", err)
	}
	identityID := idResult.Identity.IdentityID
	fmt.Printf("Identity created: %s (risk: HIGH)\n", idResult.Version.LegalName)

	// Verify the chain token.
	valid, err := bank.Identity().VerifyChain(ctx, idResult.Version)
	if err != nil {
		log.Fatal("verify chain:", err)
	}
	fmt.Printf("Chain token valid: %v\n", valid)

	// ─── 2. Add a secondary address (triggers KYC for new jurisdiction) ───

	addr, link, err := bank.Identity().AddAddress(ctx, service.AddAddressRequest{
		IdentityID:    identityID,
		AddressType:   model.AddressTypeResidential,
		Line1:         "45 Rue de Rivoli",
		City:          "Paris",
		Country:       "FR",
		Role:          model.AddressRoleSecondary,
		IsVerified:    false,
		PrincipalID:   principal,
		CorrelationID: correlation,
		RecordReason:  "Customer declared French residency",
	})
	if err != nil {
		log.Fatal("add address:", err)
	}
	fmt.Printf("Secondary address added: %s, %s (jurisdiction: %s)\n",
		addr.City, addr.Country, addr.JurisdictionCode)
	_ = link

	// ─── 3. Initiate KYC for both jurisdictions ───────────────────────────

	// GB jurisdiction (primary).
	gbKYC, err := bank.KYC().InitiateReview(ctx, service.InitiateKYCReviewRequest{
		IdentityID:       identityID,
		JurisdictionCode: "GB",
		ReviewType:       model.KYCInitial,
		ReviewMethod:     model.ReviewMethodHybrid,
		PrincipalID:      principal,
		CorrelationID:    correlation,
	})
	if err != nil {
		log.Fatal("initiate GB KYC:", err)
	}
	fmt.Printf("GB KYC initiated: %s\n", gbKYC.KYCRecordID[:8])

	// Record individual checks.
	_, err = bank.KYC().RecordCheck(ctx, service.RecordKYCCheckRequest{
		KYCRecordID:       gbKYC.KYCRecordID,
		RequirementID:     model.NewID(),
		CheckType:         model.ReqSanctionsScreen,
		Provider:          "WorldCheck",
		ProviderReference: "WC-2026-ALEX-001",
		Outcome:           model.CheckPass,
		OutcomeDetail:     "No sanctions matches found",
		PerformedAt:       ptrTime(time.Now().UTC()),
	})
	if err != nil {
		log.Fatal("record check:", err)
	}
	fmt.Println("Sanctions check recorded: PASS")

	_, err = bank.KYC().RecordCheck(ctx, service.RecordKYCCheckRequest{
		KYCRecordID:  gbKYC.KYCRecordID,
		RequirementID: model.NewID(),
		CheckType:    model.ReqPEPScreen,
		Provider:     "WorldCheck",
		Outcome:      model.CheckPass,
		OutcomeDetail: "No PEP matches",
		PerformedAt:  ptrTime(time.Now().UTC()),
	})
	if err != nil {
		log.Fatal("record PEP check:", err)
	}

	// Complete GB KYC with pass.
	nextReview := time.Now().UTC().AddDate(1, 0, 0)
	if err := bank.KYC().CompleteReview(ctx, service.CompleteKYCReviewRequest{
		KYCRecordID:       gbKYC.KYCRecordID,
		IdentityID:        identityID,
		JurisdictionCode:  "GB",
		Outcome:           model.KYCPass,
		OutcomeReason:     "All enhanced due diligence checks passed",
		VerificationLevel: "ENHANCED",
		NextReviewDue:     &nextReview,
		PrincipalID:       principal,
		CorrelationID:     correlation,
	}); err != nil {
		log.Fatal("complete GB KYC:", err)
	}
	fmt.Println("GB KYC completed: PASS (enhanced)")

	// FR jurisdiction (secondary address).
	frKYC, err := bank.KYC().InitiateReview(ctx, service.InitiateKYCReviewRequest{
		IdentityID:       identityID,
		JurisdictionCode: "FR",
		ReviewType:       model.KYCInitial,
		ReviewMethod:     model.ReviewMethodManual,
		PrincipalID:      principal,
		CorrelationID:    correlation,
	})
	if err != nil {
		log.Fatal("initiate FR KYC:", err)
	}

	if err := bank.KYC().CompleteReview(ctx, service.CompleteKYCReviewRequest{
		KYCRecordID:      frKYC.KYCRecordID,
		IdentityID:       identityID,
		JurisdictionCode: "FR",
		Outcome:          model.KYCPassWithCond,
		OutcomeReason:    "Pass with condition: annual review required",
		PrincipalID:      principal,
		CorrelationID:    correlation,
	}); err != nil {
		log.Fatal("complete FR KYC:", err)
	}
	fmt.Println("FR KYC completed: PASS_WITH_CONDITIONS")

	// ─── 4. Promote French address to primary ─────────────────────────────

	if err := bank.Identity().PromotePrimaryAddress(ctx, service.PromotePrimaryAddressRequest{
		IdentityID:    identityID,
		AddressID:     addr.AddressID,
		PrincipalID:   principal,
		CorrelationID: correlation,
		RecordReason:  "Customer relocated to France",
	}); err != nil {
		log.Fatal("promote address:", err)
	}
	fmt.Println("Primary address promoted to Paris, FR")

	// ─── 5. Legal name change ─────────────────────────────────────────────

	newVersion, err := bank.Identity().UpdateLegalName(ctx, service.UpdateLegalNameRequest{
		IdentityID:    identityID,
		NewLegalName:  "Alexandre Dupont-Martin",
		VtFrom:        time.Now().UTC(),
		RecordReason:  "Marriage — legal name change",
		PrincipalID:   principal,
		CorrelationID: correlation,
	})
	if err != nil {
		log.Fatal("update legal name:", err)
	}
	fmt.Printf("Legal name updated: %s\n", newVersion.LegalName)

	// Verify the new version's chain.
	valid, err = bank.Identity().VerifyChain(ctx, newVersion)
	if err != nil {
		log.Fatal("verify chain:", err)
	}
	fmt.Printf("New chain token valid: %v\n", valid)

	// ─── 6. Print KYC status ──────────────────────────────────────────────

	status, err := bank.KYC().CurrentStatus(ctx, identityID)
	if err != nil {
		log.Fatal("KYC status:", err)
	}
	fmt.Printf("\nKYC Status for %s:\n", identityID[:8])
	fmt.Printf("  Overall usability: %s\n", status.OverallLevel)
	for _, j := range status.Jurisdictions {
		fmt.Printf("  %-5s (%s): outcome=%s role=%s\n",
			j.JurisdictionCode, j.VerificationLevel,
			j.CurrentOutcome, j.AddressRole)
	}

	// ─── 7. Risk reclassification ─────────────────────────────────────────

	currentRisk, _ := bank.Identity().CurrentRisk(ctx, identityID)
	fmt.Printf("\nCurrent risk classification: %s\n", currentRisk.RiskClassification)
}

func ptrTime(t time.Time) *time.Time { return &t }
