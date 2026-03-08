package model

import "time"

// BucketDefinition is the immutable core record of a sub-account (bucket).
// Currency is set at creation and never changes; to hold a different currency
// a new bucket must be created. The Default Bucket (is_default = true) is
// permanently designated at account creation and cannot be changed.
type BucketDefinition struct {
	BucketID  ID        `json:"bucket_id"`
	AccountID ID        `json:"account_id"` // immutable
	Currency  string    `json:"currency"`   // ISO-4217; immutable
	IsDefault bool      `json:"is_default"` // immutable
	OpenedAt  time.Time `json:"opened_at"`  // immutable
	CreatedAt time.Time `json:"created_at"`
	CreatedBy ID        `json:"created_by"`
}

// BucketVersion is a bi-temporal record of mutable bucket configuration.
// Changes to name, status, traits, or linked configurations create a new version.
type BucketVersion struct {
	VersionID           ID               `json:"version_id"`
	BucketID            ID               `json:"bucket_id"`
	BiTemporalRecord                     // vt/st time axes + audit
	BucketName          string           `json:"bucket_name"`
	BucketStatus        BucketStatus     `json:"bucket_status"`
	TypeTraits          []BucketTypeTrait `json:"type_traits"`
	RuleSetID           ID               `json:"rule_set_id"`
	InterestStructureID ID               `json:"interest_structure_id,omitempty"`
	FeeScheduleID       ID               `json:"fee_schedule_id,omitempty"`
	OverdraftConfigID   ID               `json:"overdraft_config_id,omitempty"`
	DisplayOrder        int              `json:"display_order"`
	ChainToken          string           `json:"chain_token"` // tamper-evident chain
}

// PartialWithdrawalConfig defines early-withdrawal terms for FIXED_TERM buckets.
type PartialWithdrawalConfig struct {
	AllowedWithdrawalsPerTerm *int     `json:"allowed_withdrawals_per_term,omitempty"`
	MaxWithdrawalPctPerEvent  *float64 `json:"max_withdrawal_pct_per_event,omitempty"`
	MaxWithdrawalPctPerTerm   *float64 `json:"max_withdrawal_pct_per_term,omitempty"`
	MinResidualBalance        *int64   `json:"min_residual_balance,omitempty"` // minor units
}

// BucketRuleSet is an immutable record of operational rules for a bucket.
// It is referenced by BucketVersion.RuleSetID. When rules change, a new
// BucketRuleSet is created and a new BucketVersion references it.
type BucketRuleSet struct {
	RuleSetID   ID        `json:"rule_set_id"`
	CreatedAt   time.Time `json:"created_at"`
	CreatedBy   ID        `json:"created_by"`
	Description string    `json:"description"`

	// Balance constraints (in currency's minor units; nil = no constraint).
	MinBalance *int64 `json:"min_balance,omitempty"`
	MaxBalance *int64 `json:"max_balance,omitempty"`

	// Single-transaction limits (minor units; nil = no limit).
	MinTransactionDebit  *int64 `json:"min_transaction_debit,omitempty"`
	MaxTransactionDebit  *int64 `json:"max_transaction_debit,omitempty"`
	MinTransactionCredit *int64 `json:"min_transaction_credit,omitempty"`
	MaxTransactionCredit *int64 `json:"max_transaction_credit,omitempty"`

	// Rolling volume limits (minor units; nil = no limit).
	DailyDebitLimit   *int64 `json:"daily_debit_limit,omitempty"`
	MonthlyDebitLimit *int64 `json:"monthly_debit_limit,omitempty"`
	DailyCreditLimit  *int64 `json:"daily_credit_limit,omitempty"`
	MonthlyCreditLimit *int64 `json:"monthly_credit_limit,omitempty"`

	// Origin restrictions (empty = all allowed).
	AllowedDebitOrigins  []OriginType `json:"allowed_debit_origins"`
	AllowedCreditOrigins []OriginType `json:"allowed_credit_origins"`

	// NOTICE_PERIOD trait: mandatory when trait is present.
	WithdrawalNoticeDays *int `json:"withdrawal_notice_days,omitempty"`

	// FIXED_TERM trait: mandatory when trait is present.
	MaturityDate            *time.Time               `json:"maturity_date,omitempty"`
	PartialWithdrawalConfig *PartialWithdrawalConfig  `json:"partial_withdrawal_config,omitempty"`

	// INVESTMENT_WINDOW trait.
	InvestmentWindowOpen  *time.Time `json:"investment_window_open,omitempty"`
	InvestmentWindowClose *time.Time `json:"investment_window_close,omitempty"`

	// ESCROW trait.
	EscrowPurpose          string `json:"escrow_purpose,omitempty"`
	EscrowReleaseCondition string `json:"escrow_release_condition,omitempty"`

	// Authentication.
	RequiresOwnerAuth bool `json:"requires_owner_auth"`
	CoolingOffHours   *int `json:"cooling_off_hours,omitempty"`
}

// BucketBalance is the operational record of a bucket's current balances.
// It is never updated in place; each change creates a new record with
// st_to set on the previous. All amounts are in the bucket's minor units.
type BucketBalance struct {
	BalanceID        ID         `json:"balance_id"`
	BucketID         ID         `json:"bucket_id"`
	AccountID        ID         `json:"account_id"`
	StFrom           time.Time  `json:"st_from"`
	StTo             *time.Time `json:"st_to,omitempty"` // nil = current balance
	CurrentBalance   int64      `json:"current_balance"`
	AvailableBalance int64      `json:"available_balance"`
	ReservedAmount   int64      `json:"reserved_amount"`
	AccruedInterest  int64      `json:"accrued_interest"`
	AccruedFees      int64      `json:"accrued_fees"`
	Currency         string     `json:"currency"` // denormalised from BucketDefinition
}

// InterestTier defines the annual rate for a given balance range.
// ToBalance == nil means the tier applies to all higher balances.
type InterestTier struct {
	FromBalance int64   `json:"from_balance"` // minor units
	ToBalance   *int64  `json:"to_balance,omitempty"`
	AnnualRate  float64 `json:"annual_rate"` // e.g. 0.0425 = 4.25%
}

// InterestStructure is a versioned reference record defining how interest
// accrues and is paid on a bucket. Immutable once created.
type InterestStructure struct {
	StructureID       ID               `json:"structure_id"`
	CreatedAt         time.Time        `json:"created_at"`
	CreatedBy         ID               `json:"created_by"`
	Description       string           `json:"description"`
	StructureType     InterestType     `json:"structure_type"`
	Tiers             []InterestTier   `json:"tiers"`
	AccrualBasis      AccrualBasis     `json:"accrual_basis"`
	PaymentFrequency  PaymentFrequency `json:"payment_frequency"`
	PaymentBucketID   ID               `json:"payment_bucket_id,omitempty"`
	Compounding       bool             `json:"compounding"`
	RateType          RateType         `json:"rate_type"`
	BaseRateReference string           `json:"base_rate_reference,omitempty"`
	MarginBps         *float64         `json:"margin_bps,omitempty"`
	EffectiveFrom     time.Time        `json:"effective_from"`
	EffectiveTo       *time.Time       `json:"effective_to,omitempty"`
}

// FeeTier defines the rate or flat amount for a given value range.
type FeeTier struct {
	FromAmount  int64   `json:"from_amount"` // minor units
	ToAmount    *int64  `json:"to_amount,omitempty"`
	RateOrFlat  float64 `json:"rate_or_flat"`
}

// FeeRule defines a single fee trigger and how the fee is calculated.
type FeeRule struct {
	FeeRuleID      ID         `json:"fee_rule_id"`
	Trigger        FeeTrigger `json:"trigger"`
	FeeType        FeeType    `json:"fee_type"`
	FlatAmount     *int64     `json:"flat_amount,omitempty"`   // minor units
	PercentageRate *float64   `json:"percentage_rate,omitempty"`
	Tiers          []FeeTier  `json:"tiers,omitempty"`
	Currency       string     `json:"currency"`
	ChargeToBucket ID         `json:"charge_to_bucket,omitempty"` // nil = same bucket
	CapAmount      *int64     `json:"cap_amount,omitempty"`
	FloorAmount    *int64     `json:"floor_amount,omitempty"`
	Description    string     `json:"description"`
}

// FeeSchedule is a versioned set of fee rules referenced by a BucketVersion.
// Immutable once created; changes create a new schedule.
type FeeSchedule struct {
	ScheduleID    ID         `json:"schedule_id"`
	CreatedAt     time.Time  `json:"created_at"`
	CreatedBy     ID         `json:"created_by"`
	Description   string     `json:"description"`
	Fees          []FeeRule  `json:"fees"`
	EffectiveFrom time.Time  `json:"effective_from"`
	EffectiveTo   *time.Time `json:"effective_to,omitempty"`
}

// OverdraftConfig is a versioned reference record defining overdraft terms.
// Applicable only when OVERDRAFT_ELIGIBLE trait is present.
type OverdraftConfig struct {
	ConfigID              ID        `json:"config_id"`
	CreatedAt             time.Time `json:"created_at"`
	CreatedBy             ID        `json:"created_by"`
	Description           string    `json:"description"`
	AuthorisedLimit       int64     `json:"authorised_limit"` // minor units
	BufferAmount          int64     `json:"buffer_amount"`
	UnauthorisedThreshold int64     `json:"unauthorised_threshold"`
	GracePeriodHours      int       `json:"grace_period_hours"`
	AuthorisedInterestID  ID        `json:"authorised_interest_id"`
	UnauthorisedInterestID ID       `json:"unauthorised_interest_id"`
	RequiresCreditCheck   bool      `json:"requires_credit_check"`
	CreditCheckReference  string    `json:"credit_check_reference,omitempty"`
	AnnualReviewDate      *time.Time `json:"annual_review_date,omitempty"`
}

// AvailableBalance computes the available balance for a bucket, incorporating
// the overdraft facility when applicable.
func AvailableBalance(current, reserved, overdraftLimit int64) int64 {
	return current + overdraftLimit - reserved
}
