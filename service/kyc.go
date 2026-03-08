package service

import (
	"context"
	"fmt"
	"time"

	"gitlab.com/possumco/timer"

	"gitlab.com/possumco/corebanking/model"
)

// KYCService manages KYC review lifecycle and usability state derivation.
type KYCService struct {
	svc *Services
}

// InitiateKYCReviewRequest carries the data needed to start a KYC review.
type InitiateKYCReviewRequest struct {
	IdentityID       model.ID
	JurisdictionCode string
	RuleSetID        model.ID
	ReviewType       model.KYCReviewType
	ReviewMethod     model.ReviewMethod
	TriggerEventID   model.ID // optional
	Notes            string
	PrincipalID      model.ID
	CorrelationID    model.ID
}

// InitiateReview creates a new KYC review record with IN_PROGRESS outcome.
func (ks *KYCService) InitiateReview(ctx context.Context, req InitiateKYCReviewRequest) (*model.KYCRecord, error) {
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
	KYCRecordID        model.ID
	IdentityID         model.ID
	JurisdictionCode   string
	Outcome            model.KYCOutcome
	OutcomeReason      string
	VerificationLevel  string
	ReviewerID         string
	NextReviewDue      *time.Time
	PrincipalID        model.ID
	CorrelationID      model.ID
	// If true, re-evaluates account usability based on new KYC outcome.
	RecomputeUsability bool
	AccountID          model.ID // required if RecomputeUsability is true
}

// CompleteReview records the outcome of a KYC review and optionally
// re-evaluates account usability.
func (ks *KYCService) CompleteReview(ctx context.Context, req CompleteKYCReviewRequest) error {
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
	KYCRecordID       model.ID
	RequirementID     model.ID
	CheckType         model.RequirementType
	Provider          string
	ProviderReference string
	Outcome           model.CheckOutcome
	OutcomeDetail     string
	PerformedAt       *time.Time
}

// RecordCheck inserts an immutable KYC check record.
func (ks *KYCService) RecordCheck(ctx context.Context, req RecordKYCCheckRequest) (*model.KYCCheck, error) {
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
func (ks *KYCService) LatestRecord(ctx context.Context, identityID, jurisdictionCode string) (*model.KYCRecord, error) {
	return ks.svc.store.LatestKYCRecord(ctx, identityID, jurisdictionCode)
}

// CurrentStatus computes the overall KYC status for an identity across all
// active jurisdictions (current address links).
func (ks *KYCService) CurrentStatus(ctx context.Context, identityID model.ID) (*model.IdentityKYCStatus, error) {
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

// recomputeUsability derives and persists the new usability level for an account
// based on current KYC outcomes across all active jurisdictions.
func (ks *KYCService) recomputeUsability(ctx context.Context, accountID, identityID model.ID, principalID model.ID, now time.Time) error {
	kycStatus, err := ks.CurrentStatus(ctx, identityID)
	if err != nil {
		return err
	}

	usability := &model.AccountUsabilityState{
		StateID:        model.NewID(),
		AccountID:      accountID,
		ComputedAt:     now,
		UsabilityLevel: kycStatus.OverallLevel,
		StFrom:         now,
	}
	if kycStatus.OverallLevel != model.UsabilityFull {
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
