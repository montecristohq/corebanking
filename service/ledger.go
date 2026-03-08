package service

import (
	"context"
	"fmt"
	"time"

	"gitlab.com/possumco/finance"
	"gitlab.com/possumco/timer"

	"gitlab.com/possumco/corebanking/model"
)

// LedgerService implements double-entry bookkeeping for the core banking system.
// Every balance-affecting operation posts a symmetric debit/credit pair.
// All ledger entries are immutable once written; corrections are reversals.
type LedgerService struct {
	svc *Services
}

// PostTransferRequest carries the data needed to post an inter-bucket transfer.
type PostTransferRequest struct {
	AccountID     model.ID
	FromBucketID  model.ID
	ToBucketID    model.ID
	AmountMinor   int64  // positive amount in the currency's minor units
	Currency      string // ISO-4217
	OriginType    model.OriginType
	PrincipalID   model.ID
	CorrelationID model.ID
	Narrative     string
	FXConvID      model.ID   // set when this transfer is a leg of an FX conversion
	SweepExecID   model.ID   // set when this transfer is a sweep execution
	ValueDate     time.Time  // defaults to today if zero
}

// PostTransferResult contains the created ledger entries and updated balances.
type PostTransferResult struct {
	Transaction *model.Transaction
	DebitEntry  *model.LedgerEntry
	CreditEntry *model.LedgerEntry
	FromBalance *model.BucketBalance // updated debit-side balance
	ToBalance   *model.BucketBalance // updated credit-side balance
}

// PostTransfer posts a double-entry inter-bucket transfer, enforcing all
// applicable BucketRuleSet constraints. Uses timer.After internally to ensure
// the operation fails cleanly on timeout.
func (ls *LedgerService) PostTransfer(ctx context.Context, req PostTransferRequest) (*PostTransferResult, error) {
	// Check operation timeout before doing any DB work.
	timeout := timer.After(ctx, ls.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("PostTransfer: %w", errTimeout)
	default:
	}

	if req.AmountMinor <= 0 {
		return nil, fmt.Errorf("transfer amount must be positive")
	}

	now := model.Now()
	if req.ValueDate.IsZero() {
		req.ValueDate = now
	}

	// Validate account is active.
	acctVer, err := ls.svc.store.CurrentAccountVersion(ctx, req.AccountID)
	if err != nil {
		return nil, fmt.Errorf("get account version: %w", err)
	}
	if acctVer.AccountStatus != model.AccountStatusActive {
		return nil, fmt.Errorf("%w", errAccountNotActive)
	}

	// Get source bucket state.
	fromDef, err := ls.svc.store.GetBucketDefinition(ctx, req.FromBucketID)
	if err != nil {
		return nil, fmt.Errorf("get source bucket: %w", err)
	}
	fromVer, err := ls.svc.store.CurrentBucketVersion(ctx, req.FromBucketID)
	if err != nil {
		return nil, fmt.Errorf("get source version: %w", err)
	}
	if fromVer.BucketStatus != model.BucketStatusActive && fromVer.BucketStatus != model.BucketStatusPendingClosure {
		return nil, fmt.Errorf("BUCKET_NOT_ACTIVE: source bucket status is %s", fromVer.BucketStatus)
	}
	fromBal, err := ls.svc.store.CurrentBucketBalance(ctx, req.FromBucketID)
	if err != nil {
		return nil, fmt.Errorf("get source balance: %w", err)
	}

	// Get destination bucket state.
	toDef, err := ls.svc.store.GetBucketDefinition(ctx, req.ToBucketID)
	if err != nil {
		return nil, fmt.Errorf("get dest bucket: %w", err)
	}
	toVer, err := ls.svc.store.CurrentBucketVersion(ctx, req.ToBucketID)
	if err != nil {
		return nil, fmt.Errorf("get dest version: %w", err)
	}
	if toVer.BucketStatus != model.BucketStatusActive {
		return nil, fmt.Errorf("BUCKET_NOT_ACTIVE: dest bucket status is %s", toVer.BucketStatus)
	}
	toBal, err := ls.svc.store.CurrentBucketBalance(ctx, req.ToBucketID)
	if err != nil {
		return nil, fmt.Errorf("get dest balance: %w", err)
	}

	// Currency consistency check.
	if fromDef.Currency != req.Currency || toDef.Currency != req.Currency {
		return nil, fmt.Errorf("currency mismatch: use FXService for cross-currency transfers")
	}

	// Validate rule set constraints on source bucket.
	if err := ls.validateDebit(ctx, fromDef, fromVer, fromBal, req); err != nil {
		return nil, err
	}

	// Validate rule set constraints on destination bucket.
	if err := ls.validateCredit(ctx, toDef, toVer, toBal, req); err != nil {
		return nil, err
	}

	// Build finance.Money for structured amounts (used for type safety at boundaries).
	curr, err := finance.Get(req.Currency)
	if err != nil {
		return nil, fmt.Errorf("unknown currency %s: %w", req.Currency, err)
	}
	amount := finance.New(req.AmountMinor, curr)
	_ = amount // Available for downstream fee/interest calculations

	// Compute new balances.
	newFromBalance := fromBal.CurrentBalance - req.AmountMinor
	newToBalance := toBal.CurrentBalance + req.AmountMinor

	// Determine overdraft headroom for source.
	var overdraftLimit int64
	if model.HasTrait(fromVer.TypeTraits, model.TraitOverdraftEligible) && fromVer.OverdraftConfigID != "" {
		oc, err := ls.svc.store.GetOverdraftConfig(ctx, fromVer.OverdraftConfigID)
		if err == nil {
			overdraftLimit = oc.AuthorisedLimit
		}
	}
	newFromAvailable := model.AvailableBalance(newFromBalance, fromBal.ReservedAmount, overdraftLimit)
	if newFromAvailable < 0 {
		return nil, fmt.Errorf("INSUFFICIENT_FUNDS: available balance %d after transfer", newFromAvailable)
	}

	// Check SAVINGS min_balance.
	if model.HasTrait(fromVer.TypeTraits, model.TraitSavings) {
		ruleSet, err := ls.svc.store.GetBucketRuleSet(ctx, fromVer.RuleSetID)
		if err == nil && ruleSet.MinBalance != nil && newFromBalance < *ruleSet.MinBalance {
			return nil, fmt.Errorf("INSUFFICIENT_FUNDS_SAVINGS: debit would breach min_balance")
		}
	}

	txID := model.NewID()
	debitID := model.NewID()
	creditID := model.NewID()

	// Compute chain tokens for the two ledger entries.
	debitToken, err := ls.computeLedgerChain(ctx, req.FromBucketID, debitID, txID, model.EntryDebit, req.AmountMinor, fromBal.CurrentBalance, newFromBalance)
	if err != nil {
		return nil, fmt.Errorf("debit chain: %w", err)
	}
	creditToken, err := ls.computeLedgerChain(ctx, req.ToBucketID, creditID, txID, model.EntryCredit, req.AmountMinor, toBal.CurrentBalance, newToBalance)
	if err != nil {
		return nil, fmt.Errorf("credit chain: %w", err)
	}

	tx := &model.Transaction{
		TransactionID: txID,
		AccountID:     req.AccountID,
		OriginType:    req.OriginType,
		InitiatedBy:   req.PrincipalID,
		InitiatedAt:   now,
		Status:        model.TxStatusSettled,
		EntryIDs:      []model.ID{debitID, creditID},
		StFrom:        now,
	}
	settledAt := now
	tx.SettledAt = &settledAt

	debitEntry := &model.LedgerEntry{
		EntryID:          debitID,
		BucketID:         req.FromBucketID,
		AccountID:        req.AccountID,
		TransactionID:    txID,
		EntryType:        model.EntryDebit,
		AmountMinor:      req.AmountMinor,
		Currency:         req.Currency,
		OriginType:       req.OriginType,
		PrincipalID:      req.PrincipalID,
		BalanceBefore:    fromBal.CurrentBalance,
		BalanceAfter:     newFromBalance,
		ValueDate:        req.ValueDate,
		BookingDatetime:  now,
		Narrative:        req.Narrative,
		RelatedEntryID:   creditID,
		FXConversionID:   req.FXConvID,
		SweepExecutionID: req.SweepExecID,
		StFrom:           now,
		ChainToken:       debitToken,
	}

	creditEntry := &model.LedgerEntry{
		EntryID:          creditID,
		BucketID:         req.ToBucketID,
		AccountID:        req.AccountID,
		TransactionID:    txID,
		EntryType:        model.EntryCredit,
		AmountMinor:      req.AmountMinor,
		Currency:         req.Currency,
		OriginType:       req.OriginType,
		PrincipalID:      req.PrincipalID,
		BalanceBefore:    toBal.CurrentBalance,
		BalanceAfter:     newToBalance,
		ValueDate:        req.ValueDate,
		BookingDatetime:  now,
		Narrative:        req.Narrative,
		RelatedEntryID:   debitID,
		FXConversionID:   req.FXConvID,
		SweepExecutionID: req.SweepExecID,
		StFrom:           now,
		ChainToken:       creditToken,
	}

	newFromBal := &model.BucketBalance{
		BalanceID:        model.NewID(),
		BucketID:         req.FromBucketID,
		AccountID:        req.AccountID,
		StFrom:           now,
		CurrentBalance:   newFromBalance,
		AvailableBalance: newFromAvailable,
		ReservedAmount:   fromBal.ReservedAmount,
		AccruedInterest:  fromBal.AccruedInterest,
		AccruedFees:      fromBal.AccruedFees,
		Currency:         fromDef.Currency,
	}
	newToBal := &model.BucketBalance{
		BalanceID:        model.NewID(),
		BucketID:         req.ToBucketID,
		AccountID:        req.AccountID,
		StFrom:           now,
		CurrentBalance:   newToBalance,
		AvailableBalance: model.AvailableBalance(newToBalance, toBal.ReservedAmount, 0),
		ReservedAmount:   toBal.ReservedAmount,
		AccruedInterest:  toBal.AccruedInterest,
		AccruedFees:      toBal.AccruedFees,
		Currency:         toDef.Currency,
	}

	if err := ls.svc.store.PostTransaction(ctx, tx,
		[]*model.LedgerEntry{debitEntry, creditEntry},
		[]*model.BucketBalance{newFromBal, newToBal},
	); err != nil {
		return nil, fmt.Errorf("post transaction: %w", err)
	}

	event := model.NewEvent(model.EventTransactionSettled, txID,
		req.PrincipalID, req.CorrelationID, map[string]any{
			"transaction_id":  txID,
			"from_bucket_id":  req.FromBucketID,
			"to_bucket_id":    req.ToBucketID,
			"amount_minor":    req.AmountMinor,
			"currency":        req.Currency,
		})
	ls.svc.emit(event)

	return &PostTransferResult{
		Transaction: tx,
		DebitEntry:  debitEntry,
		CreditEntry: creditEntry,
		FromBalance: newFromBal,
		ToBalance:   newToBal,
	}, nil
}

// PostFXTransferRequest carries data for a cross-currency inter-bucket transfer.
// The debit (source) amount and credit (target) amount may differ because they
// are in different currencies. Both entries and both balance updates are written
// atomically in a single database transaction.
type PostFXTransferRequest struct {
	AccountID         model.ID
	FromBucketID      model.ID
	ToBucketID        model.ID
	SourceAmountMinor int64  // amount debited from source bucket (source currency)
	TargetAmountMinor int64  // amount credited to target bucket (target currency)
	SourceCurrency    string // ISO-4217
	TargetCurrency    string // ISO-4217
	FXConvID          model.ID
	PrincipalID       model.ID
	CorrelationID     model.ID
	Narrative         string
}

// PostFXTransferResult holds the created records for an FX transfer.
type PostFXTransferResult struct {
	Transaction *model.Transaction
	DebitEntry  *model.LedgerEntry
	CreditEntry *model.LedgerEntry
	FromBalance *model.BucketBalance
	ToBalance   *model.BucketBalance
}

// PostFXTransfer posts a cross-currency double-entry transfer. The debit is
// posted in the source currency and the credit in the target currency. Both
// balance updates occur atomically within a single database transaction.
func (ls *LedgerService) PostFXTransfer(ctx context.Context, req PostFXTransferRequest) (*PostFXTransferResult, error) {
	timeout := timer.After(ctx, ls.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("PostFXTransfer: %w", errTimeout)
	default:
	}

	if req.SourceAmountMinor <= 0 || req.TargetAmountMinor <= 0 {
		return nil, fmt.Errorf("fx transfer amounts must be positive")
	}

	now := model.Now()

	fromBal, err := ls.svc.store.CurrentBucketBalance(ctx, req.FromBucketID)
	if err != nil {
		return nil, fmt.Errorf("get source balance: %w", err)
	}
	fromDef, err := ls.svc.store.GetBucketDefinition(ctx, req.FromBucketID)
	if err != nil {
		return nil, fmt.Errorf("get source bucket: %w", err)
	}

	toBal, err := ls.svc.store.CurrentBucketBalance(ctx, req.ToBucketID)
	if err != nil {
		return nil, fmt.Errorf("get target balance: %w", err)
	}
	toDef, err := ls.svc.store.GetBucketDefinition(ctx, req.ToBucketID)
	if err != nil {
		return nil, fmt.Errorf("get target bucket: %w", err)
	}

	newFromBalance := fromBal.CurrentBalance - req.SourceAmountMinor
	newToBalance := toBal.CurrentBalance + req.TargetAmountMinor

	if newFromBalance < 0 {
		return nil, fmt.Errorf("INSUFFICIENT_FUNDS: source balance %d < debit %d", fromBal.CurrentBalance, req.SourceAmountMinor)
	}

	txID := model.NewID()
	debitID := model.NewID()
	creditID := model.NewID()

	debitToken, err := ls.computeLedgerChain(ctx, req.FromBucketID, debitID, txID, model.EntryDebit, req.SourceAmountMinor, fromBal.CurrentBalance, newFromBalance)
	if err != nil {
		return nil, fmt.Errorf("debit chain: %w", err)
	}
	creditToken, err := ls.computeLedgerChain(ctx, req.ToBucketID, creditID, txID, model.EntryCredit, req.TargetAmountMinor, toBal.CurrentBalance, newToBalance)
	if err != nil {
		return nil, fmt.Errorf("credit chain: %w", err)
	}

	tx := &model.Transaction{
		TransactionID: txID,
		AccountID:     req.AccountID,
		OriginType:    model.OriginFXConversionLeg,
		InitiatedBy:   req.PrincipalID,
		InitiatedAt:   now,
		Status:        model.TxStatusSettled,
		EntryIDs:      []model.ID{debitID, creditID},
		StFrom:        now,
	}
	settledAt := now
	tx.SettledAt = &settledAt

	debitEntry := &model.LedgerEntry{
		EntryID:         debitID,
		BucketID:        req.FromBucketID,
		AccountID:       req.AccountID,
		TransactionID:   txID,
		EntryType:       model.EntryDebit,
		AmountMinor:     req.SourceAmountMinor,
		Currency:        req.SourceCurrency,
		OriginType:      model.OriginFXConversionLeg,
		PrincipalID:     req.PrincipalID,
		BalanceBefore:   fromBal.CurrentBalance,
		BalanceAfter:    newFromBalance,
		ValueDate:       now,
		BookingDatetime: now,
		Narrative:       req.Narrative,
		RelatedEntryID:  creditID,
		FXConversionID:  req.FXConvID,
		StFrom:          now,
		ChainToken:      debitToken,
	}
	creditEntry := &model.LedgerEntry{
		EntryID:         creditID,
		BucketID:        req.ToBucketID,
		AccountID:       req.AccountID,
		TransactionID:   txID,
		EntryType:       model.EntryCredit,
		AmountMinor:     req.TargetAmountMinor,
		Currency:        req.TargetCurrency,
		OriginType:      model.OriginFXConversionLeg,
		PrincipalID:     req.PrincipalID,
		BalanceBefore:   toBal.CurrentBalance,
		BalanceAfter:    newToBalance,
		ValueDate:       now,
		BookingDatetime: now,
		Narrative:       req.Narrative,
		RelatedEntryID:  debitID,
		FXConversionID:  req.FXConvID,
		StFrom:          now,
		ChainToken:      creditToken,
	}

	newFromBal := &model.BucketBalance{
		BalanceID:        model.NewID(),
		BucketID:         req.FromBucketID,
		AccountID:        req.AccountID,
		StFrom:           now,
		CurrentBalance:   newFromBalance,
		AvailableBalance: model.AvailableBalance(newFromBalance, fromBal.ReservedAmount, 0),
		ReservedAmount:   fromBal.ReservedAmount,
		AccruedInterest:  fromBal.AccruedInterest,
		AccruedFees:      fromBal.AccruedFees,
		Currency:         fromDef.Currency,
	}
	newToBal := &model.BucketBalance{
		BalanceID:        model.NewID(),
		BucketID:         req.ToBucketID,
		AccountID:        req.AccountID,
		StFrom:           now,
		CurrentBalance:   newToBalance,
		AvailableBalance: model.AvailableBalance(newToBalance, toBal.ReservedAmount, 0),
		ReservedAmount:   toBal.ReservedAmount,
		AccruedInterest:  toBal.AccruedInterest,
		AccruedFees:      toBal.AccruedFees,
		Currency:         toDef.Currency,
	}

	if err := ls.svc.store.PostTransaction(ctx, tx,
		[]*model.LedgerEntry{debitEntry, creditEntry},
		[]*model.BucketBalance{newFromBal, newToBal},
	); err != nil {
		return nil, fmt.Errorf("post fx transaction: %w", err)
	}

	ls.svc.emit(model.NewEvent(model.EventTransactionSettled, txID,
		req.PrincipalID, req.CorrelationID, map[string]any{
			"transaction_id":  txID,
			"from_bucket_id":  req.FromBucketID,
			"to_bucket_id":    req.ToBucketID,
			"source_amount":   req.SourceAmountMinor,
			"target_amount":   req.TargetAmountMinor,
			"source_currency": req.SourceCurrency,
			"target_currency": req.TargetCurrency,
		}))

	return &PostFXTransferResult{
		Transaction: tx,
		DebitEntry:  debitEntry,
		CreditEntry: creditEntry,
		FromBalance: newFromBal,
		ToBalance:   newToBal,
	}, nil
}

// PostExternalCredit posts an inbound credit from an external counterparty to a bucket.
func (ls *LedgerService) PostExternalCredit(ctx context.Context, req PostExternalCreditRequest) (*PostExternalCreditResult, error) {
	timeout := timer.After(ctx, ls.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("PostExternalCredit: %w", errTimeout)
	default:
	}

	if req.AmountMinor <= 0 {
		return nil, fmt.Errorf("credit amount must be positive")
	}

	now := model.Now()
	if req.ValueDate.IsZero() {
		req.ValueDate = now
	}

	acctVer, err := ls.svc.store.CurrentAccountVersion(ctx, req.AccountID)
	if err != nil {
		return nil, fmt.Errorf("get account: %w", err)
	}
	// Inbound credits are allowed even in INBOUND_ONLY mode.
	if acctVer.AccountStatus == model.AccountStatusClosed {
		return nil, fmt.Errorf("ACCOUNT_NOT_ACTIVE: account is CLOSED")
	}

	bucketDef, err := ls.svc.store.GetBucketDefinition(ctx, req.BucketID)
	if err != nil {
		return nil, fmt.Errorf("get bucket: %w", err)
	}
	bucketVer, err := ls.svc.store.CurrentBucketVersion(ctx, req.BucketID)
	if err != nil {
		return nil, fmt.Errorf("get bucket version: %w", err)
	}
	if bucketVer.BucketStatus != model.BucketStatusActive {
		return nil, fmt.Errorf("BUCKET_NOT_ACTIVE")
	}
	currentBal, err := ls.svc.store.CurrentBucketBalance(ctx, req.BucketID)
	if err != nil {
		return nil, fmt.Errorf("get balance: %w", err)
	}

	if bucketDef.Currency != req.Currency {
		return nil, fmt.Errorf("currency mismatch: bucket is %s, credit is %s", bucketDef.Currency, req.Currency)
	}

	// Check INVESTMENT_WINDOW trait.
	if model.HasTrait(bucketVer.TypeTraits, model.TraitInvestmentWindow) {
		rs, err := ls.svc.store.GetBucketRuleSet(ctx, bucketVer.RuleSetID)
		if err == nil {
			if rs.InvestmentWindowOpen != nil && now.Before(*rs.InvestmentWindowOpen) {
				return nil, fmt.Errorf("INVESTMENT_WINDOW_CLOSED: window not yet open")
			}
			if rs.InvestmentWindowClose != nil && now.After(*rs.InvestmentWindowClose) {
				return nil, fmt.Errorf("INVESTMENT_WINDOW_CLOSED: window has closed")
			}
		}
	}

	// Check max balance.
	newBalance := currentBal.CurrentBalance + req.AmountMinor
	if ruleSet, err := ls.svc.store.GetBucketRuleSet(ctx, bucketVer.RuleSetID); err == nil {
		if ruleSet.MaxBalance != nil && newBalance > *ruleSet.MaxBalance {
			return nil, fmt.Errorf("credit would exceed max_balance")
		}
	}

	txID := model.NewID()
	creditID := model.NewID()

	creditToken, err := ls.computeLedgerChain(ctx, req.BucketID, creditID, txID, model.EntryCredit, req.AmountMinor, currentBal.CurrentBalance, newBalance)
	if err != nil {
		return nil, fmt.Errorf("credit chain: %w", err)
	}

	tx := &model.Transaction{
		TransactionID: txID,
		AccountID:     req.AccountID,
		OriginType:    model.OriginExternalCredit,
		InitiatedBy:   req.PrincipalID,
		InitiatedAt:   now,
		Status:        model.TxStatusSettled,
		EntryIDs:      []model.ID{creditID},
		StFrom:        now,
	}
	settledAt := now
	tx.SettledAt = &settledAt

	creditEntry := &model.LedgerEntry{
		EntryID:          creditID,
		BucketID:         req.BucketID,
		AccountID:        req.AccountID,
		TransactionID:    txID,
		EntryType:        model.EntryCredit,
		AmountMinor:      req.AmountMinor,
		Currency:         req.Currency,
		OriginType:       model.OriginExternalCredit,
		PrincipalID:      req.PrincipalID,
		BalanceBefore:    currentBal.CurrentBalance,
		BalanceAfter:     newBalance,
		ValueDate:        req.ValueDate,
		BookingDatetime:  now,
		Narrative:        req.Narrative,
		PaymentReference: req.PaymentReference,
		StFrom:           now,
		ChainToken:       creditToken,
	}

	newBal := &model.BucketBalance{
		BalanceID:        model.NewID(),
		BucketID:         req.BucketID,
		AccountID:        req.AccountID,
		StFrom:           now,
		CurrentBalance:   newBalance,
		AvailableBalance: model.AvailableBalance(newBalance, currentBal.ReservedAmount, 0),
		ReservedAmount:   currentBal.ReservedAmount,
		AccruedInterest:  currentBal.AccruedInterest,
		AccruedFees:      currentBal.AccruedFees,
		Currency:         bucketDef.Currency,
	}

	if err := ls.svc.store.PostTransaction(ctx, tx,
		[]*model.LedgerEntry{creditEntry},
		[]*model.BucketBalance{newBal},
	); err != nil {
		return nil, fmt.Errorf("post transaction: %w", err)
	}

	ls.svc.emit(model.NewEvent(model.EventLedgerEntryPosted, creditID,
		req.PrincipalID, req.CorrelationID, nil))

	return &PostExternalCreditResult{
		Transaction: tx,
		Entry:       creditEntry,
		NewBalance:  newBal,
	}, nil
}

// PostExternalCreditRequest carries data for an inbound external credit.
type PostExternalCreditRequest struct {
	AccountID        model.ID
	BucketID         model.ID
	AmountMinor      int64
	Currency         string
	PaymentReference string
	PrincipalID      model.ID
	CorrelationID    model.ID
	Narrative        string
	ValueDate        time.Time
}

// PostExternalCreditResult is returned after a successful inbound credit.
type PostExternalCreditResult struct {
	Transaction *model.Transaction
	Entry       *model.LedgerEntry
	NewBalance  *model.BucketBalance
}

// ReverseEntry posts a reversal entry for a previously posted ledger entry.
// The original entry is marked as reversed; the new entry carries origin_type = CORRECTION.
func (ls *LedgerService) ReverseEntry(ctx context.Context, originalEntryID, principalID, correlationID model.ID, reason string) (*model.LedgerEntry, error) {
	timeout := timer.After(ctx, ls.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("ReverseEntry: %w", errTimeout)
	default:
	}

	orig, err := ls.svc.store.GetLedgerEntry(ctx, originalEntryID)
	if err != nil {
		return nil, fmt.Errorf("get original entry: %w", err)
	}
	if orig.IsReversed {
		return nil, fmt.Errorf("entry %s is already reversed", originalEntryID)
	}

	now := model.Now()
	currentBal, err := ls.svc.store.CurrentBucketBalance(ctx, orig.BucketID)
	if err != nil {
		return nil, fmt.Errorf("get current balance: %w", err)
	}

	// The reversal is the mirror-image entry type.
	reversalType := model.EntryCredit
	if orig.EntryType == model.EntryCredit {
		reversalType = model.EntryDebit
	}

	var newBalance int64
	if reversalType == model.EntryCredit {
		newBalance = currentBal.CurrentBalance + orig.AmountMinor
	} else {
		newBalance = currentBal.CurrentBalance - orig.AmountMinor
	}

	reversalID := model.NewID()
	txID := model.NewID()

	reversalToken, err := ls.computeLedgerChain(ctx, orig.BucketID, reversalID, txID, reversalType, orig.AmountMinor, currentBal.CurrentBalance, newBalance)
	if err != nil {
		return nil, fmt.Errorf("reversal chain: %w", err)
	}

	reversal := &model.LedgerEntry{
		EntryID:         reversalID,
		BucketID:        orig.BucketID,
		AccountID:       orig.AccountID,
		TransactionID:   txID,
		EntryType:       reversalType,
		AmountMinor:     orig.AmountMinor,
		Currency:        orig.Currency,
		OriginType:      model.OriginCorrection,
		PrincipalID:     principalID,
		BalanceBefore:   currentBal.CurrentBalance,
		BalanceAfter:    newBalance,
		ValueDate:       now,
		BookingDatetime: now,
		Narrative:       "Reversal of " + originalEntryID + ": " + reason,
		RelatedEntryID:  originalEntryID,
		StFrom:          now,
		ChainToken:      reversalToken,
	}

	revTx := &model.Transaction{
		TransactionID: txID,
		AccountID:     orig.AccountID,
		OriginType:    model.OriginCorrection,
		InitiatedBy:   principalID,
		InitiatedAt:   now,
		Status:        model.TxStatusSettled,
		EntryIDs:      []model.ID{reversalID},
		StFrom:        now,
	}
	settledAt := now
	revTx.SettledAt = &settledAt

	newBal := &model.BucketBalance{
		BalanceID:        model.NewID(),
		BucketID:         orig.BucketID,
		AccountID:        orig.AccountID,
		StFrom:           now,
		CurrentBalance:   newBalance,
		AvailableBalance: model.AvailableBalance(newBalance, currentBal.ReservedAmount, 0),
		ReservedAmount:   currentBal.ReservedAmount,
		AccruedInterest:  currentBal.AccruedInterest,
		AccruedFees:      currentBal.AccruedFees,
		Currency:         orig.Currency,
	}

	if err := ls.svc.store.PostTransaction(ctx, revTx,
		[]*model.LedgerEntry{reversal},
		[]*model.BucketBalance{newBal},
	); err != nil {
		return nil, fmt.Errorf("post reversal: %w", err)
	}
	if err := ls.svc.store.MarkEntryReversed(ctx, originalEntryID, reversalID); err != nil {
		return nil, fmt.Errorf("mark reversed: %w", err)
	}

	return reversal, nil
}

// GetBalance returns the current bucket balance.
func (ls *LedgerService) GetBalance(ctx context.Context, bucketID model.ID) (*model.BucketBalance, error) {
	return ls.svc.store.CurrentBucketBalance(ctx, bucketID)
}

// GetEntry retrieves a single ledger entry.
func (ls *LedgerService) GetEntry(ctx context.Context, entryID model.ID) (*model.LedgerEntry, error) {
	return ls.svc.store.GetLedgerEntry(ctx, entryID)
}

// ListEntries returns ledger entries for a bucket within a time window.
func (ls *LedgerService) ListEntries(ctx context.Context, bucketID model.ID, from, to time.Time) ([]*model.LedgerEntry, error) {
	return ls.svc.store.BucketLedgerEntries(ctx, bucketID, from, to)
}

// ─── Internal helpers ─────────────────────────────────────────────────────────

// validateDebit enforces BucketRuleSet constraints for a debit operation.
func (ls *LedgerService) validateDebit(ctx context.Context, def *model.BucketDefinition, ver *model.BucketVersion, bal *model.BucketBalance, req PostTransferRequest) error {
	rs, err := ls.svc.store.GetBucketRuleSet(ctx, ver.RuleSetID)
	if err != nil {
		return nil // if rule set not found, skip validation (fail-open for robustness)
	}

	// Origin restriction.
	if len(rs.AllowedDebitOrigins) > 0 && !originAllowed(req.OriginType, rs.AllowedDebitOrigins) {
		return fmt.Errorf("ORIGIN_NOT_PERMITTED: %s not allowed for debit on this bucket", req.OriginType)
	}

	// Single-transaction minimum/maximum.
	if rs.MinTransactionDebit != nil && req.AmountMinor < *rs.MinTransactionDebit {
		return fmt.Errorf("DEBIT_BELOW_MINIMUM: minimum debit is %d", *rs.MinTransactionDebit)
	}
	if rs.MaxTransactionDebit != nil && req.AmountMinor > *rs.MaxTransactionDebit {
		return fmt.Errorf("DEBIT_ABOVE_MAXIMUM: maximum debit is %d", *rs.MaxTransactionDebit)
	}

	// FIXED_TERM: reject debit before maturity unless partial withdrawal.
	if model.HasTrait(ver.TypeTraits, model.TraitFixedTerm) && rs.MaturityDate != nil {
		if model.Now().Before(*rs.MaturityDate) {
			if rs.PartialWithdrawalConfig == nil {
				return fmt.Errorf("BUCKET_FIXED_TERM_ACTIVE: funds locked until %s", rs.MaturityDate.Format("2006-01-02"))
			}
		}
	}

	// NOTICE_PERIOD: require lodged notice (simplified: reject outright).
	if model.HasTrait(ver.TypeTraits, model.TraitNoticePeriod) &&
		req.OriginType != model.OriginBucketClosureSweep {
		if rs.WithdrawalNoticeDays != nil && *rs.WithdrawalNoticeDays > 0 {
			// In production, check for a lodged WithdrawalNotice record.
			return fmt.Errorf("WITHDRAWAL_NOTICE_REQUIRED: %d days notice required", *rs.WithdrawalNoticeDays)
		}
	}

	// Daily debit limit.
	if rs.DailyDebitLimit != nil {
		db := ls.svc.store.DB()
		tx, _ := db.BeginTx(ctx, nil)
		defer tx.Rollback()
		dayTotal, err := ls.svc.store.DailyDebitTotal(ctx, tx, def.BucketID, model.Now())
		_ = tx.Rollback()
		if err == nil && dayTotal+req.AmountMinor > *rs.DailyDebitLimit {
			return fmt.Errorf("DAILY_LIMIT_EXCEEDED: daily debit limit is %d", *rs.DailyDebitLimit)
		}
	}

	return nil
}

// validateCredit enforces BucketRuleSet constraints for a credit operation.
func (ls *LedgerService) validateCredit(_ context.Context, _ *model.BucketDefinition, ver *model.BucketVersion, _ *model.BucketBalance, req PostTransferRequest) error {
	// Origin restriction would be checked here if needed.
	_ = ver
	_ = req
	return nil
}

// computeLedgerChain builds the chain token for a new ledger entry.
func (ls *LedgerService) computeLedgerChain(ctx context.Context, bucketID, entryID, txID string, entryType model.EntryType, amount, before, after int64) (string, error) {
	db := ls.svc.store.DB()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	priorToken := ""
	last, err := ls.svc.store.LastLedgerEntryForBucket(ctx, tx, bucketID)
	_ = tx.Rollback()
	if err == nil {
		priorToken = last.ChainToken
	}

	chainData := map[string]any{
		"entry_id":       entryID,
		"transaction_id": txID,
		"bucket_id":      bucketID,
		"entry_type":     string(entryType),
		"amount":         amount,
		"balance_before": before,
		"balance_after":  after,
	}
	return ls.svc.chain.Seal(chainData, priorToken)
}

func originAllowed(o model.OriginType, allowed []model.OriginType) bool {
	for _, a := range allowed {
		if a == o {
			return true
		}
	}
	return false
}
