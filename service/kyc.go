package service

import (
	"context"
	"fmt"
	"time"

	"gitlab.com/possumco/timer"

	"gitlab.com/possumco/corebanking/model"
)

// kycService is the default implementation of KYCService.
type kycService struct {
	svc *Services
}

// InitiateKYCReviewRequest carries the data needed to start a KYC review.
type InitiateKYCReviewRequest struct {
	IdentityID       model.ID            // identity being reviewed
	JurisdictionCode string              // jurisdiction for which KYC is being conducted (e.g. "GB", "GB:SCT")
	RuleSetID        model.ID            // FK → KYCJurisdictionRuleSet version in force at review initiation
	ReviewType       model.KYCReviewType // INITIAL, PERIODIC, TRIGGERED, etc.
	ReviewMethod     model.ReviewMethod  // AUTOMATED, MANUAL, or HYBRID
	TriggerEventID   model.ID            // FK → KYCTriggerEvent that caused this review (optional)
	Notes            string              // free-text reviewer notes (optional)
	PrincipalID      model.ID            // operator or system identity performing the action
	CorrelationID    model.ID            // trace ID linking this request to an originating event
}

// InitiateReview creates a new KYC review record with IN_PROGRESS outcome.
func (ks *kycService) InitiateReview(ctx context.Context, req InitiateKYCReviewRequest) (*model.KYCRecord, error) {
	timeout := timer.After(ctx, ks.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("InitiateReview: %w", errTimeout)
	default:
	}

	if req.IdentityID == "" || req.JurisdictionCode == "" {
		return nil, fmt.Errorf("identity_id and jurisdiction_code are required")
	}

	now := model.Now()
	record := &model.KYCRecord{
		KYCRecordID:      model.NewID(),
		IdentityID:       req.IdentityID,
		JurisdictionCode: req.JurisdictionCode,
		RuleSetID:        req.RuleSetID,
		ReviewType:       req.ReviewType,
		TriggerEventID:   req.TriggerEventID,
		InitiatedAt:      now,
		Outcome:          model.KYCInProgress,
		ReviewMethod:     req.ReviewMethod,
		Notes:            req.Notes,
		StFrom:           now,
	}

	if err := ks.svc.store.InsertKYCRecord(ctx, record); err != nil {
		return nil, fmt.Errorf("insert kyc record: %w", err)
	}

	event := model.NewEvent(model.EventKYCReviewRequired, req.IdentityID,
		req.PrincipalID, req.CorrelationID, map[string]any{
			"identity_id":       req.IdentityID,
			"jurisdiction_code": req.JurisdictionCode,
			"review_type":       string(req.ReviewType),
			"kyc_record_id":     record.KYCRecordID,
		})
	ks.svc.emit(event)

	return record, nil
}

// CompleteKYCReviewRequest carries data to complete a KYC review.
type CompleteKYCReviewRequest struct {
	KYCRecordID       model.ID         // FK → KYCRecord being completed
	IdentityID        model.ID         // identity whose review is being completed
	JurisdictionCode  string           // jurisdiction of the review (for event payload)
	Outcome           model.KYCOutcome // terminal outcome of the review (PASSED, FAILED, etc.)
	OutcomeReason     string           // human-readable explanation of the outcome (optional)
	VerificationLevel string           // level of verification achieved (e.g. "STANDARD", "ENHANCED")
	ReviewerID        string           // identifier of the human or automated reviewer
	NextReviewDue     *time.Time       // scheduled date for the next periodic review; nil if not applicable
	PrincipalID       model.ID         // operator or system identity performing the action
	CorrelationID     model.ID         // trace ID linking this request to an originating event
	// RecomputeUsability re-evaluates account usability based on the new KYC outcome when true.
	RecomputeUsability bool
	AccountID          model.ID // required when RecomputeUsability is true
}

// CompleteReview records the outcome of a KYC review and optionally
// re-evaluates account usability.
func (ks *kycService) CompleteReview(ctx context.Context, req CompleteKYCReviewRequest) error {
	timeout := timer.After(ctx, ks.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return fmt.Errorf("CompleteReview: %w", errTimeout)
	default:
	}

	now := model.Now()
	if err := ks.svc.store.CompleteKYCRecord(ctx,
		req.KYCRecordID, req.Outcome, req.OutcomeReason,
		req.VerificationLevel, now, req.NextReviewDue,
	); err != nil {
		return fmt.Errorf("complete kyc record: %w", err)
	}

	// Optionally re-evaluate account usability.
	if req.RecomputeUsability && req.AccountID != "" {
		if err := ks.recomputeUsability(ctx, req.AccountID, req.IdentityID, req.PrincipalID, now); err != nil {
			return fmt.Errorf("recompute usability: %w", err)
		}
	}

	event := model.NewEvent(model.EventKYCReviewCompleted, req.IdentityID,
		req.PrincipalID, req.CorrelationID, map[string]any{
			"identity_id":       req.IdentityID,
			"jurisdiction_code": req.JurisdictionCode,
			"outcome":           string(req.Outcome),
			"kyc_record_id":     req.KYCRecordID,
		})
	ks.svc.emit(event)

	return nil
}

// RecordKYCCheckRequest carries data for a single check within a review.
type RecordKYCCheckRequest struct {
	KYCRecordID       model.ID              // FK → KYCRecord this check belongs to
	RequirementID     model.ID              // FK → KYCRequirement being satisfied
	CheckType         model.RequirementType // type of check performed (IDENTITY_DOCUMENT, BIOMETRIC, etc.)
	Provider          string                // name of the third-party check provider (optional)
	ProviderReference string                // provider's transaction or reference ID (optional)
	Outcome           model.CheckOutcome    // result of the check (PASS, FAIL, REFER, INCONCLUSIVE)
	OutcomeDetail     string                // additional detail or failure reason from the provider (optional)
	PerformedAt       *time.Time            // when the check was performed; defaults to now if nil
}

// RecordCheck inserts an immutable KYC check record.
func (ks *kycService) RecordCheck(ctx context.Context, req RecordKYCCheckRequest) (*model.KYCCheck, error) {
	timeout := timer.After(ctx, ks.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("RecordCheck: %w", errTimeout)
	default:
	}

	now := model.Now()
	check := &model.KYCCheck{
		CheckID:           model.NewID(),
		KYCRecordID:       req.KYCRecordID,
		RequirementID:     req.RequirementID,
		CheckType:         req.CheckType,
		Provider:          req.Provider,
		ProviderReference: req.ProviderReference,
		Outcome:           req.Outcome,
		OutcomeDetail:     req.OutcomeDetail,
		PerformedAt:       req.PerformedAt,
		StFrom:            now,
	}
	if err := ks.svc.store.InsertKYCCheck(ctx, check); err != nil {
		return nil, fmt.Errorf("insert kyc check: %w", err)
	}
	return check, nil
}

// LatestRecord returns the most recent KYC record for an identity/jurisdiction.
func (ks *kycService) LatestRecord(ctx context.Context, identityID, jurisdictionCode string) (*model.KYCRecord, error) {
	return ks.svc.store.LatestKYCRecord(ctx, identityID, jurisdictionCode)
}

// CurrentStatus computes the overall KYC status for an identity across all
// active jurisdictions (current address links).
func (ks *kycService) CurrentStatus(ctx context.Context, identityID model.ID) (*model.IdentityKYCStatus, error) {
	links, err := ks.svc.store.CurrentAddresses(ctx, identityID)
	if err != nil {
		return nil, fmt.Errorf("get addresses: %w", err)
	}

	status := &model.IdentityKYCStatus{
		IdentityID:    identityID,
		OverallLevel:  model.UsabilityFull,
	}

	for _, link := range links {
		if !link.IsJurisdictionActive {
			continue
		}
		addr, err := ks.svc.store.GetAddress(ctx, link.AddressID)
		if err != nil {
			continue
		}
		rec, err := ks.svc.store.LatestKYCRecord(ctx, identityID, addr.JurisdictionCode)
		js := model.JurisdictionKYCStatus{
			JurisdictionCode: addr.JurisdictionCode,
			AddressRole:      link.Role,
		}
		if err != nil || rec == nil {
			js.CurrentOutcome = model.KYCFail
		} else {
			js.CurrentOutcome = rec.Outcome
			js.VerificationLevel = rec.VerificationLevel
			js.LastReviewCompleted = rec.CompletedAt
			js.NextReviewDue = rec.NextReviewDue
			if rec.Outcome == model.KYCInProgress {
				js.InProgressReviewID = rec.KYCRecordID
			}
		}
		status.Jurisdictions = append(status.Jurisdictions, js)

		// Compute aggregate usability from worst jurisdiction outcome.
		level := outcomeToUsability(js.CurrentOutcome, link.Role)
		if usabilityOrdinal(level) < usabilityOrdinal(status.OverallLevel) {
			status.OverallLevel = level
		}
	}

	return status, nil
}

// RecomputeUsability re-derives the account's usability from the KYC state of
// all its current owners and persists the result.
func (ks *kycService) RecomputeUsability(ctx context.Context, accountID, principalID model.ID) error {
	return ks.recomputeUsability(ctx, accountID, "", principalID, model.Now())
}

// recomputeUsability derives and persists the new usability level for an account
// based on KYC outcomes across all current owners.
func (ks *kycService) recomputeUsability(ctx context.Context, accountID, identityID model.ID, principalID model.ID, now time.Time) error {
	owners, err := ks.svc.store.CurrentAccountOwners(ctx, accountID)
	if err != nil {
		return err
	}

	if len(owners) == 0 {
		usability := &model.AccountUsabilityState{
			StateID:         model.NewID(),
			AccountID:       accountID,
			ComputedAt:      now,
			UsabilityLevel:  model.UsabilityBlocked,
			BlockingReasons: []string{"NO_OWNERS"},
			StFrom:          now,
		}
		return ks.svc.store.UpsertAccountUsability(ctx, usability)
	}

	worstLevel := model.UsabilityFull
	for _, owner := range owners {
		kycStatus, err := ks.CurrentStatus(ctx, owner.IdentityID)
		if err != nil {
			continue
		}
		level := kycStatus.OverallLevel
		// If the address-based check found no jurisdictions, fall back to direct
		// KYC records (e.g. records created without an associated address).
		if len(kycStatus.Jurisdictions) == 0 {
			if recs, err := ks.svc.store.LatestKYCRecordsByIdentity(ctx, owner.IdentityID); err == nil {
				for _, rec := range recs {
					l := outcomeToUsability(rec.Outcome, model.AddressRolePrimary)
					if usabilityOrdinal(l) < usabilityOrdinal(level) {
						level = l
					}
				}
			}
		}
		if usabilityOrdinal(level) < usabilityOrdinal(worstLevel) {
			worstLevel = level
		}
	}

	usability := &model.AccountUsabilityState{
		StateID:        model.NewID(),
		AccountID:      accountID,
		ComputedAt:     now,
		UsabilityLevel: worstLevel,
		StFrom:         now,
	}
	if worstLevel != model.UsabilityFull {
		usability.BlockingReasons = []string{"KYC_REVIEW_OUTCOME"}
	}
	return ks.svc.store.UpsertAccountUsability(ctx, usability)
}

// outcomeToUsability maps a KYC outcome to the usability level it implies.
// Primary address failures are more restrictive than secondary.
func outcomeToUsability(outcome model.KYCOutcome, role model.AddressRole) model.UsabilityLevel {
	switch outcome {
	case model.KYCPass, model.KYCPassWithCond:
		return model.UsabilityFull
	case model.KYCInProgress:
		if role == model.AddressRolePrimary {
			return model.UsabilityInbound
		}
		return model.UsabilityLimited
	case model.KYCExpired:
		if role == model.AddressRolePrimary {
			return model.UsabilityReadOnly
		}
		return model.UsabilityLimited
	default:
		// FAIL, INCONCLUSIVE, WITHDRAWN
		return model.UsabilityBlocked
	}
}

// usabilityOrdinal assigns a numeric order to usability levels (lower = worse).
func usabilityOrdinal(level model.UsabilityLevel) int {
	switch level {
	case model.UsabilityBlocked:
		return 0
	case model.UsabilityReadOnly:
		return 1
	case model.UsabilityInbound:
		return 2
	case model.UsabilityLimited:
		return 3
	case model.UsabilityFull:
		return 4
	}
	return 0
}
