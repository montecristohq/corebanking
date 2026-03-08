package model

import "time"

// Transaction groups a set of related LedgerEntry records (typically a debit/credit
// pair, plus any associated fee entries). Immutable once created.
type Transaction struct {
	TransactionID ID                `json:"transaction_id"`
	AccountID     ID                `json:"account_id"`
	InstructionID ID                `json:"instruction_id,omitempty"` // FK → source instruction (standing order, sweep, etc.)
	OriginType    OriginType        `json:"origin_type"`              // classification of what initiated this transaction
	InitiatedBy   ID                `json:"initiated_by"`             // operator or system identity that initiated the transaction
	InitiatedAt   time.Time         `json:"initiated_at"`             // when the transaction was created
	Status        TransactionStatus `json:"status"`                   // PENDING, SETTLED, REVERSED, FAILED, or CANCELLED
	EntryIDs      []ID              `json:"entries"`                  // IDs of all LedgerEntry records in this transaction
	SettledAt     *time.Time        `json:"settled_at,omitempty"`     // when the transaction reached SETTLED status; nil = not yet settled
	StFrom        time.Time         `json:"st_from"`                  // system time of insert; immutable
}

// LedgerEntry is a single immutable debit or credit record against a bucket.
// Entries are always created in pairs (debit + credit) linked via RelatedEntryID.
// Corrections are made by posting new reversal entries; the original is never modified.
//
// ChainToken provides tamper-evident integrity per bucket: each entry chains from
// the previous entry on the same bucket via a signed hash.
type LedgerEntry struct {
	EntryID          ID         `json:"entry_id"`
	BucketID         ID         `json:"bucket_id"`
	AccountID        ID         `json:"account_id"`
	TransactionID    ID         `json:"transaction_id"`
	EntryType        EntryType  `json:"entry_type"`
	AmountMinor      int64      `json:"amount_minor"` // positive; direction from EntryType
	Currency         string     `json:"currency"`
	OriginType       OriginType `json:"origin_type"`
	PrincipalID      ID         `json:"principal_id"`
	BalanceBefore    int64      `json:"balance_before"` // minor units
	BalanceAfter     int64      `json:"balance_after"`
	ValueDate        time.Time  `json:"value_date"`
	BookingDatetime  time.Time  `json:"booking_datetime"`
	BusinessDay      *time.Time `json:"business_day,omitempty"` // set during EoD
	Narrative        string     `json:"narrative"`
	PaymentReference string     `json:"payment_reference,omitempty"`
	FXConversionID   ID         `json:"fx_conversion_id,omitempty"`
	RelatedEntryID   ID         `json:"related_entry_id,omitempty"` // paired entry
	MandateID        ID         `json:"mandate_id,omitempty"`
	SweepExecutionID ID         `json:"sweep_execution_id,omitempty"`
	IsReversed       bool       `json:"is_reversed"`
	ReversalEntryID  ID         `json:"reversal_entry_id,omitempty"`
	StFrom           time.Time  `json:"st_from"` // set at insert; immutable
	ChainToken       string     `json:"chain_token"` // per-bucket tamper-evident chain
}
