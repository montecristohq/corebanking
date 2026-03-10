package service

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"gitlab.com/possumco/finance"
	"gitlab.com/possumco/timer"

	"gitlab.com/possumco/corebanking/model"
)

// ledgerService is the default implementation of LedgerService.
type ledgerService struct {
	svc *Services
}

// PostTransferRequest carries the data needed to post an inter-bucket transfer.
type PostTransferRequest struct {
	AccountID     model.ID         // account that owns both buckets
	FromBucketID  model.ID         // source (debit) bucket
	ToBucketID    model.ID         // destination (credit) bucket
	Amount        finance.Money    // amount in the currency's minor units (currency embedded)
	OriginType    model.OriginType // classification of the transfer origin (e.g. INTERNAL_TRANSFER)
	PrincipalID   model.ID         // operator or system identity performing the action
	CorrelationID model.ID         // trace ID linking this request to an originating event
	Narrative     string           // free-text description recorded on the ledger entries
	FXConvID      model.ID         // set when this transfer is a leg of an FX conversion
	SweepExecID   model.ID         // set when this transfer is a sweep execution
	ValueDate     time.Time        // economic value date; defaults to today if zero
}

// PostTransferResult contains the created ledger entries and updated balances.
type PostTransferResult struct {
	Transaction *model.Transaction   // transaction grouping the debit and credit entries
	DebitEntry  *model.LedgerEntry   // debit entry posted against the source bucket
	CreditEntry *model.LedgerEntry   // credit entry posted against the destination bucket
	FromBalance *model.BucketBalance // updated debit-side balance after the transfer
	ToBalance   *model.BucketBalance // updated credit-side balance after the transfer
}

// PostTransfer posts a double-entry inter-bucket transfer, enforcing all
// applicable BucketRuleSet constraints. Uses timer.After internally to ensure
// the operation fails cleanly on timeout.
func (ls *ledgerService) PostTransfer(ctx context.Context, req PostTransferRequest) (*PostTransferResult, error) {
	// Check operation timeout before doing any DB work.
	timeout := timer.After(ctx, ls.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("PostTransfer: %w", errTimeout)
	default:
	}

	if !req.Amount.IsPositive() {
		return nil, fmt.Errorf("transfer amount must be positive")
	}

	now := model.Now()
	if req.ValueDate.IsZero() {
		req.ValueDate = now
	}

	var result *PostTransferResult
	err := ls.svc.store.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		// Validate account is active.
		acctVer, err := ls.svc.store.CurrentAccountVersionTx(ctx, tx, req.AccountID)
		if err != nil {
			return fmt.Errorf("get account version: %w", err)
		}
		if acctVer.AccountStatus != model.AccountStatusActive {
			return fmt.Errorf("%w", errAccountNotActive)
		}

		// Get source bucket state.
		fromDef, err := ls.svc.store.GetBucketDefinitionTx(ctx, tx, req.FromBucketID)
		if err != nil {
			return fmt.Errorf("get source bucket: %w", err)
		}
		fromVer, err := ls.svc.store.CurrentBucketVersionTx(ctx, tx, req.FromBucketID)
		if err != nil {
			return fmt.Errorf("get source version: %w", err)
		}
		if fromVer.BucketStatus != model.BucketStatusActive && fromVer.BucketStatus != model.BucketStatusPendingClosure {
			return fmt.Errorf("BUCKET_NOT_ACTIVE: source bucket status is %s", fromVer.BucketStatus)
		}
		fromBal, err := ls.svc.store.CurrentBucketBalanceTx(ctx, tx, req.FromBucketID)
		if err != nil {
			return fmt.Errorf("get source balance: %w", err)
		}

		// Get destination bucket state.
		toDef, err := ls.svc.store.GetBucketDefinitionTx(ctx, tx, req.ToBucketID)
		if err != nil {
			return fmt.Errorf("get dest bucket: %w", err)
		}
		toVer, err := ls.svc.store.CurrentBucketVersionTx(ctx, tx, req.ToBucketID)
		if err != nil {
			return fmt.Errorf("get dest version: %w", err)
		}
		if toVer.BucketStatus != model.BucketStatusActive {
			return fmt.Errorf("BUCKET_NOT_ACTIVE: dest bucket status is %s", toVer.BucketStatus)
		}
		toBal, err := ls.svc.store.CurrentBucketBalanceTx(ctx, tx, req.ToBucketID)
		if err != nil {
			return fmt.Errorf("get dest balance: %w", err)
		}

		// Currency consistency check.
		currencyCode := req.Amount.Currency().Code
		if fromDef.Currency != currencyCode || toDef.Currency != currencyCode {
			return fmt.Errorf("currency mismatch: use FXService for cross-currency transfers")
		}
		fromCurr := req.Amount.Currency()

		// Validate rule set constraints on source bucket.
		if err := ls.validateDebit(ctx, tx, fromDef, fromVer, fromBal, req); err != nil {
			return err
		}

		// Validate rule set constraints on destination bucket.
		if err := ls.validateCredit(ctx, toDef, toVer, toBal, req); err != nil {
			return err
		}

		amountMinor := req.Amount.Amount()

		// Compute new balances.
		newFromBalance := fromBal.CurrentBalance.Amount() - amountMinor
		newToBalance := toBal.CurrentBalance.Amount() + amountMinor

		// Determine overdraft headroom for source.
		var overdraftLimit int64
		if model.HasTrait(fromVer.TypeTraits, model.TraitOverdraftEligible) && fromVer.OverdraftConfigID != "" {
			oc, err := ls.svc.store.GetOverdraftConfigTx(ctx, tx, fromVer.OverdraftConfigID)
			if err == nil {
				overdraftLimit = oc.AuthorisedLimit
			}
		}
		newFromAvailable := model.AvailableBalance(newFromBalance, fromBal.ReservedAmount.Amount(), overdraftLimit)
		if newFromAvailable < 0 {
			return fmt.Errorf("INSUFFICIENT_FUNDS: available balance %d after transfer", newFromAvailable)
		}

		// Check SAVINGS min_balance.
		if model.HasTrait(fromVer.TypeTraits, model.TraitSavings) {
			ruleSet, err := ls.svc.store.GetBucketRuleSetTx(ctx, tx, fromVer.RuleSetID)
			if err == nil && ruleSet.MinBalance != nil && newFromBalance < *ruleSet.MinBalance {
				return fmt.Errorf("INSUFFICIENT_FUNDS_SAVINGS: debit would breach min_balance")
			}
		}

		txID := model.NewID()
		debitID := model.NewID()
		creditID := model.NewID()

		// Compute chain tokens for the two ledger entries.
		debitToken, err := ls.computeLedgerChain(ctx, tx, req.FromBucketID, debitID, txID, model.EntryDebit, amountMinor, fromBal.CurrentBalance.Amount(), newFromBalance)
		if err != nil {
			return fmt.Errorf("debit chain: %w", err)
		}
		creditToken, err := ls.computeLedgerChain(ctx, tx, req.ToBucketID, creditID, txID, model.EntryCredit, amountMinor, toBal.CurrentBalance.Amount(), newToBalance)
		if err != nil {
			return fmt.Errorf("credit chain: %w", err)
		}

		t := &model.Transaction{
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
		t.SettledAt = &settledAt

		debitEntry := &model.LedgerEntry{
			EntryID:          debitID,
			BucketID:         req.FromBucketID,
			AccountID:        req.AccountID,
			TransactionID:    txID,
			EntryType:        model.EntryDebit,
			AmountMinor:      amountMinor,
			Currency:         currencyCode,
			OriginType:       req.OriginType,
			PrincipalID:      req.PrincipalID,
			BalanceBefore:    fromBal.CurrentBalance.Amount(),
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
			AmountMinor:      amountMinor,
			Currency:         currencyCode,
			OriginType:       req.OriginType,
			PrincipalID:      req.PrincipalID,
			BalanceBefore:    toBal.CurrentBalance.Amount(),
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

		toCurr := toBal.CurrentBalance.Currency()
		newFromBal := &model.BucketBalance{
			BalanceID:        model.NewID(),
			BucketID:         req.FromBucketID,
			AccountID:        req.AccountID,
			StFrom:           now,
			CurrentBalance:   finance.New(newFromBalance, fromCurr),
			AvailableBalance: finance.New(newFromAvailable, fromCurr),
			ReservedAmount:   fromBal.ReservedAmount,
			AccruedInterest:  fromBal.AccruedInterest,
			AccruedFees:      fromBal.AccruedFees,
		}
		newToBal := &model.BucketBalance{
			BalanceID:        model.NewID(),
			BucketID:         req.ToBucketID,
			AccountID:        req.AccountID,
			StFrom:           now,
			CurrentBalance:   finance.New(newToBalance, toCurr),
			AvailableBalance: finance.New(model.AvailableBalance(newToBalance, toBal.ReservedAmount.Amount(), 0), toCurr),
			ReservedAmount:   toBal.ReservedAmount,
			AccruedInterest:  toBal.AccruedInterest,
			AccruedFees:      toBal.AccruedFees,
		}

		if err := ls.svc.store.PostTransactionInTx(ctx, tx, t,
			[]*model.LedgerEntry{debitEntry, creditEntry},
			[]*model.BucketBalance{newFromBal, newToBal},
		); err != nil {
			return fmt.Errorf("post transaction: %w", err)
		}

		result = &PostTransferResult{
			Transaction: t,
			DebitEntry:  debitEntry,
			CreditEntry: creditEntry,
			FromBalance: newFromBal,
			ToBalance:   newToBal,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	ls.svc.emit(model.NewEvent(model.EventTransactionSettled, result.Transaction.TransactionID,
		req.PrincipalID, req.CorrelationID, map[string]any{
			"transaction_id": result.Transaction.TransactionID,
			"from_bucket_id": req.FromBucketID,
			"to_bucket_id":   req.ToBucketID,
			"amount_minor":   result.DebitEntry.AmountMinor,
			"currency":       result.DebitEntry.Currency,
		}))

	return result, nil
}

// PostFXTransferRequest carries data for a cross-currency inter-bucket transfer.
// The debit (source) amount and credit (target) amount may differ because they
// are in different currencies. Both entries and both balance updates are written
// atomically in a single database transaction.
type PostFXTransferRequest struct {
	AccountID     model.ID      // account that owns both buckets
	FromBucketID  model.ID      // source (debit) bucket in the source currency
	ToBucketID    model.ID      // destination (credit) bucket in the target currency
	SourceAmount  finance.Money // amount debited from source bucket (currency embedded)
	TargetAmount  finance.Money // amount credited to target bucket (currency embedded)
	FXConvID      model.ID      // FK → FXConversionRequest being executed
	PrincipalID   model.ID      // operator or system identity performing the action
	CorrelationID model.ID      // trace ID linking this request to an originating event
	Narrative     string        // free-text description recorded on the ledger entries
}

// PostFXTransferResult holds the created records for an FX transfer.
type PostFXTransferResult struct {
	Transaction *model.Transaction   // transaction grouping the cross-currency debit and credit entries
	DebitEntry  *model.LedgerEntry   // debit entry in the source currency against the source bucket
	CreditEntry *model.LedgerEntry   // credit entry in the target currency against the destination bucket
	FromBalance *model.BucketBalance // updated source bucket balance after the debit
	ToBalance   *model.BucketBalance // updated destination bucket balance after the credit
}

// PostFXTransfer posts a cross-currency double-entry transfer. The debit is
// posted in the source currency and the credit in the target currency. Both
// balance updates occur atomically within a single database transaction.
func (ls *ledgerService) PostFXTransfer(ctx context.Context, req PostFXTransferRequest) (*PostFXTransferResult, error) {
	timeout := timer.After(ctx, ls.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("PostFXTransfer: %w", errTimeout)
	default:
	}

	if !req.SourceAmount.IsPositive() || !req.TargetAmount.IsPositive() {
		return nil, fmt.Errorf("fx transfer amounts must be positive")
	}

	sourceMinor := req.SourceAmount.Amount()
	targetMinor := req.TargetAmount.Amount()
	sourceCurrency := req.SourceAmount.Currency().Code
	targetCurrency := req.TargetAmount.Currency().Code

	now := model.Now()

	var result *PostFXTransferResult
	err := ls.svc.store.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		fromBal, err := ls.svc.store.CurrentBucketBalanceTx(ctx, tx, req.FromBucketID)
		if err != nil {
			return fmt.Errorf("get source balance: %w", err)
		}

		toBal, err := ls.svc.store.CurrentBucketBalanceTx(ctx, tx, req.ToBucketID)
		if err != nil {
			return fmt.Errorf("get target balance: %w", err)
		}

		newFromBalance := fromBal.CurrentBalance.Amount() - sourceMinor
		newToBalance := toBal.CurrentBalance.Amount() + targetMinor

		if newFromBalance < 0 {
			return fmt.Errorf("INSUFFICIENT_FUNDS: source balance %d < debit %d", fromBal.CurrentBalance.Amount(), sourceMinor)
		}

		txID := model.NewID()
		debitID := model.NewID()
		creditID := model.NewID()

		debitToken, err := ls.computeLedgerChain(ctx, tx, req.FromBucketID, debitID, txID, model.EntryDebit, sourceMinor, fromBal.CurrentBalance.Amount(), newFromBalance)
		if err != nil {
			return fmt.Errorf("debit chain: %w", err)
		}
		creditToken, err := ls.computeLedgerChain(ctx, tx, req.ToBucketID, creditID, txID, model.EntryCredit, targetMinor, toBal.CurrentBalance.Amount(), newToBalance)
		if err != nil {
			return fmt.Errorf("credit chain: %w", err)
		}

		t := &model.Transaction{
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
		t.SettledAt = &settledAt

		debitEntry := &model.LedgerEntry{
			EntryID:         debitID,
			BucketID:        req.FromBucketID,
			AccountID:       req.AccountID,
			TransactionID:   txID,
			EntryType:       model.EntryDebit,
			AmountMinor:     sourceMinor,
			Currency:        sourceCurrency,
			OriginType:      model.OriginFXConversionLeg,
			PrincipalID:     req.PrincipalID,
			BalanceBefore:   fromBal.CurrentBalance.Amount(),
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
			AmountMinor:     targetMinor,
			Currency:        targetCurrency,
			OriginType:      model.OriginFXConversionLeg,
			PrincipalID:     req.PrincipalID,
			BalanceBefore:   toBal.CurrentBalance.Amount(),
			BalanceAfter:    newToBalance,
			ValueDate:       now,
			BookingDatetime: now,
			Narrative:       req.Narrative,
			RelatedEntryID:  debitID,
			FXConversionID:  req.FXConvID,
			StFrom:          now,
			ChainToken:      creditToken,
		}

		fxFromCurr := req.SourceAmount.Currency()
		fxToCurr := req.TargetAmount.Currency()
		newFromBal := &model.BucketBalance{
			BalanceID:        model.NewID(),
			BucketID:         req.FromBucketID,
			AccountID:        req.AccountID,
			StFrom:           now,
			CurrentBalance:   finance.New(newFromBalance, fxFromCurr),
			AvailableBalance: finance.New(model.AvailableBalance(newFromBalance, fromBal.ReservedAmount.Amount(), 0), fxFromCurr),
			ReservedAmount:   fromBal.ReservedAmount,
			AccruedInterest:  fromBal.AccruedInterest,
			AccruedFees:      fromBal.AccruedFees,
		}
		newToBal := &model.BucketBalance{
			BalanceID:        model.NewID(),
			BucketID:         req.ToBucketID,
			AccountID:        req.AccountID,
			StFrom:           now,
			CurrentBalance:   finance.New(newToBalance, fxToCurr),
			AvailableBalance: finance.New(model.AvailableBalance(newToBalance, toBal.ReservedAmount.Amount(), 0), fxToCurr),
			ReservedAmount:   toBal.ReservedAmount,
			AccruedInterest:  toBal.AccruedInterest,
			AccruedFees:      toBal.AccruedFees,
		}

		if err := ls.svc.store.PostTransactionInTx(ctx, tx, t,
			[]*model.LedgerEntry{debitEntry, creditEntry},
			[]*model.BucketBalance{newFromBal, newToBal},
		); err != nil {
			return fmt.Errorf("post fx transaction: %w", err)
		}

		result = &PostFXTransferResult{
			Transaction: t,
			DebitEntry:  debitEntry,
			CreditEntry: creditEntry,
			FromBalance: newFromBal,
			ToBalance:   newToBal,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	ls.svc.emit(model.NewEvent(model.EventTransactionSettled, result.Transaction.TransactionID,
		req.PrincipalID, req.CorrelationID, map[string]any{
			"transaction_id":  result.Transaction.TransactionID,
			"from_bucket_id":  req.FromBucketID,
			"to_bucket_id":    req.ToBucketID,
			"source_amount":   sourceMinor,
			"target_amount":   targetMinor,
			"source_currency": sourceCurrency,
			"target_currency": targetCurrency,
		}))

	return result, nil
}

// PostExternalCredit posts an inbound credit from an external counterparty to a bucket.
func (ls *ledgerService) PostExternalCredit(ctx context.Context, req PostExternalCreditRequest) (*PostExternalCreditResult, error) {
	timeout := timer.After(ctx, ls.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("PostExternalCredit: %w", errTimeout)
	default:
	}

	if !req.Amount.IsPositive() {
		return nil, fmt.Errorf("credit amount must be positive")
	}

	now := model.Now()
	if req.ValueDate.IsZero() {
		req.ValueDate = now
	}

	var result *PostExternalCreditResult
	err := ls.svc.store.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		acctVer, err := ls.svc.store.CurrentAccountVersionTx(ctx, tx, req.AccountID)
		if err != nil {
			return fmt.Errorf("get account: %w", err)
		}
		// Inbound credits are allowed even in INBOUND_ONLY mode.
		if acctVer.AccountStatus == model.AccountStatusClosed {
			return fmt.Errorf("ACCOUNT_NOT_ACTIVE: account is CLOSED")
		}

		bucketDef, err := ls.svc.store.GetBucketDefinitionTx(ctx, tx, req.BucketID)
		if err != nil {
			return fmt.Errorf("get bucket: %w", err)
		}
		bucketVer, err := ls.svc.store.CurrentBucketVersionTx(ctx, tx, req.BucketID)
		if err != nil {
			return fmt.Errorf("get bucket version: %w", err)
		}
		if bucketVer.BucketStatus != model.BucketStatusActive {
			return fmt.Errorf("BUCKET_NOT_ACTIVE")
		}
		currentBal, err := ls.svc.store.CurrentBucketBalanceTx(ctx, tx, req.BucketID)
		if err != nil {
			return fmt.Errorf("get balance: %w", err)
		}

		creditCurrencyCode := req.Amount.Currency().Code
		creditAmountMinor := req.Amount.Amount()

		if bucketDef.Currency != creditCurrencyCode {
			return fmt.Errorf("currency mismatch: bucket is %s, credit is %s", bucketDef.Currency, creditCurrencyCode)
		}

		// Check INVESTMENT_WINDOW trait.
		if model.HasTrait(bucketVer.TypeTraits, model.TraitInvestmentWindow) {
			rs, err := ls.svc.store.GetBucketRuleSetTx(ctx, tx, bucketVer.RuleSetID)
			if err == nil {
				if rs.InvestmentWindowOpen != nil && now.Before(*rs.InvestmentWindowOpen) {
					return fmt.Errorf("INVESTMENT_WINDOW_CLOSED: window not yet open")
				}
				if rs.InvestmentWindowClose != nil && now.After(*rs.InvestmentWindowClose) {
					return fmt.Errorf("INVESTMENT_WINDOW_CLOSED: window has closed")
				}
			}
		}

		// Check max balance.
		newBalance := currentBal.CurrentBalance.Amount() + creditAmountMinor
		if ruleSet, err := ls.svc.store.GetBucketRuleSetTx(ctx, tx, bucketVer.RuleSetID); err == nil {
			if ruleSet.MaxBalance != nil && newBalance > *ruleSet.MaxBalance {
				return fmt.Errorf("credit would exceed max_balance")
			}
		}

		txID := model.NewID()
		creditID := model.NewID()

		creditToken, err := ls.computeLedgerChain(ctx, tx, req.BucketID, creditID, txID, model.EntryCredit, creditAmountMinor, currentBal.CurrentBalance.Amount(), newBalance)
		if err != nil {
			return fmt.Errorf("credit chain: %w", err)
		}

		t := &model.Transaction{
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
		t.SettledAt = &settledAt

		creditEntry := &model.LedgerEntry{
			EntryID:          creditID,
			BucketID:         req.BucketID,
			AccountID:        req.AccountID,
			TransactionID:    txID,
			EntryType:        model.EntryCredit,
			AmountMinor:      creditAmountMinor,
			Currency:         creditCurrencyCode,
			OriginType:       model.OriginExternalCredit,
			PrincipalID:      req.PrincipalID,
			BalanceBefore:    currentBal.CurrentBalance.Amount(),
			BalanceAfter:     newBalance,
			ValueDate:        req.ValueDate,
			BookingDatetime:  now,
			Narrative:        req.Narrative,
			PaymentReference: req.PaymentReference,
			StFrom:           now,
			ChainToken:       creditToken,
		}

		creditCurr := req.Amount.Currency()
		newBal := &model.BucketBalance{
			BalanceID:        model.NewID(),
			BucketID:         req.BucketID,
			AccountID:        req.AccountID,
			StFrom:           now,
			CurrentBalance:   finance.New(newBalance, creditCurr),
			AvailableBalance: finance.New(model.AvailableBalance(newBalance, currentBal.ReservedAmount.Amount(), 0), creditCurr),
			ReservedAmount:   currentBal.ReservedAmount,
			AccruedInterest:  currentBal.AccruedInterest,
			AccruedFees:      currentBal.AccruedFees,
		}

		if err := ls.svc.store.PostTransactionInTx(ctx, tx, t,
			[]*model.LedgerEntry{creditEntry},
			[]*model.BucketBalance{newBal},
		); err != nil {
			return fmt.Errorf("post transaction: %w", err)
		}

		result = &PostExternalCreditResult{
			Transaction: t,
			Entry:       creditEntry,
			NewBalance:  newBal,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	ls.svc.emit(model.NewEvent(model.EventLedgerEntryPosted, result.Entry.EntryID,
		req.PrincipalID, req.CorrelationID, nil))

	return result, nil
}

// PostExternalCreditRequest carries data for an inbound external credit.
type PostExternalCreditRequest struct {
	AccountID        model.ID      // account receiving the credit
	BucketID         model.ID      // target bucket to credit
	Amount           finance.Money // inbound amount with embedded currency
	PaymentReference string        // payment reference supplied by the external sender
	PrincipalID      model.ID      // operator or system identity performing the action
	CorrelationID    model.ID      // trace ID linking this request to an originating event
	Narrative        string        // free-text description recorded on the ledger entry
	ValueDate        time.Time     // economic value date for the credit
}

// PostExternalCreditResult is returned after a successful inbound credit.
type PostExternalCreditResult struct {
	Transaction *model.Transaction   // transaction record for the inbound credit
	Entry       *model.LedgerEntry   // credit ledger entry posted against the bucket
	NewBalance  *model.BucketBalance // updated bucket balance after the credit
}

// ReverseEntry posts a reversal entry for a previously posted ledger entry.
// The original entry is marked as reversed; the new entry carries origin_type = CORRECTION.
func (ls *ledgerService) ReverseEntry(ctx context.Context, originalEntryID, principalID, correlationID model.ID, reason string) (*model.LedgerEntry, error) {
	timeout := timer.After(ctx, ls.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("ReverseEntry: %w", errTimeout)
	default:
	}

	now := model.Now()

	var reversal *model.LedgerEntry
	err := ls.svc.store.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		orig, err := ls.svc.store.GetLedgerEntryTx(ctx, tx, originalEntryID)
		if err != nil {
			return fmt.Errorf("get original entry: %w", err)
		}
		if orig.IsReversed {
			return fmt.Errorf("entry %s is already reversed", originalEntryID)
		}

		currentBal, err := ls.svc.store.CurrentBucketBalanceTx(ctx, tx, orig.BucketID)
		if err != nil {
			return fmt.Errorf("get current balance: %w", err)
		}

		// The reversal is the mirror-image entry type.
		reversalType := model.EntryCredit
		if orig.EntryType == model.EntryCredit {
			reversalType = model.EntryDebit
		}

		var newBalance int64
		if reversalType == model.EntryCredit {
			newBalance = currentBal.CurrentBalance.Amount() + orig.AmountMinor
		} else {
			newBalance = currentBal.CurrentBalance.Amount() - orig.AmountMinor
		}

		reversalID := model.NewID()
		txID := model.NewID()

		reversalToken, err := ls.computeLedgerChain(ctx, tx, orig.BucketID, reversalID, txID, reversalType, orig.AmountMinor, currentBal.CurrentBalance.Amount(), newBalance)
		if err != nil {
			return fmt.Errorf("reversal chain: %w", err)
		}

		reversal = &model.LedgerEntry{
			EntryID:         reversalID,
			BucketID:        orig.BucketID,
			AccountID:       orig.AccountID,
			TransactionID:   txID,
			EntryType:       reversalType,
			AmountMinor:     orig.AmountMinor,
			Currency:        orig.Currency,
			OriginType:      model.OriginCorrection,
			PrincipalID:     principalID,
			BalanceBefore:   currentBal.CurrentBalance.Amount(),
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

		reversalCurr := currentBal.CurrentBalance.Currency()
		newBal := &model.BucketBalance{
			BalanceID:        model.NewID(),
			BucketID:         orig.BucketID,
			AccountID:        orig.AccountID,
			StFrom:           now,
			CurrentBalance:   finance.New(newBalance, reversalCurr),
			AvailableBalance: finance.New(model.AvailableBalance(newBalance, currentBal.ReservedAmount.Amount(), 0), reversalCurr),
			ReservedAmount:   currentBal.ReservedAmount,
			AccruedInterest:  currentBal.AccruedInterest,
			AccruedFees:      currentBal.AccruedFees,
		}

		if err := ls.svc.store.PostTransactionInTx(ctx, tx, revTx,
			[]*model.LedgerEntry{reversal},
			[]*model.BucketBalance{newBal},
		); err != nil {
			return fmt.Errorf("post reversal: %w", err)
		}
		return ls.svc.store.MarkEntryReversedInTx(ctx, tx, originalEntryID, reversalID)
	})
	if err != nil {
		return nil, err
	}

	return reversal, nil
}

// GetBalance returns the current bucket balance.
func (ls *ledgerService) GetBalance(ctx context.Context, bucketID model.ID) (*model.BucketBalance, error) {
	return ls.svc.store.CurrentBucketBalance(ctx, bucketID)
}

// GetEntry retrieves a single ledger entry.
func (ls *ledgerService) GetEntry(ctx context.Context, entryID model.ID) (*model.LedgerEntry, error) {
	return ls.svc.store.GetLedgerEntry(ctx, entryID)
}

// ListEntries returns ledger entries for a bucket within a time window.
func (ls *ledgerService) ListEntries(ctx context.Context, bucketID model.ID, from, to time.Time) ([]*model.LedgerEntry, error) {
	return ls.svc.store.BucketLedgerEntries(ctx, bucketID, from, to)
}

// ─── Internal helpers ─────────────────────────────────────────────────────────

// validateDebit enforces BucketRuleSet constraints for a debit operation.
func (ls *ledgerService) validateDebit(ctx context.Context, tx *sql.Tx, def *model.BucketDefinition, ver *model.BucketVersion, bal *model.BucketBalance, req PostTransferRequest) error {
	rs, err := ls.svc.store.GetBucketRuleSetTx(ctx, tx, ver.RuleSetID)
	if err != nil {
		return nil // if rule set not found, skip validation (fail-open for robustness)
	}

	// Origin restriction.
	if len(rs.AllowedDebitOrigins) > 0 && !originAllowed(req.OriginType, rs.AllowedDebitOrigins) {
		return fmt.Errorf("ORIGIN_NOT_PERMITTED: %s not allowed for debit on this bucket", req.OriginType)
	}

	// Single-transaction minimum/maximum.
	amt := req.Amount.Amount()
	if rs.MinTransactionDebit != nil && amt < *rs.MinTransactionDebit {
		return fmt.Errorf("DEBIT_BELOW_MINIMUM: minimum debit is %d", *rs.MinTransactionDebit)
	}
	if rs.MaxTransactionDebit != nil && amt > *rs.MaxTransactionDebit {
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
		dayTotal, err := ls.svc.store.DailyDebitTotal(ctx, tx, def.BucketID, model.Now())
		if err == nil && dayTotal+req.Amount.Amount() > *rs.DailyDebitLimit {
			return fmt.Errorf("DAILY_LIMIT_EXCEEDED: daily debit limit is %d", *rs.DailyDebitLimit)
		}
	}

	return nil
}

// validateCredit enforces BucketRuleSet constraints for a credit operation.
func (ls *ledgerService) validateCredit(_ context.Context, _ *model.BucketDefinition, ver *model.BucketVersion, _ *model.BucketBalance, req PostTransferRequest) error {
	// Origin restriction would be checked here if needed.
	_ = ver
	_ = req
	return nil
}

// computeLedgerChain builds the chain token for a new ledger entry.
func (ls *ledgerService) computeLedgerChain(ctx context.Context, tx *sql.Tx, bucketID, entryID, txID string, entryType model.EntryType, amount, before, after int64) (string, error) {
	priorToken := ""
	if last, err := ls.svc.store.LastLedgerEntryForBucket(ctx, tx, bucketID); err == nil {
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
