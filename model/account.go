package model

import "time"

// Account is the immutable core record of a banking account.
// All mutable configuration is held in AccountVersion.
// The account's primary currency is permanently derived from the Default Bucket.
type Account struct {
	AccountID       ID            `json:"account_id"`
	OwnershipType   OwnershipType `json:"ownership_type"`    // SOLE, JOINT, or MULTIPLE
	DefaultBucketID ID            `json:"default_bucket_id"` // immutable; set after bucket creation
	OpenedAt        time.Time     `json:"opened_at"`         // immutable
	CreatedAt       time.Time     `json:"created_at"`
	CreatedBy       ID            `json:"created_by"`
}

// AccountVersion is a bi-temporal record of mutable account configuration.
// A new version is created whenever account_name, status, address, or product changes.
type AccountVersion struct {
	VersionID     ID            `json:"version_id"`
	AccountID     ID            `json:"account_id"`
	BiTemporalRecord             // vt/st time axes + audit
	AccountName   string        `json:"account_name"`
	AccountStatus AccountStatus `json:"account_status"`
	AddressID     ID            `json:"address_id"`     // FK → Address; defines account jurisdiction
	ProductCode   string        `json:"product_code"`
	EoDConfigID   ID            `json:"eod_config_id"`  // FK → EndOfDayConfig
	SweepOptimise bool          `json:"sweep_optimise"` // if true: cost-optimised EoD sweep order
	ClosedAt      *time.Time    `json:"closed_at,omitempty"`
	ResidualFundsAccountID ID   `json:"residual_funds_account_id,omitempty"` // external account for residual funds on close
	ChainToken    string        `json:"chain_token"` // tamper-evident chain
}

// AccountOwner is a system-time-versioned record linking an identity to an account.
// Active owners have st_to = nil.
type AccountOwner struct {
	OwnerRecordID             ID         `json:"owner_record_id"`
	AccountID                 ID         `json:"account_id"`
	IdentityID                ID         `json:"identity_id"`
	StFrom                    time.Time  `json:"st_from"`
	StTo                      *time.Time `json:"st_to,omitempty"`
	AddInitiatedByOwnerID     ID         `json:"add_initiated_by_owner_id"` // owner who requested the add (empty for system/open)
	AddedBy                   ID         `json:"added_by"`                  // executing principal
	AddReason                 string     `json:"add_reason"`
	RemoveInitiatedByOwnerID  ID         `json:"remove_initiated_by_owner_id,omitempty"` // owner who requested removal
	RemovedBy                 ID         `json:"removed_by,omitempty"`
	RemoveReason              string     `json:"remove_reason,omitempty"`
}

// AccountUsabilityState is the derived operational capability level of an account.
// It is computed by the Account Usability Service and stored for efficiency.
// It is system-time versioned: when re-evaluated, the current record is closed
// (st_to set) and a new record is inserted.
type AccountUsabilityState struct {
	StateID         ID             `json:"state_id"`
	AccountID       ID             `json:"account_id"`
	ComputedAt      time.Time      `json:"computed_at"`
	UsabilityLevel  UsabilityLevel `json:"usability_level"`
	BlockingReasons []string       `json:"blocking_reasons"`
	StFrom          time.Time      `json:"st_from"`
	StTo            *time.Time     `json:"st_to,omitempty"` // nil = currently active
}

// ExternalIdentifier is a bi-temporal record of an external payment scheme
// identifier for an account (e.g. sort code + account number, IBAN).
type ExternalIdentifier struct {
	IdentifierID ID               `json:"identifier_id"`
	AccountID    ID               `json:"account_id"`
	BiTemporalRecord              // vt/st time axes + audit
	Scheme       IdentifierScheme `json:"scheme"`
	Identifiers  map[string]string `json:"identifiers"` // scheme-specific fields
	IsPrimary    bool             `json:"is_primary"`
}

// StandingOrder is a bi-temporal record of a scheduled outbound payment
// instruction. Always executed against the Default Bucket.
type StandingOrder struct {
	OrderID          ID               `json:"order_id"`
	AccountID        ID               `json:"account_id"`
	BiTemporalRecord                  // vt/st time axes + audit
	PayeeIdentifier  map[string]string `json:"payee_identifier"`
	AmountMinor      int64            `json:"amount_minor"` // in currency's minor units
	Currency         string           `json:"currency"`     // ISO-4217
	Frequency        PaymentFrequency `json:"frequency"`
	FirstPayment     time.Time        `json:"first_payment"`
	LastPayment      *time.Time       `json:"last_payment,omitempty"`
	Reference        string           `json:"reference,omitempty"`
	FXProcess        *FXProcess       `json:"fx_process,omitempty"`
}

// DirectDebitMandate is a bi-temporal record of an authorised pull-payment
// mandate. Collections are always taken from the Default Bucket.
type DirectDebitMandate struct {
	MandateID        ID         `json:"mandate_id"`
	AccountID        ID         `json:"account_id"`
	BiTemporalRecord             // vt/st time axes + audit
	CreditorName     string     `json:"creditor_name"`
	CreditorSchemeID string     `json:"creditor_scheme_id"` // e.g. SUN
	MandateReference string     `json:"mandate_reference"`
	MaxAmountMinor   *int64     `json:"max_amount_minor,omitempty"` // nil = no limit
	Currency         string     `json:"currency"`
}
