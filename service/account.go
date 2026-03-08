package service

import (
	"context"
	"fmt"
	"time"

	"gitlab.com/possumco/timer"

	"gitlab.com/possumco/corebanking/model"
)

// accountService is the default implementation of AccountService.
type accountService struct {
	svc *Services
}

// OpenAccountRequest carries the data needed to open a new account.
type OpenAccountRequest struct {
	OwnerIdentityID model.ID // identity that owns and controls this account
	AccountName     string   // human-readable name for the account (e.g. "John Smith — Current")
	ProductCode     string   // institution product code governing the account terms
	AddressID       model.ID // account jurisdiction address (FK → Address)
	EoDConfigID     model.ID // FK → EndOfDayConfig; may be "" if EoD config is assigned later
	Currency        string   // ISO-4217 code; permanently defines the primary currency via the Default Bucket
	PrincipalID     model.ID // operator or system identity performing the action
	CorrelationID   model.ID // trace ID linking this request to an originating event
}

// OpenAccountResult is returned after successful account opening.
type OpenAccountResult struct {
	Account       *model.Account          // newly created immutable account core record
	Version       *model.AccountVersion   // initial account version with PENDING status
	DefaultBucket *model.BucketDefinition // automatically created Default Bucket
	Balance       *model.BucketBalance    // initial zero balance record for the Default Bucket
}

// Open opens a new account with a Default Bucket and initial PENDING status.
// The Default Bucket is created with the TRANSACTIONAL trait only.
// The account transitions to ACTIVE once all KYC usability conditions are met.
func (as *accountService) Open(ctx context.Context, req OpenAccountRequest) (*OpenAccountResult, error) {
	timeout := timer.After(ctx, as.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("Open account: %w", errTimeout)
	default:
	}

	if req.OwnerIdentityID == "" || req.AccountName == "" || req.Currency == "" {
		return nil, fmt.Errorf("owner_identity_id, account_name, and currency are required")
	}

	now := model.Now()

	accountID := model.NewID()

	// Create the Default Bucket first, then link to account.
	ruleSetID := model.NewID()
	ruleSet := &model.BucketRuleSet{
		RuleSetID:   ruleSetID,
		CreatedAt:   now,
		CreatedBy:   req.PrincipalID,
		Description: "Default transactional bucket rules",
	}
	if err := as.svc.store.InsertBucketRuleSet(ctx, ruleSet); err != nil {
		return nil, fmt.Errorf("insert rule set: %w", err)
	}

	bucketID := model.NewID()
	defaultBucket := &model.BucketDefinition{
		BucketID:  bucketID,
		AccountID: accountID,
		Currency:  req.Currency,
		IsDefault: true,
		OpenedAt:  now,
		CreatedAt: now,
		CreatedBy: req.PrincipalID,
	}

	bucketVerToken, err := as.svc.chain.Seal(map[string]any{
		"bucket_id":  bucketID,
		"account_id": accountID,
		"currency":   req.Currency,
		"status":     string(model.BucketStatusActive),
	}, "")
	if err != nil {
		return nil, fmt.Errorf("seal bucket chain: %w", err)
	}

	bucketVer := &model.BucketVersion{
		VersionID: model.NewID(),
		BucketID:  bucketID,
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom:       now,
			StFrom:       now,
			RecordedBy:   req.PrincipalID,
			RecordReason: "Default bucket created at account opening",
		},
		BucketName:   req.AccountName + " (Default)",
		BucketStatus: model.BucketStatusActive,
		TypeTraits:   []model.BucketTypeTrait{model.TraitTransactional},
		RuleSetID:    ruleSetID,
		DisplayOrder: 0,
		ChainToken:   bucketVerToken,
	}

	initialBalance := &model.BucketBalance{
		BalanceID:        model.NewID(),
		BucketID:         bucketID,
		AccountID:        accountID,
		StFrom:           now,
		CurrentBalance:   0,
		AvailableBalance: 0,
		ReservedAmount:   0,
		AccruedInterest:  0,
		AccruedFees:      0,
		Currency:         req.Currency,
	}

	// Build account + first version (bucket already ID-known).
	acctToken, err := as.svc.chain.Seal(map[string]any{
		"account_id": accountID,
		"name":       req.AccountName,
		"status":     string(model.AccountStatusPending),
	}, "")
	if err != nil {
		return nil, fmt.Errorf("seal account chain: %w", err)
	}

	account := &model.Account{
		AccountID:       accountID,
		OwnerIdentityID: req.OwnerIdentityID,
		DefaultBucketID: bucketID,
		OpenedAt:        now,
		CreatedAt:       now,
		CreatedBy:       req.PrincipalID,
	}
	accountVersion := &model.AccountVersion{
		VersionID: model.NewID(),
		AccountID: accountID,
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom:       now,
			StFrom:       now,
			RecordedBy:   req.PrincipalID,
			RecordReason: "Account opened",
		},
		AccountName:   req.AccountName,
		AccountStatus: model.AccountStatusPending,
		AddressID:     req.AddressID,
		ProductCode:   req.ProductCode,
		EoDConfigID:   req.EoDConfigID,
		ChainToken:    acctToken,
	}

	// Insert account → bucket → account_version atomically (FK-safe order).
	if err := as.svc.store.InsertAccountWithDefaultBucket(ctx, account, accountVersion, defaultBucket, bucketVer, initialBalance); err != nil {
		return nil, fmt.Errorf("insert account: %w", err)
	}

	// Create initial BLOCKED usability state until KYC is complete.
	usability := &model.AccountUsabilityState{
		StateID:         model.NewID(),
		AccountID:       accountID,
		ComputedAt:      now,
		UsabilityLevel:  model.UsabilityBlocked,
		BlockingReasons: []string{"KYC_IDENTITY_JURISDICTION_FAILED"},
		StFrom:          now,
	}
	if err := as.svc.store.UpsertAccountUsability(ctx, usability); err != nil {
		return nil, fmt.Errorf("insert usability state: %w", err)
	}

	event := model.NewEvent(model.EventAccountCreated, accountID,
		req.PrincipalID, req.CorrelationID, map[string]any{
			"account_id":        accountID,
			"owner_identity_id": req.OwnerIdentityID,
			"currency":          req.Currency,
		})
	as.svc.emit(event)

	return &OpenAccountResult{
		Account:       account,
		Version:       accountVersion,
		DefaultBucket: defaultBucket,
		Balance:       initialBalance,
	}, nil
}

// ActivateAccount transitions a PENDING account to ACTIVE once KYC conditions are met.
func (as *accountService) ActivateAccount(ctx context.Context, accountID, principalID, correlationID model.ID) error {
	timeout := timer.After(ctx, as.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return fmt.Errorf("ActivateAccount: %w", errTimeout)
	default:
	}

	current, err := as.svc.store.CurrentAccountVersion(ctx, accountID)
	if err != nil {
		return fmt.Errorf("get current version: %w", err)
	}
	if current.AccountStatus != model.AccountStatusPending {
		return fmt.Errorf("account is not PENDING (status: %s)", current.AccountStatus)
	}

	now := model.Now()
	last, _ := as.svc.store.LastAccountVersion(ctx, accountID)
	priorToken := ""
	if last != nil {
		priorToken = last.ChainToken
	}
	token, _ := as.svc.chain.Seal(map[string]any{
		"account_id": accountID,
		"status":     string(model.AccountStatusActive),
	}, priorToken)

	newVer := &model.AccountVersion{
		VersionID: model.NewID(),
		AccountID: accountID,
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom:       now,
			StFrom:       now,
			RecordedBy:   principalID,
			RecordReason: "Account activated after KYC pass",
		},
		AccountName:   current.AccountName,
		AccountStatus: model.AccountStatusActive,
		AddressID:     current.AddressID,
		ProductCode:   current.ProductCode,
		EoDConfigID:   current.EoDConfigID,
		ChainToken:    token,
	}
	if err := as.svc.store.CloseAccountVersion(ctx, current.VersionID, now, now); err != nil {
		return fmt.Errorf("close old version: %w", err)
	}
	if err := as.svc.store.InsertAccountVersion(ctx, newVer); err != nil {
		return fmt.Errorf("insert new version: %w", err)
	}

	// Update usability state to FULL_ACCESS.
	usability := &model.AccountUsabilityState{
		StateID:         model.NewID(),
		AccountID:       accountID,
		ComputedAt:      now,
		UsabilityLevel:  model.UsabilityFull,
		BlockingReasons: nil,
		StFrom:          now,
	}
	if err := as.svc.store.UpsertAccountUsability(ctx, usability); err != nil {
		return fmt.Errorf("update usability: %w", err)
	}

	event := model.NewEvent(model.EventAccountStatusChanged, accountID,
		principalID, correlationID, map[string]any{
			"account_id": accountID,
			"new_status": string(model.AccountStatusActive),
		})
	as.svc.emit(event)
	return nil
}

// SetSweepOptimise updates the SweepOptimise flag on the current account version,
// creating a new version record. When enabled, EoD sweep rules are executed in
// cost-optimal order and the default bucket is protected to cover next-day
// standing-order and direct-debit obligations.
func (as *accountService) SetSweepOptimise(ctx context.Context, accountID model.ID, enabled bool, principalID, correlationID model.ID) error {
	timeout := timer.After(ctx, as.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return fmt.Errorf("SetSweepOptimise: %w", errTimeout)
	default:
	}

	current, err := as.svc.store.CurrentAccountVersion(ctx, accountID)
	if err != nil {
		return fmt.Errorf("get current version: %w", err)
	}

	now := model.Now()
	last, _ := as.svc.store.LastAccountVersion(ctx, accountID)
	priorToken := ""
	if last != nil {
		priorToken = last.ChainToken
	}
	reason := "sweep_optimise disabled"
	if enabled {
		reason = "sweep_optimise enabled"
	}
	token, _ := as.svc.chain.Seal(map[string]any{
		"account_id":     accountID,
		"sweep_optimise": enabled,
	}, priorToken)

	newVer := &model.AccountVersion{
		VersionID: model.NewID(),
		AccountID: accountID,
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom:       now,
			StFrom:       now,
			RecordedBy:   principalID,
			RecordReason: reason,
		},
		AccountName:   current.AccountName,
		AccountStatus: current.AccountStatus,
		AddressID:     current.AddressID,
		ProductCode:   current.ProductCode,
		EoDConfigID:   current.EoDConfigID,
		SweepOptimise: enabled,
		ChainToken:    token,
	}
	if err := as.svc.store.CloseAccountVersion(ctx, current.VersionID, now, now); err != nil {
		return fmt.Errorf("close old version: %w", err)
	}
	return as.svc.store.InsertAccountVersion(ctx, newVer)
}

// CreateStandingOrderRequest carries the data for registering a new standing order.
type CreateStandingOrderRequest struct {
	AccountID       model.ID          // account on which the standing order is registered
	PayeeIdentifier map[string]string // scheme-specific payee fields (e.g. {"sort_code": "…", "account_number": "…"})
	AmountMinor     int64             // payment amount in the currency's minor units
	Currency        string            // ISO-4217 currency code for the payment
	Frequency       model.PaymentFrequency // how often the payment repeats (MONTHLY, QUARTERLY, etc.)
	FirstPayment    time.Time         // date of the first payment
	LastPayment     *time.Time        // date of the final payment; nil means open-ended
	Reference       string            // free-text payment reference presented to the payee (optional)
	PrincipalID     model.ID          // operator or system identity performing the action
	CorrelationID   model.ID          // trace ID linking this request to an originating event
	RecordReason    string            // audit note explaining the reason for creating the order
}

// CreateStandingOrder registers a new standing order on the account.
func (as *accountService) CreateStandingOrder(ctx context.Context, req CreateStandingOrderRequest) (*model.StandingOrder, error) {
	now := model.Now()
	o := &model.StandingOrder{
		OrderID:   model.NewID(),
		AccountID: req.AccountID,
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom:       now,
			StFrom:       now,
			RecordedBy:   req.PrincipalID,
			RecordReason: req.RecordReason,
		},
		PayeeIdentifier: req.PayeeIdentifier,
		AmountMinor:     req.AmountMinor,
		Currency:        req.Currency,
		Frequency:       req.Frequency,
		FirstPayment:    req.FirstPayment,
		LastPayment:     req.LastPayment,
		Reference:       req.Reference,
	}
	if err := as.svc.store.InsertStandingOrder(ctx, o); err != nil {
		return nil, fmt.Errorf("insert standing order: %w", err)
	}
	return o, nil
}

// GetAccount returns the account core record.
func (as *accountService) GetAccount(ctx context.Context, id model.ID) (*model.Account, error) {
	return as.svc.store.GetAccount(ctx, id)
}

// CurrentVersion returns the current account version.
func (as *accountService) CurrentVersion(ctx context.Context, id model.ID) (*model.AccountVersion, error) {
	return as.svc.store.CurrentAccountVersion(ctx, id)
}

// CurrentUsability returns the current usability state for an account.
func (as *accountService) CurrentUsability(ctx context.Context, accountID model.ID) (*model.AccountUsabilityState, error) {
	return as.svc.store.CurrentAccountUsability(ctx, accountID)
}
