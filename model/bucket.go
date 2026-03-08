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
	VersionID           ID                `json:"version_id"`
	BucketID            ID                `json:"bucket_id"`
	BiTemporalRecord                      // vt/st time axes + audit
	BucketName          string            `json:"bucket_name"`                         // human-readable name for the bucket
	BucketStatus        BucketStatus      `json:"bucket_status"`                       // ACTIVE, FROZEN, PENDING_CLOSURE, or CLOSED
	TypeTraits          []BucketTypeTrait `json:"type_traits"`                         // behavioural traits assigned to this bucket version
	RuleSetID           ID                `json:"rule_set_id"`                         // FK → BucketRuleSet governing operational limits
	InterestStructureID ID                `json:"interest_structure_id,omitempty"`     // FK → InterestStructure; nil if no interest applies
	FeeScheduleID       ID                `json:"fee_schedule_id,omitempty"`           // FK → FeeSchedule; nil if no fees apply
	OverdraftConfigID   ID                `json:"overdraft_config_id,omitempty"`       // FK → OverdraftConfig; nil if overdraft not enabled
	DisplayOrder        int               `json:"display_order"`                       // ordering hint for UI display (lower = higher in list)
	ChainToken          string            `json:"chain_token"`                         // tamper-evident chain hash linking version history
}

// PartialWithdrawalConfig defines early-withdrawal terms for FIXED_TERM buckets.
type PartialWithdrawalConfig struct {
	AllowedWithdrawalsPerTerm *int     `json:"allowed_withdrawals_per_term,omitempty"` // max number of partial withdrawals allowed per term; nil = unlimited
	MaxWithdrawalPctPerEvent  *float64 `json:"max_withdrawal_pct_per_event,omitempty"` // max percentage of the balance that can be withdrawn in a single event
	MaxWithdrawalPctPerTerm   *float64 `json:"max_withdrawal_pct_per_term,omitempty"`  // max cumulative percentage that can be withdrawn over the full term
	MinResidualBalance        *int64   `json:"min_residual_balance,omitempty"`          // minimum balance that must remain after a withdrawal (minor units)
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
	CurrentBalance   int64      `json:"current_balance"`   // posted balance including all settled entries
	AvailableBalance int64      `json:"available_balance"` // current_balance − reserved_amount (+ overdraft if applicable)
	ReservedAmount   int64      `json:"reserved_amount"`   // funds held against pending debits
	AccruedInterest  int64      `json:"accrued_interest"`  // interest accrued but not yet posted to the ledger
	AccruedFees      int64      `json:"accrued_fees"`      // fees accrued but not yet posted to the ledger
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
	Description       string           `json:"description"`                        // human-readable summary of the interest structure
	StructureType     InterestType     `json:"structure_type"`                     // CREDIT_TIERED, CREDIT_FLAT, OVERDRAFT_AUTHORISED, etc.
	Tiers             []InterestTier   `json:"tiers"`                              // balance tiers defining the rate schedule
	AccrualBasis      AccrualBasis     `json:"accrual_basis"`                      // day-count convention (ACT_365, ACT_360, etc.)
	PaymentFrequency  PaymentFrequency `json:"payment_frequency"`                  // how often accrued interest is posted (MONTHLY, AT_MATURITY, etc.)
	PaymentBucketID   ID               `json:"payment_bucket_id,omitempty"`        // bucket to which interest is credited; nil = same bucket
	Compounding       bool             `json:"compounding"`                        // true if interest compounds at each payment date
	RateType          RateType         `json:"rate_type"`                          // FIXED, VARIABLE, TRACKER, or AER_PUBLISHED
	BaseRateReference string           `json:"base_rate_reference,omitempty"`      // reference rate name for TRACKER/VARIABLE (e.g. "BOE_BASE")
	MarginBps         *float64         `json:"margin_bps,omitempty"`               // spread above/below the base rate in basis points
	EffectiveFrom     time.Time        `json:"effective_from"`                     // when this structure came into effect
	EffectiveTo       *time.Time       `json:"effective_to,omitempty"`             // when superseded; nil = currently active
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
	Trigger        FeeTrigger `json:"trigger"`                         // event that causes this fee to be charged
	FeeType        FeeType    `json:"fee_type"`                        // FLAT, PERCENTAGE, TIERED, or MINIMUM
	FlatAmount     *int64     `json:"flat_amount,omitempty"`           // fixed fee amount in minor units (FLAT type)
	PercentageRate *float64   `json:"percentage_rate,omitempty"`       // rate for PERCENTAGE or MINIMUM types (e.g. 0.005 = 0.5%)
	Tiers          []FeeTier  `json:"tiers,omitempty"`                 // rate tiers for TIERED type
	Currency       string     `json:"currency"`                        // ISO-4217 currency of the fee
	ChargeToBucket ID         `json:"charge_to_bucket,omitempty"`      // bucket debited for the fee; nil = same as triggering bucket
	CapAmount      *int64     `json:"cap_amount,omitempty"`            // maximum fee amount in minor units; nil = no cap
	FloorAmount    *int64     `json:"floor_amount,omitempty"`          // minimum fee amount in minor units (MINIMUM type floor)
	Description    string     `json:"description"`                     // human-readable description of the fee rule
}

// FeeSchedule is a versioned set of fee rules referenced by a BucketVersion.
// Immutable once created; changes create a new schedule.
type FeeSchedule struct {
	ScheduleID    ID         `json:"schedule_id"`
	CreatedAt     time.Time  `json:"created_at"`
	CreatedBy     ID         `json:"created_by"`
	Description   string     `json:"description"`              // human-readable summary of the fee schedule
	Fees          []FeeRule  `json:"fees"`                     // ordered list of fee rules in this schedule
	EffectiveFrom time.Time  `json:"effective_from"`           // when this schedule came into effect
	EffectiveTo   *time.Time `json:"effective_to,omitempty"`   // when superseded; nil = currently active
}

// OverdraftConfig is a versioned reference record defining overdraft terms.
// Applicable only when OVERDRAFT_ELIGIBLE trait is present.
type OverdraftConfig struct {
	ConfigID               ID         `json:"config_id"`
	CreatedAt              time.Time  `json:"created_at"`
	CreatedBy              ID         `json:"created_by"`
	Description            string     `json:"description"`                          // human-readable summary of the overdraft terms
	AuthorisedLimit        int64      `json:"authorised_limit"`                     // maximum authorised overdraft in minor units
	BufferAmount           int64      `json:"buffer_amount"`                        // informal buffer above the limit before charges begin
	UnauthorisedThreshold  int64      `json:"unauthorised_threshold"`               // balance at which unauthorised overdraft interest kicks in
	GracePeriodHours       int        `json:"grace_period_hours"`                   // hours before unauthorised overdraft fees are applied
	AuthorisedInterestID   ID         `json:"authorised_interest_id"`               // FK → InterestStructure for authorised overdraft interest
	UnauthorisedInterestID ID         `json:"unauthorised_interest_id"`             // FK → InterestStructure for unauthorised overdraft interest
	RequiresCreditCheck    bool       `json:"requires_credit_check"`                // true if a credit check must be passed before granting the facility
	CreditCheckReference   string     `json:"credit_check_reference,omitempty"`     // reference to the credit check result (optional)
	AnnualReviewDate       *time.Time `json:"annual_review_date,omitempty"`         // when the facility is next due for review; nil = no scheduled review
}

// AvailableBalance computes the available balance for a bucket, incorporating
// the overdraft facility when applicable.
func AvailableBalance(current, reserved, overdraftLimit int64) int64 {
	return current + overdraftLimit - reserved
}
