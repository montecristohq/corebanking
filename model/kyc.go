package model

import "time"

// KYCJurisdictionRuleSet is reference data describing what must be collected
// and verified for an identity in a given jurisdiction. Versioned independently.
type KYCJurisdictionRuleSet struct {
	RuleSetID          ID            `json:"rule_set_id"`
	JurisdictionCode   string        `json:"jurisdiction_code"`
	IdentityType       *IdentityType `json:"identity_type,omitempty"` // nil = all types
	Version            string        `json:"version"`
	EffectiveFrom      time.Time     `json:"effective_from"`
	EffectiveTo        *time.Time    `json:"effective_to,omitempty"`
	Requirements       []KYCRequirement `json:"requirements"`
	ReviewPeriodMonths int           `json:"review_period_months"`
	Description        string        `json:"description"`
	RegulatoryBasis    string        `json:"regulatory_basis"`
	CreatedBy          string        `json:"created_by"`
	CreatedAt          time.Time     `json:"created_at"`
}

// KYCRequirement describes a single document or check required in a jurisdiction.
type KYCRequirement struct {
	RequirementID  ID              `json:"requirement_id"`
	Type           RequirementType `json:"requirement_type"`
	IsMandatory    bool            `json:"is_mandatory"`
	AlternativeGroup string        `json:"alternative_group,omitempty"`
	MaxAgeDays     *int            `json:"max_age_days,omitempty"`
	Description    string          `json:"description"`
}

// KYCRecord is an immutable operational record of a single KYC review event.
// There is no single status field; status is derived from the most recent record.
type KYCRecord struct {
	KYCRecordID      ID            `json:"kyc_record_id"`
	IdentityID       ID            `json:"identity_id"`
	JurisdictionCode string        `json:"jurisdiction_code"`
	RuleSetID        ID            `json:"rule_set_id"` // version in force at review time
	ReviewType       KYCReviewType `json:"review_type"`
	TriggerEventID   ID            `json:"trigger_event_id,omitempty"`
	InitiatedAt      time.Time     `json:"initiated_at"`
	CompletedAt      *time.Time    `json:"completed_at,omitempty"`
	Outcome          KYCOutcome    `json:"outcome"`
	OutcomeReason    string        `json:"outcome_reason,omitempty"`
	VerificationLevel string       `json:"verification_level,omitempty"`
	ReviewMethod     ReviewMethod  `json:"review_method"`
	ReviewerID       string        `json:"reviewer_id,omitempty"`
	NextReviewDue    *time.Time    `json:"next_review_due,omitempty"`
	Notes            string        `json:"notes,omitempty"`
	StFrom           time.Time     `json:"st_from"` // immutable; set at insert
}

// KYCCheck is an immutable record of a single check performed within a KYC review.
type KYCCheck struct {
	CheckID           ID              `json:"check_id"`
	KYCRecordID       ID              `json:"kyc_record_id"`
	RequirementID     ID              `json:"requirement_id"`
	CheckType         RequirementType `json:"check_type"`
	Provider          string          `json:"provider,omitempty"`
	ProviderReference string          `json:"provider_reference,omitempty"`
	Outcome           CheckOutcome    `json:"outcome"`
	OutcomeDetail     string          `json:"outcome_detail,omitempty"`
	PerformedAt       *time.Time      `json:"performed_at,omitempty"`
	StFrom            time.Time       `json:"st_from"`
}

// KYCDocument is an immutable record of a document submitted for a KYC review.
type KYCDocument struct {
	DocumentID       ID         `json:"document_id"`
	KYCRecordID      ID         `json:"kyc_record_id"`
	RequirementID    ID         `json:"requirement_id"`
	DocumentType     string     `json:"document_type"` // e.g. "PASSPORT", "DRIVING_LICENCE"
	IssuingCountry   string     `json:"issuing_country"`
	IssueDate        *time.Time `json:"issue_date,omitempty"`
	ExpiryDate       *time.Time `json:"expiry_date,omitempty"`
	IsCertified      bool       `json:"is_certified"`
	StorageReference string     `json:"storage_reference"` // secure document store ref
	SubmittedAt      time.Time  `json:"submitted_at"`
	VerifiedAt       *time.Time `json:"verified_at,omitempty"`
	VerifiedBy       string     `json:"verified_by,omitempty"`
	StFrom           time.Time  `json:"st_from"`
}

// KYCTriggerEvent is an immutable record produced by the KYC Trigger Engine.
// It is idempotent by (source_event_id, rule_id).
type KYCTriggerEvent struct {
	TriggerEventID      ID            `json:"trigger_event_id"`
	RuleID              ID            `json:"rule_id"`
	RuleSetVersion      string        `json:"rule_set_version"`
	SourceEventID       ID            `json:"source_event_id"`
	SourceEventType     EventType     `json:"source_event_type"`
	IdentityID          ID            `json:"identity_id"`
	AccountID           ID            `json:"account_id,omitempty"`
	JurisdictionCode    string        `json:"jurisdiction_code"`
	ReviewUrgency       ReviewUrgency `json:"review_urgency"`
	ReviewTypes         []KYCReviewType `json:"review_types"`
	EvaluationTimestamp time.Time     `json:"evaluation_timestamp"`
	Suppressed          bool          `json:"suppressed"`
	SuppressionReason   string        `json:"suppression_reason,omitempty"`
	StFrom              time.Time     `json:"st_from"`
}

// IdentityKYCStatus is a computed view of an identity's current KYC standing
// across all jurisdictions.
type IdentityKYCStatus struct {
	IdentityID  ID                       `json:"identity_id"`
	Jurisdictions []JurisdictionKYCStatus `json:"jurisdictions"`
	OverallLevel  UsabilityLevel          `json:"overall_usability"`
}

// JurisdictionKYCStatus summarises KYC state for a single jurisdiction.
type JurisdictionKYCStatus struct {
	JurisdictionCode    string        `json:"jurisdiction_code"`
	AddressRole         AddressRole   `json:"address_role"`
	CurrentOutcome      KYCOutcome    `json:"current_outcome"`
	VerificationLevel   string        `json:"verification_level,omitempty"`
	LastReviewCompleted *time.Time    `json:"last_review_completed,omitempty"`
	NextReviewDue       *time.Time    `json:"next_review_due,omitempty"`
	InProgressReviewID  ID            `json:"in_progress_review_id,omitempty"`
}
