package model

import "time"

// FXRateRecord is an immutable reference record of a published FX rate.
// It is stored independently of conversion requests.
type FXRateRecord struct {
	RateID          ID        `json:"rate_id"`
	BaseCurrency    string    `json:"base_currency"`  // ISO-4217
	QuoteCurrency   string    `json:"quote_currency"` // ISO-4217
	MidRate         float64   `json:"mid_rate"`
	BuyRate         float64   `json:"buy_rate"`
	SellRate        float64   `json:"sell_rate"`
	SpreadBps       float64   `json:"spread_bps"`
	Source          FXProcess `json:"source"`
	SourceReference string    `json:"source_reference,omitempty"`
	ValidFrom       time.Time `json:"valid_from"`
	ValidTo         time.Time `json:"valid_to"`
	CreatedAt       time.Time `json:"created_at"`
}

// FXConversionRequest is an operational record tracking the full lifecycle of
// an FX conversion. It is stored independently of ledger entries; ledger entries
// reference it via FXConversionID. The record is append-only (status transitions
// are the only changes; individual fields are never overwritten).
type FXConversionRequest struct {
	RequestID             ID                 `json:"request_id"`
	AccountID             ID                 `json:"account_id"`
	TriggeringInstruction ID                 `json:"triggering_instruction"`
	InstructionType       FXInstructionType  `json:"instruction_type"`
	SourceBucketID        ID                 `json:"source_bucket_id"`
	TargetBucketID        ID                 `json:"target_bucket_id"`
	SourceCurrency        string             `json:"source_currency"`
	TargetCurrency        string             `json:"target_currency"`
	FixedSide             FixedSide          `json:"fixed_side"`
	FixedAmountMinor      int64              `json:"fixed_amount_minor"`
	FXProcess             FXProcess          `json:"fx_process"`
	Status                FXConversionStatus `json:"status"`

	// Rate information (populated when quote is obtained).
	RateRecordID    ID        `json:"rate_record_id,omitempty"`
	QuotedMidRate   *float64  `json:"quoted_mid_rate,omitempty"`
	QuotedSpreadBps *float64  `json:"quoted_spread_bps,omitempty"`
	AppliedRate     *float64  `json:"applied_rate,omitempty"`
	RateValidFrom   *time.Time `json:"rate_valid_from,omitempty"`
	RateValidTo     *time.Time `json:"rate_valid_to,omitempty"` // quote expiry

	// Calculated amounts (minor units of respective currencies).
	SourceAmountMinor *int64  `json:"source_amount_minor,omitempty"`
	TargetAmountMinor *int64  `json:"target_amount_minor,omitempty"`
	FeeAmountMinor    *int64  `json:"fee_amount_minor,omitempty"`
	FeeCurrency       string  `json:"fee_currency,omitempty"`

	// Quote lifecycle timestamps (for QUOTED_ACCEPTED process).
	QuotePresentedAt *time.Time `json:"quote_presented_at,omitempty"`
	QuoteAcceptedAt  *time.Time `json:"quote_accepted_at,omitempty"`
	QuoteRejectedAt  *time.Time `json:"quote_rejected_at,omitempty"`
	QuoteExpiredAt   *time.Time `json:"quote_expired_at,omitempty"`

	// Execution.
	ExecutedAt        *time.Time `json:"executed_at,omitempty"`
	ProviderReference string     `json:"provider_reference,omitempty"`
	DebitEntryID      ID         `json:"debit_entry_id,omitempty"`
	CreditEntryID     ID         `json:"credit_entry_id,omitempty"`
	FeeEntryID        ID         `json:"fee_entry_id,omitempty"`

	StFrom time.Time `json:"st_from"`
}
