package service

import (
	"context"
	"fmt"
	"time"

	"gitlab.com/possumco/finance"
	"gitlab.com/possumco/timer"

	"gitlab.com/possumco/corebanking/model"
)

// accountService is the default implementation of AccountService.
type accountService struct {
	svc *Services
}

// OpenAccountRequest carries the data needed to open a new account.
type OpenAccountRequest struct {
	OwnerIdentityIDs []model.ID          // identities that own this account
	OwnershipType    model.OwnershipType // SOLE, JOINT, or MULTIPLE; defaults to SOLE if zero
	AccountName      string              // human-readable name (e.g. "John Smith — Current")
	ProductCode      string              // institution product code
	AddressID        model.ID            // account jurisdiction address (FK → Address)
	EoDConfigID      model.ID            // FK → EndOfDayConfig; may be "" if assigned later
	Currency         finance.Currency    // permanently defines the primary currency
	PrincipalID      model.ID            // operator or system identity performing the action
	CorrelationID    model.ID            // trace ID
}

// OpenAccountResult is returned after successful account opening.
type OpenAccountResult struct {
	Account       *model.Account          // newly created immutable account core record
	Version       *model.AccountVersion   // initial account version with PENDING status
	DefaultBucket *model.BucketDefinition // automatically created Default Bucket
	Balance       *model.BucketBalance    // initial zero balance record for the Default Bucket
}

// CloseAccountRequest carries data needed to close an account.
type CloseAccountRequest struct {
	AccountID              model.ID // account to close
	InitiatedByOwnerID     model.ID // must be a current owner
	PrincipalID            model.ID // executing actor
	CorrelationID          model.ID
	CloseReason            string
	ResidualFundsAccountID model.ID // external account to receive residual funds
}

// ChangeOwnersRequest carries data needed to add/remove owners on a MULTIPLE account.
type ChangeOwnersRequest struct {
	AccountID          model.ID   // must be a MULTIPLE account
	AddIdentityIDs     []model.ID // identities to add; each must not already be an owner
	RemoveIdentityIDs  []model.ID // identities to remove; each must be a current owner
	InitiatedByOwnerID model.ID   // must be a current owner; must not appear in either list
	PrincipalID        model.ID   // executing actor (may be support staff)
	CorrelationID      model.ID
	ChangeReason       string
}

// Open opens a new account with a Default Bucket and initial PENDING status.
func (as *accountService) Open(ctx context.Context, req OpenAccountRequest) (*OpenAccountResult, error) {
	timeout := timer.After(ctx, as.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("Open account: %w", errTimeout)
	default:
	}

	// Default ownership type.
	ownershipType := req.OwnershipType
	if ownershipType == "" {
		ownershipType = model.OwnershipSole
	}

	// Validate owner list against ownership type.
	if len(req.OwnerIdentityIDs) == 0 {
		return nil, fmt.Errorf("at least one owner identity ID is required")
	}
	switch ownershipType {
	case model.OwnershipSole:
		if len(req.OwnerIdentityIDs) != 1 {
			return nil, fmt.Errorf("SOLE account requires exactly 1 owner, got %d", len(req.OwnerIdentityIDs))
		}
	case model.OwnershipJoint:
		if len(req.OwnerIdentityIDs) != 2 {
			return nil, fmt.Errorf("JOINT account requires exactly 2 owners, got %d", len(req.OwnerIdentityIDs))
		}
	case model.OwnershipMultiple:
		if len(req.OwnerIdentityIDs) < 1 {
			return nil, fmt.Errorf("MULTIPLE account requires at least 1 owner")
		}
	default:
		return nil, fmt.Errorf("unknown ownership type: %s", ownershipType)
	}
	// Check for duplicates and empty IDs.
	seen := make(map[model.ID]bool)
	for _, id := range req.OwnerIdentityIDs {
		if id == "" {
			return nil, fmt.Errorf("owner identity IDs must not be empty")
		}
		if seen[id] {
			return nil, fmt.Errorf("duplicate owner identity ID: %s", id)
		}
		seen[id] = true
	}
	if req.AccountName == "" || !req.Currency.IsValid() {
		return nil, fmt.Errorf("account_name and currency are required")
	}

	now := model.Now()
	accountID := model.NewID()

	// Create the Default Bucket.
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
		Currency:  req.Currency.Code,
		IsDefault: true,
		OpenedAt:  now,
		CreatedAt: now,
		CreatedBy: req.PrincipalID,
	}

	bucketVerToken, err := as.svc.chain.Seal(map[string]any{
		"bucket_id":  bucketID,
		"account_id": accountID,
		"currency":   req.Currency.Code,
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
		CurrentBalance:   finance.New(0, req.Currency),
		AvailableBalance: finance.New(0, req.Currency),
		ReservedAmount:   finance.New(0, req.Currency),
		AccruedInterest:  finance.New(0, req.Currency),
		AccruedFees:      finance.New(0, req.Currency),
	}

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
		OwnershipType:   ownershipType,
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

	// Build owner records.
	owners := make([]*model.AccountOwner, len(req.OwnerIdentityIDs))
	for i, ownerID := range req.OwnerIdentityIDs {
		owners[i] = &model.AccountOwner{
			OwnerRecordID:         model.NewID(),
			AccountID:             accountID,
			IdentityID:            ownerID,
			StFrom:                now,
			AddInitiatedByOwnerID: "", // system open
			AddedBy:               req.PrincipalID,
			AddReason:             "Account opened",
		}
	}

	if err := as.svc.store.InsertAccountWithDefaultBucket(ctx, account, accountVersion, owners, defaultBucket, bucketVer, initialBalance); err != nil {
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
			"account_id":     accountID,
			"ownership_type": string(ownershipType),
			"owner_ids":      req.OwnerIdentityIDs,
			"currency":       req.Currency.Code,
		})
	as.svc.emit(event)

	return &OpenAccountResult{
		Account:       account,
		Version:       accountVersion,
		DefaultBucket: defaultBucket,
		Balance:       initialBalance,
	}, nil
}

// ActivateAccount transitions a PENDING account to ACTIVE.
// For SOLE accounts, usability is forced to FULL_ACCESS.
// For JOINT/MULTIPLE accounts, usability is derived from KYC state of all owners.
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

	acct, err := as.svc.store.GetAccount(ctx, accountID)
	if err != nil {
		return fmt.Errorf("get account: %w", err)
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

	if acct.OwnershipType == model.OwnershipSole {
		// SOLE: force FULL_ACCESS directly (existing behaviour).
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
	} else {
		// JOINT/MULTIPLE: derive from actual KYC state of all owners.
		if err := as.svc.KYC.RecomputeUsability(ctx, accountID, principalID); err != nil {
			return fmt.Errorf("recompute usability: %w", err)
		}
	}

	event := model.NewEvent(model.EventAccountStatusChanged, accountID,
		principalID, correlationID, map[string]any{
			"account_id": accountID,
			"new_status": string(model.AccountStatusActive),
		})
	as.svc.emit(event)
	return nil
}

// CloseAccount permanently closes an account.
func (as *accountService) CloseAccount(ctx context.Context, req CloseAccountRequest) error {
	timeout := timer.After(ctx, as.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return fmt.Errorf("CloseAccount: %w", errTimeout)
	default:
	}

	if req.ResidualFundsAccountID == "" {
		return fmt.Errorf("residual_funds_account_id is required")
	}

	current, err := as.svc.store.CurrentAccountVersion(ctx, req.AccountID)
	if err != nil {
		return fmt.Errorf("get current version: %w", err)
	}
	switch current.AccountStatus {
	case model.AccountStatusClosed:
		return fmt.Errorf("account is already CLOSED")
	case model.AccountStatusPending, model.AccountStatusActive,
		model.AccountStatusRestricted, model.AccountStatusDormant:
		// OK to close
	default:
		return fmt.Errorf("cannot close account in status: %s", current.AccountStatus)
	}

	owners, err := as.svc.store.CurrentAccountOwners(ctx, req.AccountID)
	if err != nil {
		return fmt.Errorf("get owners: %w", err)
	}
	initiatorIsOwner := false
	for _, o := range owners {
		if o.IdentityID == req.InitiatedByOwnerID {
			initiatorIsOwner = true
			break
		}
	}
	if !initiatorIsOwner {
		return fmt.Errorf("initiator is not a current owner of the account")
	}

	now := model.Now()
	last, _ := as.svc.store.LastAccountVersion(ctx, req.AccountID)
	priorToken := ""
	if last != nil {
		priorToken = last.ChainToken
	}
	token, _ := as.svc.chain.Seal(map[string]any{
		"account_id": req.AccountID,
		"status":     string(model.AccountStatusClosed),
	}, priorToken)

	newVer := &model.AccountVersion{
		VersionID: model.NewID(),
		AccountID: req.AccountID,
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom:       now,
			StFrom:       now,
			RecordedBy:   req.PrincipalID,
			RecordReason: req.CloseReason,
		},
		AccountName:            current.AccountName,
		AccountStatus:          model.AccountStatusClosed,
		AddressID:              current.AddressID,
		ProductCode:            current.ProductCode,
		EoDConfigID:            current.EoDConfigID,
		ClosedAt:               &now,
		ResidualFundsAccountID: req.ResidualFundsAccountID,
		ChainToken:             token,
	}

	// Close all owner records.
	for _, o := range owners {
		if err := as.svc.store.CloseAccountOwner(ctx, o.OwnerRecordID, now,
			req.InitiatedByOwnerID, req.PrincipalID, req.CloseReason); err != nil {
			return fmt.Errorf("close owner record: %w", err)
		}
	}

	if err := as.svc.store.CloseAccountVersion(ctx, current.VersionID, now, now); err != nil {
		return fmt.Errorf("close account version: %w", err)
	}
	if err := as.svc.store.InsertAccountVersion(ctx, newVer); err != nil {
		return fmt.Errorf("insert closed version: %w", err)
	}

	event := model.NewEvent(model.EventAccountClosed, req.AccountID,
		req.PrincipalID, req.CorrelationID, map[string]any{
			"account_id":                req.AccountID,
			"residual_funds_account_id": req.ResidualFundsAccountID,
		})
	as.svc.emit(event)
	return nil
}

// ChangeOwners atomically adds and/or removes owners on a MULTIPLE account.
func (as *accountService) ChangeOwners(ctx context.Context, req ChangeOwnersRequest) error {
	timeout := timer.After(ctx, as.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return fmt.Errorf("ChangeOwners: %w", errTimeout)
	default:
	}

	if len(req.AddIdentityIDs) == 0 && len(req.RemoveIdentityIDs) == 0 {
		return fmt.Errorf("at least one of AddIdentityIDs or RemoveIdentityIDs must be non-empty")
	}

	acct, err := as.svc.store.GetAccount(ctx, req.AccountID)
	if err != nil {
		return fmt.Errorf("get account: %w", err)
	}
	if acct.OwnershipType != model.OwnershipMultiple {
		return fmt.Errorf("ChangeOwners is only permitted on MULTIPLE accounts")
	}

	// Validate: initiator must not appear in the add list (cannot add themselves).
	for _, id := range req.AddIdentityIDs {
		if id == req.InitiatedByOwnerID {
			return fmt.Errorf("InitiatedByOwnerID must not appear in AddIdentityIDs")
		}
	}

	// Validate: no identity may appear in both add and remove lists.
	removeSet := make(map[model.ID]struct{}, len(req.RemoveIdentityIDs))
	for _, id := range req.RemoveIdentityIDs {
		removeSet[id] = struct{}{}
	}
	for _, id := range req.AddIdentityIDs {
		if _, inRemove := removeSet[id]; inRemove {
			return fmt.Errorf("identity %s appears in both AddIdentityIDs and RemoveIdentityIDs", id)
		}
	}

	now := model.Now()

	// Fetch current owners.
	owners, err := as.svc.store.CurrentAccountOwners(ctx, req.AccountID)
	if err != nil {
		return fmt.Errorf("get owners: %w", err)
	}

	// Verify initiator is a current owner.
	initiatorIsOwner := false
	ownerByID := make(map[model.ID]*model.AccountOwner)
	for _, o := range owners {
		ownerByID[o.IdentityID] = o
		if o.IdentityID == req.InitiatedByOwnerID {
			initiatorIsOwner = true
		}
	}
	if !initiatorIsOwner {
		return fmt.Errorf("InitiatedByOwnerID is not a current owner")
	}

	// Verify removes are current owners.
	for _, id := range req.RemoveIdentityIDs {
		if _, ok := ownerByID[id]; !ok {
			return fmt.Errorf("identity %s is not a current owner (cannot remove)", id)
		}
	}

	// Verify minimum owners after changes.
	resultCount := len(owners) - len(req.RemoveIdentityIDs) + len(req.AddIdentityIDs)
	if resultCount < 1 {
		return fmt.Errorf("change would remove all owners")
	}

	// Verify adds are not already owners.
	for _, id := range req.AddIdentityIDs {
		if _, ok := ownerByID[id]; ok {
			return fmt.Errorf("identity %s is already a current owner (cannot add again)", id)
		}
	}

	// Execute removes.
	var removedIDs []model.ID
	for _, id := range req.RemoveIdentityIDs {
		o := ownerByID[id]
		if err := as.svc.store.CloseAccountOwner(ctx, o.OwnerRecordID, now,
			req.InitiatedByOwnerID, req.PrincipalID, req.ChangeReason); err != nil {
			return fmt.Errorf("close owner %s: %w", id, err)
		}
		removedIDs = append(removedIDs, id)
	}

	// Execute adds.
	var addedIDs []model.ID
	for _, id := range req.AddIdentityIDs {
		ao := &model.AccountOwner{
			OwnerRecordID:         model.NewID(),
			AccountID:             req.AccountID,
			IdentityID:            id,
			StFrom:                now,
			AddInitiatedByOwnerID: req.InitiatedByOwnerID,
			AddedBy:               req.PrincipalID,
			AddReason:             req.ChangeReason,
		}
		if err := as.svc.store.InsertAccountOwner(ctx, ao); err != nil {
			return fmt.Errorf("add owner %s: %w", id, err)
		}
		addedIDs = append(addedIDs, id)
	}

	// Recompute usability.
	if err := as.svc.KYC.RecomputeUsability(ctx, req.AccountID, req.PrincipalID); err != nil {
		return fmt.Errorf("recompute usability: %w", err)
	}

	// Emit events.
	for _, id := range removedIDs {
		event := model.NewEvent(model.EventAccountOwnerRemoved, req.AccountID,
			req.PrincipalID, req.CorrelationID, map[string]any{
				"account_id":  req.AccountID,
				"identity_id": id,
			})
		as.svc.emit(event)
	}
	for _, id := range addedIDs {
		event := model.NewEvent(model.EventAccountOwnerAdded, req.AccountID,
			req.PrincipalID, req.CorrelationID, map[string]any{
				"account_id":  req.AccountID,
				"identity_id": id,
			})
		as.svc.emit(event)
	}

	return nil
}

// CurrentOwners returns the current active owners of an account.
func (as *accountService) CurrentOwners(ctx context.Context, accountID model.ID) ([]*model.AccountOwner, error) {
	return as.svc.store.CurrentAccountOwners(ctx, accountID)
}

// SetSweepOptimise updates the SweepOptimise flag on the current account version.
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
	PayeeIdentifier map[string]string // scheme-specific payee fields
	AmountMinor     int64             // payment amount in the currency's minor units
	Currency        finance.Currency  // currency of the payment
	Frequency       model.PaymentFrequency
	FirstPayment    time.Time
	LastPayment     *time.Time
	Reference       string
	PrincipalID     model.ID
	CorrelationID   model.ID
	RecordReason    string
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
		Currency:        req.Currency.Code,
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
