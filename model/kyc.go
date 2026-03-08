package model

import "time"

// KYCJurisdictionRuleSet is reference data describing what must be collected
// and verified for an identity in a given jurisdiction. Versioned independently.
type KYCJurisdictionRuleSet struct {
	RuleSetID          ID               `json:"rule_set_id"`
	JurisdictionCode   string           `json:"jurisdiction_code"`               // jurisdiction this rule set governs (e.g. "GB")
	IdentityType       *IdentityType    `json:"identity_type,omitempty"`         // nil = applies to all identity types
	Version            string           `json:"version"`                         // semantic version string (e.g. "2.1.0")
	EffectiveFrom      time.Time        `json:"effective_from"`                  // when this rule set version came into force
	EffectiveTo        *time.Time       `json:"effective_to,omitempty"`          // when this version was superseded; nil = current
	Requirements       []KYCRequirement `json:"requirements"`                    // ordered list of checks required for compliance
	ReviewPeriodMonths int              `json:"review_period_months"`            // standard periodic review cadence in months
	Description        string           `json:"description"`                     // human-readable summary of the rule set
	RegulatoryBasis    string           `json:"regulatory_basis"`                // regulation or directive that mandates these requirements
	CreatedBy          string           `json:"created_by"`                      // identifier of the operator who published this version
	CreatedAt          time.Time        `json:"created_at"`                      // when this version was published
}

// KYCRequirement describes a single document or check required in a jurisdiction.
type KYCRequirement struct {
	RequirementID    ID              `json:"requirement_id"`
	Type             RequirementType `json:"requirement_type"`            // IDENTITY_DOCUMENT, BIOMETRIC, etc.
	IsMandatory      bool            `json:"is_mandatory"`                // false = at least one in the AlternativeGroup must pass
	AlternativeGroup string          `json:"alternative_group,omitempty"` // non-empty = one of several equivalent requirements
	MaxAgeDays       *int            `json:"max_age_days,omitempty"`      // maximum age of the evidence in days; nil = no limit
	Description      string          `json:"description"`                 // human-readable description of what must be collected
}

// KYCRecord is an immutable operational record of a single KYC review event.
// There is no single status field; status is derived from the most recent record.
type KYCRecord struct {
	KYCRecordID       ID            `json:"kyc_record_id"`
	IdentityID        ID            `json:"identity_id"`
	JurisdictionCode  string        `json:"jurisdiction_code"`            // jurisdiction under which the review was conducted
	RuleSetID         ID            `json:"rule_set_id"`                  // rule set version in force at review initiation
	ReviewType        KYCReviewType `json:"review_type"`                  // INITIAL, PERIODIC, TRIGGERED, etc.
	TriggerEventID    ID            `json:"trigger_event_id,omitempty"`   // FK → KYCTriggerEvent that caused this review
	InitiatedAt       time.Time     `json:"initiated_at"`                 // when the review was opened
	CompletedAt       *time.Time    `json:"completed_at,omitempty"`       // when the review reached a terminal outcome; nil = in progress
	Outcome           KYCOutcome    `json:"outcome"`                      // current or final outcome of the review
	OutcomeReason     string        `json:"outcome_reason,omitempty"`     // human-readable explanation of the outcome
	VerificationLevel string        `json:"verification_level,omitempty"` // level of verification achieved (e.g. "STANDARD", "ENHANCED")
	ReviewMethod      ReviewMethod  `json:"review_method"`                // AUTOMATED, MANUAL, or HYBRID
	ReviewerID        string        `json:"reviewer_id,omitempty"`        // identifier of the human or system reviewer
	NextReviewDue     *time.Time    `json:"next_review_due,omitempty"`    // scheduled date for the next periodic review
	Notes             string        `json:"notes,omitempty"`              // free-text reviewer notes
	StFrom            time.Time     `json:"st_from"`                      // system time of insert; immutable
}

// KYCCheck is an immutable record of a single check performed within a KYC review.
type KYCCheck struct {
	CheckID           ID              `json:"check_id"`
	KYCRecordID       ID              `json:"kyc_record_id"`                 // FK → KYCRecord this check belongs to
	RequirementID     ID              `json:"requirement_id"`                // FK → KYCRequirement being satisfied
	CheckType         RequirementType `json:"check_type"`                    // type of check performed
	Provider          string          `json:"provider,omitempty"`            // third-party provider name (optional)
	ProviderReference string          `json:"provider_reference,omitempty"`  // provider's transaction reference (optional)
	Outcome           CheckOutcome    `json:"outcome"`                       // PASS, FAIL, REFER, or INCONCLUSIVE
	OutcomeDetail     string          `json:"outcome_detail,omitempty"`      // additional detail from the provider (optional)
	PerformedAt       *time.Time      `json:"performed_at,omitempty"`        // when the check was performed; nil = at insert time
	StFrom            time.Time       `json:"st_from"`                       // system time of insert; immutable
}

// KYCDocument is an immutable record of a document submitted for a KYC review.
type KYCDocument struct {
	DocumentID       ID         `json:"document_id"`
	KYCRecordID      ID         `json:"kyc_record_id"`                 // FK → KYCRecord this document supports
	RequirementID    ID         `json:"requirement_id"`                // FK → KYCRequirement being satisfied
	DocumentType     string     `json:"document_type"`                 // e.g. "PASSPORT", "DRIVING_LICENCE"
	IssuingCountry   string     `json:"issuing_country"`               // ISO-3166-1 Alpha-2 country that issued the document
	IssueDate        *time.Time `json:"issue_date,omitempty"`          // date the document was issued (optional)
	ExpiryDate       *time.Time `json:"expiry_date,omitempty"`         // date the document expires; nil = does not expire
	IsCertified      bool       `json:"is_certified"`                  // true if a certified copy was provided
	StorageReference string     `json:"storage_reference"`             // reference to the document in the secure document store
	SubmittedAt      time.Time  `json:"submitted_at"`                  // when the document was submitted
	VerifiedAt       *time.Time `json:"verified_at,omitempty"`         // when the document was verified; nil = pending
	VerifiedBy       string     `json:"verified_by,omitempty"`         // identifier of the verifier (optional)
	StFrom           time.Time  `json:"st_from"`                       // system time of insert; immutable
}

// KYCTriggerEvent is an immutable record produced by the KYC Trigger Engine.
// It is idempotent by (source_event_id, rule_id).
type KYCTriggerEvent struct {
	TriggerEventID      ID              `json:"trigger_event_id"`
	RuleID              ID              `json:"rule_id"`                         // FK → the trigger rule that fired
	RuleSetVersion      string          `json:"rule_set_version"`                // version of the trigger rule set evaluated
	SourceEventID       ID              `json:"source_event_id"`                 // FK → DomainEvent that caused the trigger
	SourceEventType     EventType       `json:"source_event_type"`               // type of the domain event (e.g. IdentityLegalNameChanged)
	IdentityID          ID              `json:"identity_id"`                     // identity requiring KYC review
	AccountID           ID              `json:"account_id,omitempty"`            // associated account (optional)
	JurisdictionCode    string          `json:"jurisdiction_code"`               // jurisdiction for which review is required
	ReviewUrgency       ReviewUrgency   `json:"review_urgency"`                  // IMMEDIATE, HIGH, STANDARD, or LOW
	ReviewTypes         []KYCReviewType `json:"review_types"`                    // one or more review types recommended
	EvaluationTimestamp time.Time       `json:"evaluation_timestamp"`            // when the trigger engine evaluated this event
	Suppressed          bool            `json:"suppressed"`                      // true if the trigger was suppressed (e.g. review already in progress)
	SuppressionReason   string          `json:"suppression_reason,omitempty"`    // reason for suppression (optional)
	StFrom              time.Time       `json:"st_from"`                         // system time of insert; immutable
}

// IdentityKYCStatus is a computed view of an identity's current KYC standing
// across all jurisdictions.
type IdentityKYCStatus struct {
	IdentityID    ID                      `json:"identity_id"`
	Jurisdictions []JurisdictionKYCStatus `json:"jurisdictions"`  // per-jurisdiction KYC status for all active addresses
	OverallLevel  UsabilityLevel          `json:"overall_usability"` // derived from the most restrictive jurisdiction outcome
}

// JurisdictionKYCStatus summarises KYC state for a single jurisdiction.
type JurisdictionKYCStatus struct {
	JurisdictionCode    string     `json:"jurisdiction_code"`               // jurisdiction code (e.g. "GB", "GB:SCT")
	AddressRole         AddressRole `json:"address_role"`                   // PRIMARY or SECONDARY
	CurrentOutcome      KYCOutcome  `json:"current_outcome"`                // most recent outcome for this jurisdiction
	VerificationLevel   string      `json:"verification_level,omitempty"`   // level achieved (e.g. "STANDARD", "ENHANCED")
	LastReviewCompleted *time.Time  `json:"last_review_completed,omitempty"` // when the last completed review closed
	NextReviewDue       *time.Time  `json:"next_review_due,omitempty"`      // when the next periodic review is due
	InProgressReviewID  ID          `json:"in_progress_review_id,omitempty"` // FK → KYCRecord if a review is currently open
}
