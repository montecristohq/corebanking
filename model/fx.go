package model

import "time"

// FXRateRecord is an immutable reference record of a published FX rate.
// It is stored independently of conversion requests.
type FXRateRecord struct {
	RateID          ID        `json:"rate_id"`
	BaseCurrency    string    `json:"base_currency"`             // ISO-4217 base currency (e.g. "GBP")
	QuoteCurrency   string    `json:"quote_currency"`            // ISO-4217 quote currency (e.g. "EUR")
	MidRate         float64   `json:"mid_rate"`                  // mid-market rate (quote units per one base unit)
	BuyRate         float64   `json:"buy_rate"`                  // rate at which the institution buys base currency
	SellRate        float64   `json:"sell_rate"`                 // rate at which the institution sells base currency
	SpreadBps       float64   `json:"spread_bps"`                // bid-ask spread in basis points
	Source          FXProcess `json:"source"`                    // process that produced this rate
	SourceReference string    `json:"source_reference,omitempty"` // provider's rate ID or feed reference (optional)
	ValidFrom       time.Time `json:"valid_from"`                // start of the rate's validity window (inclusive)
	ValidTo         time.Time `json:"valid_to"`                  // end of the rate's validity window (exclusive)
	CreatedAt       time.Time `json:"created_at"`                // when this record was persisted
}

// FXConversionRequest is an operational record tracking the full lifecycle of
// an FX conversion. It is stored independently of ledger entries; ledger entries
// reference it via FXConversionID. The record is append-only (status transitions
// are the only changes; individual fields are never overwritten).
type FXConversionRequest struct {
	RequestID             ID                 `json:"request_id"`
	AccountID             ID                 `json:"account_id"`
	TriggeringInstruction ID                 `json:"triggering_instruction"`  // ID of the sweep rule, standing order, or user action that initiated this
	InstructionType       FXInstructionType  `json:"instruction_type"`        // type of instruction that triggered the conversion
	SourceBucketID        ID                 `json:"source_bucket_id"`        // bucket being debited in the source currency
	TargetBucketID        ID                 `json:"target_bucket_id"`        // bucket being credited in the target currency
	SourceCurrency        string             `json:"source_currency"`         // ISO-4217 source currency code
	TargetCurrency        string             `json:"target_currency"`         // ISO-4217 target currency code
	FixedSide             FixedSide          `json:"fixed_side"`              // whether SOURCE or TARGET amount is fixed
	FixedAmountMinor      int64              `json:"fixed_amount_minor"`      // amount on the fixed side in its currency's minor units
	FXProcess             FXProcess          `json:"fx_process"`              // execution process (LIVE_RATE, QUOTED_ACCEPTED, etc.)
	Status                FXConversionStatus `json:"status"`                  // lifecycle state of the conversion

	// Rate information (populated when a quote is obtained).
	RateRecordID    ID         `json:"rate_record_id,omitempty"`    // FK → FXRateRecord used for this conversion
	QuotedMidRate   *float64   `json:"quoted_mid_rate,omitempty"`   // mid-market rate at quote time
	QuotedSpreadBps *float64   `json:"quoted_spread_bps,omitempty"` // spread in basis points at quote time
	AppliedRate     *float64   `json:"applied_rate,omitempty"`      // actual rate applied (buy or sell side)
	RateValidFrom   *time.Time `json:"rate_valid_from,omitempty"`   // start of the quoted rate's validity window
	RateValidTo     *time.Time `json:"rate_valid_to,omitempty"`     // end of the quoted rate's validity window (quote expiry)

	// Calculated amounts (minor units of respective currencies).
	SourceAmountMinor *int64 `json:"source_amount_minor,omitempty"` // amount debited from the source bucket
	TargetAmountMinor *int64 `json:"target_amount_minor,omitempty"` // amount credited to the target bucket
	FeeAmountMinor    *int64 `json:"fee_amount_minor,omitempty"`    // FX fee in minor units (optional)
	FeeCurrency       string `json:"fee_currency,omitempty"`        // currency of the fee (optional)

	// Quote lifecycle timestamps (for QUOTED_ACCEPTED process).
	QuotePresentedAt *time.Time `json:"quote_presented_at,omitempty"` // when the quote was shown to the customer
	QuoteAcceptedAt  *time.Time `json:"quote_accepted_at,omitempty"`  // when the customer accepted the quote
	QuoteRejectedAt  *time.Time `json:"quote_rejected_at,omitempty"`  // when the customer rejected the quote
	QuoteExpiredAt   *time.Time `json:"quote_expired_at,omitempty"`   // when the quote expired without a decision

	// Execution.
	ExecutedAt        *time.Time `json:"executed_at,omitempty"`        // when the conversion was executed
	ProviderReference string     `json:"provider_reference,omitempty"` // external FX provider's reference (optional)
	DebitEntryID      ID         `json:"debit_entry_id,omitempty"`     // FK → source-side LedgerEntry
	CreditEntryID     ID         `json:"credit_entry_id,omitempty"`    // FK → target-side LedgerEntry
	FeeEntryID        ID         `json:"fee_entry_id,omitempty"`       // FK → fee LedgerEntry (optional)

	StFrom time.Time `json:"st_from"` // system time of insert; immutable
}
