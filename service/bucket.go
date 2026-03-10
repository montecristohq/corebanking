package service

import (
	"context"
	"fmt"
	"time"

	"gitlab.com/possumco/finance"
	"gitlab.com/possumco/timer"

	"gitlab.com/possumco/corebanking/model"
)

// bucketService is the default implementation of BucketService.
type bucketService struct {
	svc *Services
}

// CreateBucketRequest carries the data needed to create a new non-default bucket.
type CreateBucketRequest struct {
	AccountID     model.ID                // account to which the bucket belongs
	Currency      finance.Currency        // currency code; immutable after creation
	BucketName    string                  // human-readable name for the bucket
	TypeTraits    []model.BucketTypeTrait // behavioural traits (e.g. SAVINGS, FIXED_TERM); must be compatible
	RuleSet       *model.BucketRuleSet    // operational rule set; a minimal default is created if nil
	DisplayOrder  int                     // ordering hint for UI display (lower = higher in list)
	PrincipalID   model.ID                // operator or system identity performing the action
	CorrelationID model.ID                // trace ID linking this request to an originating event
	RecordReason  string                  // audit note explaining the reason for creating the bucket
}

// CreateBucket creates a new non-default bucket on an account.
// Validates trait compatibility and enforces the maximum buckets limit.
func (bs *bucketService) CreateBucket(ctx context.Context, req CreateBucketRequest) (*model.BucketDefinition, *model.BucketVersion, error) {
	timeout := timer.After(ctx, bs.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, nil, fmt.Errorf("CreateBucket: %w", errTimeout)
	default:
	}

	// Validate trait compatibility.
	if err := model.ValidateTraits(req.TypeTraits); err != nil {
		return nil, nil, fmt.Errorf("INCOMPATIBLE_BUCKET_TRAITS: %w", err)
	}

	// Validate trait-specific rule set requirements.
	if req.RuleSet != nil {
		if err := validateRuleSetForTraits(req.TypeTraits, req.RuleSet); err != nil {
			return nil, nil, err
		}
	}

	// Check account exists and is active.
	acctVer, err := bs.svc.store.CurrentAccountVersion(ctx, req.AccountID)
	if err != nil {
		return nil, nil, fmt.Errorf("get account: %w", err)
	}
	if acctVer.AccountStatus != model.AccountStatusActive {
		return nil, nil, fmt.Errorf("%w", errAccountNotActive)
	}

	// Check bucket count limit.
	existing, err := bs.svc.store.AccountBuckets(ctx, req.AccountID)
	if err != nil {
		return nil, nil, fmt.Errorf("list buckets: %w", err)
	}
	if len(existing) >= bs.svc.opts.MaxBucketsPerAccount {
		return nil, nil, fmt.Errorf("MAX_BUCKETS_REACHED: limit is %d", bs.svc.opts.MaxBucketsPerAccount)
	}

	now := model.Now()

	// Create or use provided rule set.
	ruleSet := req.RuleSet
	if ruleSet == nil {
		ruleSet = &model.BucketRuleSet{
			RuleSetID:   model.NewID(),
			CreatedAt:   now,
			CreatedBy:   req.PrincipalID,
			Description: fmt.Sprintf("Rule set for %s bucket", req.BucketName),
		}
	}
	if ruleSet.RuleSetID == "" {
		ruleSet.RuleSetID = model.NewID()
		ruleSet.CreatedAt = now
		ruleSet.CreatedBy = req.PrincipalID
	}
	if err := bs.svc.store.InsertBucketRuleSet(ctx, ruleSet); err != nil {
		return nil, nil, fmt.Errorf("insert rule set: %w", err)
	}

	bucketID := model.NewID()
	def := &model.BucketDefinition{
		BucketID:  bucketID,
		AccountID: req.AccountID,
		Currency:  req.Currency.Code,
		IsDefault: false,
		OpenedAt:  now,
		CreatedAt: now,
		CreatedBy: req.PrincipalID,
	}

	verToken, err := bs.svc.chain.Seal(map[string]any{
		"bucket_id":  bucketID,
		"account_id": req.AccountID,
		"currency":   req.Currency.Code,
		"status":     string(model.BucketStatusActive),
		"traits":     req.TypeTraits,
	}, "")
	if err != nil {
		return nil, nil, fmt.Errorf("seal bucket chain: %w", err)
	}

	ver := &model.BucketVersion{
		VersionID: model.NewID(),
		BucketID:  bucketID,
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom:       now,
			StFrom:       now,
			RecordedBy:   req.PrincipalID,
			RecordReason: req.RecordReason,
		},
		BucketName:   req.BucketName,
		BucketStatus: model.BucketStatusActive,
		TypeTraits:   req.TypeTraits,
		RuleSetID:    ruleSet.RuleSetID,
		DisplayOrder: req.DisplayOrder,
		ChainToken:   verToken,
	}

	bal := &model.BucketBalance{
		BalanceID:        model.NewID(),
		BucketID:         bucketID,
		AccountID:        req.AccountID,
		StFrom:           now,
		CurrentBalance:   finance.New(0, req.Currency),
		AvailableBalance: finance.New(0, req.Currency),
		ReservedAmount:   finance.New(0, req.Currency),
		AccruedInterest:  finance.New(0, req.Currency),
		AccruedFees:      finance.New(0, req.Currency),
	}

	if err := bs.svc.store.InsertBucket(ctx, def, ver, bal); err != nil {
		return nil, nil, fmt.Errorf("insert bucket: %w", err)
	}

	event := model.NewEvent(model.EventBucketCreated, bucketID,
		req.PrincipalID, req.CorrelationID, map[string]any{
			"bucket_id":  bucketID,
			"account_id": req.AccountID,
			"currency":   req.Currency.Code,
			"traits":     req.TypeTraits,
		})
	bs.svc.emit(event)

	return def, ver, nil
}

// CloseBucketRequest carries data for closing a non-default bucket.
type CloseBucketRequest struct {
	BucketID       model.ID // bucket to close; must not be the account's Default Bucket
	TargetBucketID model.ID // destination for the residual balance sweep; "" = Default Bucket
	PrincipalID    model.ID // operator or system identity performing the action
	CorrelationID  model.ID // trace ID linking this request to an originating event
	RecordReason   string   // audit note explaining the reason for closing the bucket
}

// CloseBucket closes a non-default bucket. The residual balance is swept to
// the target bucket (or the account's Default Bucket if not specified).
// Same-currency sweeps are posted directly; cross-currency sweeps require FX.
func (bs *bucketService) CloseBucket(ctx context.Context, req CloseBucketRequest) error {
	timeout := timer.After(ctx, bs.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return fmt.Errorf("CloseBucket: %w", errTimeout)
	default:
	}

	// Validate it's not the Default Bucket.
	def, err := bs.svc.store.GetBucketDefinition(ctx, req.BucketID)
	if err != nil {
		return fmt.Errorf("get bucket: %w", err)
	}
	if def.IsDefault {
		return fmt.Errorf("DEFAULT_BUCKET_CHANGE_NOT_PERMITTED: cannot close the default bucket individually")
	}

	// Get current version.
	ver, err := bs.svc.store.CurrentBucketVersion(ctx, req.BucketID)
	if err != nil {
		return fmt.Errorf("get bucket version: %w", err)
	}
	if ver.BucketStatus != model.BucketStatusActive {
		return fmt.Errorf("BUCKET_NOT_ACTIVE: bucket status is %s", ver.BucketStatus)
	}

	// Get current balance.
	bal, err := bs.svc.store.CurrentBucketBalance(ctx, req.BucketID)
	if err != nil {
		return fmt.Errorf("get balance: %w", err)
	}

	now := model.Now()

	// Transition bucket to PENDING_CLOSURE.
	lastVer, _ := bs.svc.store.LastBucketVersion(ctx, req.BucketID)
	priorToken := ""
	if lastVer != nil {
		priorToken = lastVer.ChainToken
	}
	pendingToken, _ := bs.svc.chain.Seal(map[string]any{
		"bucket_id": req.BucketID,
		"status":    string(model.BucketStatusPendingClosure),
	}, priorToken)

	pendingVer := &model.BucketVersion{
		VersionID: model.NewID(),
		BucketID:  req.BucketID,
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom:       now,
			StFrom:       now,
			RecordedBy:   req.PrincipalID,
			RecordReason: req.RecordReason,
		},
		BucketName:          ver.BucketName,
		BucketStatus:        model.BucketStatusPendingClosure,
		TypeTraits:          ver.TypeTraits,
		RuleSetID:           ver.RuleSetID,
		InterestStructureID: ver.InterestStructureID,
		FeeScheduleID:       ver.FeeScheduleID,
		OverdraftConfigID:   ver.OverdraftConfigID,
		DisplayOrder:        ver.DisplayOrder,
		ChainToken:          pendingToken,
	}
	if err := bs.svc.store.CloseBucketVersion(ctx, ver.VersionID, now, now); err != nil {
		return fmt.Errorf("close bucket version: %w", err)
	}
	if err := bs.svc.store.InsertBucketVersion(ctx, pendingVer); err != nil {
		return fmt.Errorf("insert pending version: %w", err)
	}

	// Sweep residual balance to target if non-zero.
	if bal.CurrentBalance.Amount() != 0 {
		targetBucketID := req.TargetBucketID
		if targetBucketID == "" {
			// Default to the account's Default Bucket.
			acct, err := bs.svc.store.GetAccount(ctx, def.AccountID)
			if err != nil {
				return fmt.Errorf("get account for default bucket: %w", err)
			}
			targetBucketID = acct.DefaultBucketID
		}

		targetDef, err := bs.svc.store.GetBucketDefinition(ctx, targetBucketID)
		if err != nil {
			return fmt.Errorf("get target bucket: %w", err)
		}

		if def.Currency != targetDef.Currency {
			// Cross-currency closure: require FX conversion (not implemented in scope).
			return fmt.Errorf("cross-currency bucket closure requires FX conversion; use FXService")
		}

		// Post same-currency sweep.
		_, err = bs.svc.Ledger.PostTransfer(ctx, PostTransferRequest{
			AccountID:     def.AccountID,
			FromBucketID:  req.BucketID,
			ToBucketID:    targetBucketID,
			Amount:        bal.CurrentBalance,
			OriginType:    model.OriginBucketClosureSweep,
			PrincipalID:   req.PrincipalID,
			CorrelationID: req.CorrelationID,
			Narrative:     "Bucket closure sweep to " + targetBucketID,
		})
		if err != nil {
			return fmt.Errorf("closure sweep: %w", err)
		}
	}

	// Mark bucket as CLOSED.
	closedToken, _ := bs.svc.chain.Seal(map[string]any{
		"bucket_id": req.BucketID,
		"status":    string(model.BucketStatusClosed),
	}, pendingToken)
	closedVer := &model.BucketVersion{
		VersionID: model.NewID(),
		BucketID:  req.BucketID,
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom:       now,
			StFrom:       now,
			RecordedBy:   req.PrincipalID,
			RecordReason: "Bucket closed",
		},
		BucketName:   ver.BucketName,
		BucketStatus: model.BucketStatusClosed,
		TypeTraits:   ver.TypeTraits,
		RuleSetID:    ver.RuleSetID,
		DisplayOrder: ver.DisplayOrder,
		ChainToken:   closedToken,
	}
	if err := bs.svc.store.CloseBucketVersion(ctx, pendingVer.VersionID, now, now); err != nil {
		return fmt.Errorf("close pending version: %w", err)
	}
	if err := bs.svc.store.InsertBucketVersion(ctx, closedVer); err != nil {
		return fmt.Errorf("insert closed version: %w", err)
	}

	event := model.NewEvent(model.EventBucketClosed, req.BucketID,
		req.PrincipalID, req.CorrelationID, nil)
	bs.svc.emit(event)
	return nil
}

// GetBalance returns the current balance for a bucket.
func (bs *bucketService) GetBalance(ctx context.Context, bucketID model.ID) (*model.BucketBalance, error) {
	return bs.svc.store.CurrentBucketBalance(ctx, bucketID)
}

// GetDefinition returns a bucket definition.
func (bs *bucketService) GetDefinition(ctx context.Context, bucketID model.ID) (*model.BucketDefinition, error) {
	return bs.svc.store.GetBucketDefinition(ctx, bucketID)
}

// CurrentVersion returns the current bucket version.
func (bs *bucketService) CurrentVersion(ctx context.Context, bucketID model.ID) (*model.BucketVersion, error) {
	return bs.svc.store.CurrentBucketVersion(ctx, bucketID)
}

// ListBuckets returns all bucket definitions for an account.
func (bs *bucketService) ListBuckets(ctx context.Context, accountID model.ID) ([]*model.BucketDefinition, error) {
	return bs.svc.store.AccountBuckets(ctx, accountID)
}

// ─── Validation helpers ───────────────────────────────────────────────────────

var errAccountNotActive = fmt.Errorf("ACCOUNT_NOT_ACTIVE: account is not ACTIVE")

func validateRuleSetForTraits(traits []model.BucketTypeTrait, rs *model.BucketRuleSet) error {
	traitSet := model.HasTraitSet(traits)
	if traitSet[model.TraitNoticePeriod] && rs.WithdrawalNoticeDays == nil {
		return fmt.Errorf("withdrawal_notice_days is mandatory for NOTICE_PERIOD trait")
	}
	if traitSet[model.TraitFixedTerm] {
		if rs.MaturityDate == nil || rs.MaturityDate.IsZero() {
			return fmt.Errorf("maturity_date is mandatory for FIXED_TERM trait")
		}
		if rs.MaturityDate.Before(time.Now()) {
			return fmt.Errorf("maturity_date must be in the future for FIXED_TERM trait")
		}
	}
	if traitSet[model.TraitInvestmentWindow] {
		if rs.InvestmentWindowOpen == nil || rs.InvestmentWindowClose == nil {
			return fmt.Errorf("investment_window_open and investment_window_close are mandatory for INVESTMENT_WINDOW trait")
		}
	}
	if traitSet[model.TraitEscrow] {
		if rs.EscrowPurpose == "" || rs.EscrowReleaseCondition == "" {
			return fmt.Errorf("escrow_purpose and escrow_release_condition are mandatory for ESCROW trait")
		}
	}
	return nil
}
