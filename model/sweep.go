package model

import "time"

// SweepPolicy is an institution-defined sweep policy algorithm.
// Owners select a policy by reference; the engine determines the optimal
// sweep amount at each EoD.
type SweepPolicy struct {
	PolicyID           ID                `json:"policy_id"`
	PolicyName         string            `json:"policy_name"`             // e.g. "MAXIMISE_INTEREST"
	Version            string            `json:"version"`                 // semantic version string (e.g. "1.0.0")
	EffectiveFrom      time.Time         `json:"effective_from"`          // when this policy version came into force
	EffectiveTo        *time.Time        `json:"effective_to,omitempty"`  // when superseded; nil = currently active
	Description        string            `json:"description"`             // human-readable summary of the algorithm
	AlgorithmReference string            `json:"algorithm_reference"`     // internal code reference for the algorithm implementation
	Parameters         []PolicyParameter `json:"configurable_parameters"` // configurable parameters accepted by the algorithm
	ApplicableTraits   []BucketTypeTrait `json:"applicable_traits"`       // bucket type traits this policy is designed to operate on
}

// PolicyParameter describes a configurable parameter of a sweep policy.
type PolicyParameter struct {
	Name         string `json:"parameter_name"`  // unique name of the parameter within this policy
	Type         string `json:"parameter_type"`  // value type: STRING, NUMBER, or BOOLEAN
	DefaultValue string `json:"default_value"`   // default value used when not overridden by the rule
	Description  string `json:"description"`     // human-readable explanation of what the parameter controls
}

// SweepRuleDefinition is a bi-temporal reference record of a sweep rule.
// EXPLICIT rules specify precise source, target, amount, and schedule.
// POLICY_BASED rules delegate decisions to a SweepPolicy algorithm.
//
// All sweep rule definitions are reference data; all executions are
// operational data (SweepExecution).
type SweepRuleDefinition struct {
	RuleID    ID    `json:"rule_id"`
	AccountID ID    `json:"account_id"` // account to which this rule belongs
	BiTemporalRecord // vt/st time axes + audit

	RuleName string        `json:"rule_name"`  // human-readable name for the rule
	RuleType SweepRuleType `json:"rule_type"`  // EXPLICIT or POLICY_BASED
	IsActive bool          `json:"is_active"`  // whether the rule is enabled for automatic execution
	Priority int           `json:"priority"`   // lower number = evaluated first during EoD

	// EXPLICIT rule fields.
	SourceBucketID       ID               `json:"source_bucket_id,omitempty"`       // source (debit) bucket
	TargetBucketID       ID               `json:"target_bucket_id,omitempty"`       // destination (credit) bucket
	Trigger              *SweepTrigger    `json:"trigger,omitempty"`               // firing condition; nil = manual only
	AmountType           *SweepAmountType `json:"amount_type,omitempty"`           // amount calculation method; nil = full balance
	FixedAmountMinor     *int64           `json:"fixed_amount_minor,omitempty"`     // required for FIXED amount type
	ThresholdAmountMinor *int64           `json:"threshold_amount_minor,omitempty"` // required for EXCESS_ABOVE_THRESHOLD type
	TargetBalanceMinor   *int64           `json:"target_balance_minor,omitempty"`   // required for TO_TARGET_BALANCE type
	Schedule             string           `json:"schedule,omitempty"`              // cron expression for SCHEDULE trigger
	FXProcess            *FXProcess       `json:"fx_process,omitempty"`            // FX execution process for cross-currency sweeps

	// POLICY_BASED rule fields.
	PolicyID         ID                `json:"policy_id,omitempty"`         // FK → SweepPolicy algorithm to apply
	PolicyParameters map[string]string `json:"policy_parameters,omitempty"` // overrides for configurable policy parameters

	// Common limits (minor units).
	MaxSingleSweepMinor *int64 `json:"max_single_sweep_minor,omitempty"` // upper clamp on sweep amount; nil = no limit
	MinSingleSweepMinor *int64 `json:"min_single_sweep_minor,omitempty"` // minimum threshold below which the sweep is skipped
}

// SweepExecution is an immutable operational record of a single sweep execution.
// It references the SweepRuleDefinition version that was in force at execution
// time, enabling full explainability of historical sweeps.
type SweepExecution struct {
	ExecutionID      ID                   `json:"execution_id"`
	RuleID           ID                   `json:"rule_id"`                        // FK → SweepRuleDefinition that was executed
	RuleVtFrom       time.Time            `json:"rule_vt_from"`                   // valid-time of the rule version active at execution
	AccountID        ID                   `json:"account_id"`
	SourceBucketID   ID                   `json:"source_bucket_id"`               // bucket that was debited
	TargetBucketID   ID                   `json:"target_bucket_id"`               // bucket that was credited
	TriggerType      SweepTrigger         `json:"trigger_type"`                   // how the sweep was triggered
	TriggerContext   map[string]any       `json:"trigger_context,omitempty"`      // contextual metadata (e.g. business_day)
	PolicyID         ID                   `json:"policy_id,omitempty"`            // FK → SweepPolicy used (POLICY_BASED rules only)
	PolicyRationale  string               `json:"policy_rationale,omitempty"`     // algorithm's explanation of the amount chosen
	SweepAmountMinor int64                `json:"sweep_amount_minor"`             // actual amount swept in source currency minor units
	SourceCurrency   string               `json:"source_currency"`                // ISO-4217 currency of the source bucket
	TargetCurrency   string               `json:"target_currency"`                // ISO-4217 currency of the target bucket
	FXConversionID   ID                   `json:"fx_conversion_id,omitempty"`     // FK → FXConversionRequest for cross-currency sweeps
	DebitEntryID     ID                   `json:"debit_entry_id"`                 // FK → debit LedgerEntry
	CreditEntryID    ID                   `json:"credit_entry_id"`                // FK → credit LedgerEntry
	ExecutedAt       time.Time            `json:"executed_at"`                    // when the execution attempt was made
	BusinessDay      time.Time            `json:"business_day"`                   // business day for which the sweep ran
	Status           SweepExecutionStatus `json:"status"`                         // COMPLETED, SKIPPED, FAILED, or PARTIAL
	SkipReason       string               `json:"skip_reason,omitempty"`          // reason the sweep was skipped (SKIPPED status only)
	FailureReason    string               `json:"failure_reason,omitempty"`       // error detail (FAILED status only)
	StFrom           time.Time            `json:"st_from"`                        // system time of insert; immutable
}
