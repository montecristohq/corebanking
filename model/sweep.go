package model

import "time"

// SweepPolicy is an institution-defined sweep policy algorithm.
// Owners select a policy by reference; the engine determines the optimal
// sweep amount at each EoD.
type SweepPolicy struct {
	PolicyID            ID                `json:"policy_id"`
	PolicyName          string            `json:"policy_name"` // e.g. "MAXIMISE_INTEREST"
	Version             string            `json:"version"`
	EffectiveFrom       time.Time         `json:"effective_from"`
	EffectiveTo         *time.Time        `json:"effective_to,omitempty"`
	Description         string            `json:"description"`
	AlgorithmReference  string            `json:"algorithm_reference"`
	Parameters          []PolicyParameter `json:"configurable_parameters"`
	ApplicableTraits    []BucketTypeTrait `json:"applicable_traits"`
}

// PolicyParameter describes a configurable parameter of a sweep policy.
type PolicyParameter struct {
	Name         string `json:"parameter_name"`
	Type         string `json:"parameter_type"` // STRING | NUMBER | BOOLEAN
	DefaultValue string `json:"default_value"`
	Description  string `json:"description"`
}

// SweepRuleDefinition is a bi-temporal reference record of a sweep rule.
// EXPLICIT rules specify precise source, target, amount, and schedule.
// POLICY_BASED rules delegate decisions to a SweepPolicy algorithm.
//
// All sweep rule definitions are reference data; all executions are
// operational data (SweepExecution).
type SweepRuleDefinition struct {
	RuleID    ID    `json:"rule_id"`
	AccountID ID    `json:"account_id"`
	BiTemporalRecord // vt/st time axes + audit

	RuleName string        `json:"rule_name"`
	RuleType SweepRuleType `json:"rule_type"`
	IsActive bool          `json:"is_active"`
	Priority int           `json:"priority"` // lower = evaluated first

	// EXPLICIT rule fields.
	SourceBucketID  ID              `json:"source_bucket_id,omitempty"`
	TargetBucketID  ID              `json:"target_bucket_id,omitempty"`
	Trigger         *SweepTrigger   `json:"trigger,omitempty"`
	AmountType      *SweepAmountType `json:"amount_type,omitempty"`
	FixedAmountMinor     *int64     `json:"fixed_amount_minor,omitempty"`
	ThresholdAmountMinor *int64     `json:"threshold_amount_minor,omitempty"`
	TargetBalanceMinor   *int64     `json:"target_balance_minor,omitempty"`
	Schedule        string          `json:"schedule,omitempty"` // cron expression
	FXProcess       *FXProcess      `json:"fx_process,omitempty"`

	// POLICY_BASED rule fields.
	PolicyID         ID                `json:"policy_id,omitempty"`
	PolicyParameters map[string]string `json:"policy_parameters,omitempty"`

	// Common limits (minor units).
	MaxSingleSweepMinor *int64 `json:"max_single_sweep_minor,omitempty"`
	MinSingleSweepMinor *int64 `json:"min_single_sweep_minor,omitempty"`
}

// SweepExecution is an immutable operational record of a single sweep execution.
// It references the SweepRuleDefinition version that was in force at execution
// time, enabling full explainability of historical sweeps.
type SweepExecution struct {
	ExecutionID    ID                   `json:"execution_id"`
	RuleID         ID                   `json:"rule_id"`
	RuleVtFrom     time.Time            `json:"rule_vt_from"` // which rule version was active
	AccountID      ID                   `json:"account_id"`
	SourceBucketID ID                   `json:"source_bucket_id"`
	TargetBucketID ID                   `json:"target_bucket_id"`
	TriggerType    SweepTrigger         `json:"trigger_type"`
	TriggerContext map[string]any       `json:"trigger_context,omitempty"`
	PolicyID       ID                   `json:"policy_id,omitempty"`
	PolicyRationale string              `json:"policy_rationale,omitempty"`
	SweepAmountMinor int64              `json:"sweep_amount_minor"`
	SourceCurrency string               `json:"source_currency"`
	TargetCurrency string               `json:"target_currency"`
	FXConversionID ID                   `json:"fx_conversion_id,omitempty"`
	DebitEntryID   ID                   `json:"debit_entry_id"`
	CreditEntryID  ID                   `json:"credit_entry_id"`
	ExecutedAt     time.Time            `json:"executed_at"`
	BusinessDay    time.Time            `json:"business_day"`
	Status         SweepExecutionStatus `json:"status"`
	SkipReason     string               `json:"skip_reason,omitempty"`
	FailureReason  string               `json:"failure_reason,omitempty"`
	StFrom         time.Time            `json:"st_from"`
}
