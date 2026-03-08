package service

import (
	"context"
	"fmt"
	"math"
	"time"

	"gitlab.com/possumco/finance"
	"gitlab.com/possumco/timer"

	"gitlab.com/possumco/corebanking/model"
)

// fxService is the default implementation of FXService.
type fxService struct {
	svc *Services
}

// PublishRateRequest carries the data for publishing a new FX rate.
type PublishRateRequest struct {
	BaseCurrency    string          // ISO-4217 base currency (e.g. "GBP")
	QuoteCurrency   string          // ISO-4217 quote currency (e.g. "EUR")
	MidRate         float64         // mid-market rate (base units of quote per one unit of base)
	BuyRate         float64         // rate at which the institution buys base currency
	SellRate        float64         // rate at which the institution sells base currency
	SpreadBps       float64         // bid-ask spread in basis points
	Source          model.FXProcess // process that produced this rate (LIVE_RATE, SPOT, etc.)
	SourceReference string          // provider's rate ID or reference (optional)
	ValidFrom       time.Time       // start of the rate's validity window (inclusive)
	ValidTo         time.Time       // end of the rate's validity window (exclusive)
}

// PublishRate records an FX rate for a currency pair.
func (fs *fxService) PublishRate(ctx context.Context, req PublishRateRequest) (*model.FXRateRecord, error) {
	timeout := timer.After(ctx, fs.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("PublishRate: %w", errTimeout)
	default:
	}

	if req.BaseCurrency == req.QuoteCurrency {
		return nil, fmt.Errorf("base and quote currencies must differ")
	}
	if req.ValidFrom.IsZero() || req.ValidTo.IsZero() || !req.ValidTo.After(req.ValidFrom) {
		return nil, fmt.Errorf("valid_from must be before valid_to")
	}

	now := model.Now()
	rate := &model.FXRateRecord{
		RateID:          model.NewID(),
		BaseCurrency:    req.BaseCurrency,
		QuoteCurrency:   req.QuoteCurrency,
		MidRate:         req.MidRate,
		BuyRate:         req.BuyRate,
		SellRate:        req.SellRate,
		SpreadBps:       req.SpreadBps,
		Source:          req.Source,
		SourceReference: req.SourceReference,
		ValidFrom:       req.ValidFrom,
		ValidTo:         req.ValidTo,
		CreatedAt:       now,
	}
	if err := fs.svc.store.InsertFXRateRecord(ctx, rate); err != nil {
		return nil, fmt.Errorf("insert fx rate: %w", err)
	}
	return rate, nil
}

// GetRate returns the best available FX rate for a pair at a given time.
func (fs *fxService) GetRate(ctx context.Context, base, quote string, at time.Time) (*model.FXRateRecord, error) {
	return fs.svc.store.BestFXRate(ctx, base, quote, at.Format(time.RFC3339Nano))
}

// CreateConversionRequest carries the data to initiate a new FX conversion.
type CreateConversionRequest struct {
	AccountID             model.ID                // account on which the conversion is being initiated
	TriggeringInstruction model.ID                // ID of the instruction that triggered this conversion (e.g. sweep rule ID)
	InstructionType       model.FXInstructionType // type of instruction triggering the conversion
	SourceBucketID        model.ID                // bucket from which funds are debited (source currency)
	TargetBucketID        model.ID                // bucket to which funds are credited (target currency)
	SourceCurrency        string                  // ISO-4217 source currency code
	TargetCurrency        string                  // ISO-4217 target currency code
	FixedSide             model.FixedSide         // whether SOURCE or TARGET amount is fixed
	FixedAmount           finance.Money           // amount on the fixed side (currency embedded)
	FXProcess             model.FXProcess         // execution process (LIVE_RATE, QUOTED_ACCEPTED, etc.)
}

// CreateConversion creates a pending FX conversion request in PENDING_RATE_REQUEST state.
func (fs *fxService) CreateConversion(ctx context.Context, req CreateConversionRequest) (*model.FXConversionRequest, error) {
	timeout := timer.After(ctx, fs.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("CreateConversion: %w", errTimeout)
	default:
	}

	now := model.Now()
	conv := &model.FXConversionRequest{
		RequestID:             model.NewID(),
		AccountID:             req.AccountID,
		TriggeringInstruction: req.TriggeringInstruction,
		InstructionType:       req.InstructionType,
		SourceBucketID:        req.SourceBucketID,
		TargetBucketID:        req.TargetBucketID,
		SourceCurrency:        req.SourceCurrency,
		TargetCurrency:        req.TargetCurrency,
		FixedSide:             req.FixedSide,
		FixedAmountMinor:      req.FixedAmount.Amount(),
		FXProcess:             req.FXProcess,
		Status:                model.FXStatusPendingRate,
		StFrom:                now,
	}
	if err := fs.svc.store.InsertFXConversionRequest(ctx, conv); err != nil {
		return nil, fmt.Errorf("insert fx conversion: %w", err)
	}
	return conv, nil
}

// ExecuteConversionRequest carries parameters for executing a pending FX conversion.
type ExecuteConversionRequest struct {
	RequestID     model.ID // FK → FXConversionRequest to execute
	PrincipalID   model.ID // operator or system identity performing the action
	CorrelationID model.ID // trace ID linking this request to an originating event
}

// ExecuteConversion executes an FX conversion: fetches the current rate, computes
// source and target amounts, posts a cross-currency double-entry atomically, and
// marks the conversion request as EXECUTED.
func (fs *fxService) ExecuteConversion(ctx context.Context, req ExecuteConversionRequest) (*model.FXConversionRequest, error) {
	timeout := timer.After(ctx, fs.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("ExecuteConversion: %w", errTimeout)
	default:
	}

	conv, err := fs.svc.store.GetFXConversionRequest(ctx, req.RequestID)
	if err != nil {
		return nil, fmt.Errorf("get conversion: %w", err)
	}
	if conv.Status == model.FXStatusExecuted {
		return conv, nil // idempotent
	}
	if conv.Status == model.FXStatusCancelled || conv.Status == model.FXStatusFailed {
		return nil, fmt.Errorf("conversion is in terminal status %s", conv.Status)
	}

	now := model.Now()

	// Obtain best rate for the pair.
	rate, err := fs.svc.store.BestFXRate(ctx, conv.SourceCurrency, conv.TargetCurrency, now.Format(time.RFC3339Nano))
	if err != nil {
		return nil, fmt.Errorf("no fx rate for %s/%s: %w", conv.SourceCurrency, conv.TargetCurrency, err)
	}

	appliedRate := rate.SellRate
	var sourceMinor, targetMinor int64
	if conv.FixedSide == model.FixedSideSource {
		sourceMinor = conv.FixedAmountMinor
		targetMinor = int64(math.Round(float64(sourceMinor) * appliedRate))
	} else {
		targetMinor = conv.FixedAmountMinor
		sourceMinor = int64(math.Round(float64(targetMinor) / appliedRate))
	}

	// Post the cross-currency debit/credit pair atomically.
	srcCurr, _ := finance.Get(conv.SourceCurrency)
	tgtCurr, _ := finance.Get(conv.TargetCurrency)
	result, err := fs.svc.Ledger.PostFXTransfer(ctx, PostFXTransferRequest{
		AccountID:    conv.AccountID,
		FromBucketID: conv.SourceBucketID,
		ToBucketID:   conv.TargetBucketID,
		SourceAmount: finance.New(sourceMinor, srcCurr),
		TargetAmount: finance.New(targetMinor, tgtCurr),
		FXConvID:     conv.RequestID,
		PrincipalID:  req.PrincipalID,
		CorrelationID: req.CorrelationID,
		Narrative:    fmt.Sprintf("FX conversion %s→%s @ %.6f", conv.SourceCurrency, conv.TargetCurrency, appliedRate),
	})
	if err != nil {
		return nil, fmt.Errorf("post fx transfer: %w", err)
	}

	// Update the conversion request to EXECUTED with all execution fields.
	conv.Status = model.FXStatusExecuted
	conv.AppliedRate = &appliedRate
	conv.SourceAmountMinor = &sourceMinor
	conv.TargetAmountMinor = &targetMinor
	conv.RateRecordID = rate.RateID
	conv.ExecutedAt = &now
	conv.DebitEntryID = result.DebitEntry.EntryID
	conv.CreditEntryID = result.CreditEntry.EntryID

	if err := fs.svc.store.UpdateFXConversionStatus(ctx, conv); err != nil {
		return nil, fmt.Errorf("update fx conversion status: %w", err)
	}

	fs.svc.emit(model.NewEvent(model.EventFXConversionExecuted, conv.AccountID,
		req.PrincipalID, req.CorrelationID, map[string]any{
			"request_id":      conv.RequestID,
			"source_currency": conv.SourceCurrency,
			"target_currency": conv.TargetCurrency,
			"applied_rate":    appliedRate,
			"source_amount":   sourceMinor,
			"target_amount":   targetMinor,
		}))

	return conv, nil
}

// GetConversion returns an FX conversion request by ID.
func (fs *fxService) GetConversion(ctx context.Context, requestID model.ID) (*model.FXConversionRequest, error) {
	return fs.svc.store.GetFXConversionRequest(ctx, requestID)
}
