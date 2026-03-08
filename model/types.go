// Package model defines the domain types for the Multi-Bucket Account (MBA)
// core banking system. All types follow the reference/operational data
// separation described in the specification.
package model

import (
	"crypto/rand"
	"fmt"
	"time"
)

// ID is a UUID v4 string.
type ID = string

// NewID generates a new random UUID v4.
func NewID() ID {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic("corebanking/model: failed to generate UUID: " + err.Error())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// Now returns the current UTC time truncated to microseconds.
func Now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

// ─── Identity types ───────────────────────────────────────────────────────────

// IdentityType classifies a legal person or entity.
type IdentityType string

const (
	IdentityTypeNaturalPerson IdentityType = "NATURAL_PERSON"
	IdentityTypeLegalEntity   IdentityType = "LEGAL_ENTITY"
	IdentityTypeSoleTrader    IdentityType = "SOLE_TRADER"
)

// RiskClassification is the AML risk rating of an identity.
type RiskClassification string

const (
	RiskLow        RiskClassification = "LOW"
	RiskMedium     RiskClassification = "MEDIUM"
	RiskHigh       RiskClassification = "HIGH"
	RiskPEP        RiskClassification = "PEP"
	RiskSanctioned RiskClassification = "SANCTIONED"
)

// AddressType categorises an address record.
type AddressType string

const (
	AddressTypeResidential    AddressType = "RESIDENTIAL"
	AddressTypeRegistered     AddressType = "REGISTERED_OFFICE"
	AddressTypeTrading        AddressType = "TRADING"
	AddressTypeCorrespondence AddressType = "CORRESPONDENCE"
	AddressTypeAccount        AddressType = "ACCOUNT"
	AddressTypePrevious       AddressType = "PREVIOUS"
)

// IsJurisdictionDefining reports whether the address type establishes a jurisdiction.
func (a AddressType) IsJurisdictionDefining() bool {
	switch a {
	case AddressTypeResidential, AddressTypeRegistered, AddressTypeTrading, AddressTypeAccount:
		return true
	}
	return false
}

// AddressRole is the role of an identity address link (primary/secondary).
type AddressRole string

const (
	AddressRolePrimary   AddressRole = "PRIMARY"
	AddressRoleSecondary AddressRole = "SECONDARY"
)

// TaxIdentifierType classifies a tax identifier.
type TaxIdentifierType string

const (
	TaxIDNINumber   TaxIdentifierType = "NI_NUMBER"
	TaxIDUTR        TaxIdentifierType = "UTR"
	TaxIDCompanyReg TaxIdentifierType = "COMPANY_REG"
	TaxIDEIN        TaxIdentifierType = "EIN"
	TaxIDLEI        TaxIdentifierType = "LEI"
	TaxIDVAT        TaxIdentifierType = "VAT"
	TaxIDOther      TaxIdentifierType = "OTHER"
)

// ─── Account types ────────────────────────────────────────────────────────────

// AccountStatus is the lifecycle state of an account.
type AccountStatus string

const (
	AccountStatusPending    AccountStatus = "PENDING"
	AccountStatusActive     AccountStatus = "ACTIVE"
	AccountStatusRestricted AccountStatus = "RESTRICTED"
	AccountStatusDormant    AccountStatus = "DORMANT"
	AccountStatusClosed     AccountStatus = "CLOSED"
)

// IdentifierScheme is the external payment scheme for account identification.
type IdentifierScheme string

const (
	SchemeUKBACS        IdentifierScheme = "UK_BACS"
	SchemeUKOpenBanking IdentifierScheme = "UK_OPEN_BANKING"
	SchemeIBANBIC       IdentifierScheme = "IBAN_BIC"
	SchemeUSACH         IdentifierScheme = "US_ACH"
	SchemeVirtual       IdentifierScheme = "VIRTUAL_ACCOUNT"
)

// UsabilityLevel is the operational capability of an account, derived from KYC.
type UsabilityLevel string

const (
	UsabilityFull     UsabilityLevel = "FULL_ACCESS"
	UsabilityLimited  UsabilityLevel = "LIMITED_ACCESS"
	UsabilityInbound  UsabilityLevel = "INBOUND_ONLY"
	UsabilityReadOnly UsabilityLevel = "READ_ONLY"
	UsabilityBlocked  UsabilityLevel = "BLOCKED"
)

// CutOffBasis determines whether EoD cut-off uses calendar or business days.
type CutOffBasis string

const (
	CutOffCalendarDay CutOffBasis = "CALENDAR_DAY"
	CutOffBusinessDay CutOffBasis = "BUSINESS_DAY"
)

// ─── Bucket types ─────────────────────────────────────────────────────────────

// BucketStatus is the operational state of a bucket.
type BucketStatus string

const (
	BucketStatusActive         BucketStatus = "ACTIVE"
	BucketStatusFrozen         BucketStatus = "FROZEN"
	BucketStatusPendingClosure BucketStatus = "PENDING_CLOSURE"
	BucketStatusClosed         BucketStatus = "CLOSED"
)

// BucketTypeTrait is a composable behaviour flag for a bucket.
type BucketTypeTrait string

const (
	TraitTransactional     BucketTypeTrait = "TRANSACTIONAL"
	TraitSavings           BucketTypeTrait = "SAVINGS"
	TraitNoticePeriod      BucketTypeTrait = "NOTICE_PERIOD"
	TraitFixedTerm         BucketTypeTrait = "FIXED_TERM"
	TraitInvestmentWindow  BucketTypeTrait = "INVESTMENT_WINDOW"
	TraitForeignCurrency   BucketTypeTrait = "FOREIGN_CURRENCY"
	TraitOverdraftEligible BucketTypeTrait = "OVERDRAFT_ELIGIBLE"
	TraitEscrow            BucketTypeTrait = "ESCROW"
	TraitCreditFacility    BucketTypeTrait = "CREDIT_FACILITY"
)

// ValidateTraits returns an error if the trait combination is not permitted.
func ValidateTraits(traits []BucketTypeTrait) error {
	s := HasTraitSet(traits)
	if s[TraitSavings] && s[TraitOverdraftEligible] {
		return fmt.Errorf("INCOMPATIBLE_BUCKET_TRAITS: SAVINGS and OVERDRAFT_ELIGIBLE are incompatible")
	}
	if s[TraitFixedTerm] && s[TraitOverdraftEligible] {
		return fmt.Errorf("INCOMPATIBLE_BUCKET_TRAITS: FIXED_TERM and OVERDRAFT_ELIGIBLE are incompatible")
	}
	if s[TraitEscrow] && s[TraitOverdraftEligible] {
		return fmt.Errorf("INCOMPATIBLE_BUCKET_TRAITS: ESCROW and OVERDRAFT_ELIGIBLE are incompatible")
	}
	if s[TraitCreditFacility] && s[TraitOverdraftEligible] {
		return fmt.Errorf("INCOMPATIBLE_BUCKET_TRAITS: CREDIT_FACILITY and OVERDRAFT_ELIGIBLE are redundant")
	}
	return nil
}

// HasTraitSet converts a trait slice to a set for O(1) lookup.
func HasTraitSet(traits []BucketTypeTrait) map[BucketTypeTrait]bool {
	m := make(map[BucketTypeTrait]bool, len(traits))
	for _, t := range traits {
		m[t] = true
	}
	return m
}

// HasTrait reports whether traits contains t.
func HasTrait(traits []BucketTypeTrait, t BucketTypeTrait) bool {
	for _, tt := range traits {
		if tt == t {
			return true
		}
	}
	return false
}

// OriginType identifies the origin of a ledger entry.
type OriginType string

const (
	OriginExternalCredit     OriginType = "EXTERNAL_CREDIT"
	OriginExternalDebit      OriginType = "EXTERNAL_DEBIT"
	OriginDirectDebit        OriginType = "DIRECT_DEBIT"
	OriginStandingOrder      OriginType = "STANDING_ORDER"
	OriginOwnerTransfer      OriginType = "OWNER_TRANSFER"
	OriginBucketClosureSweep OriginType = "BUCKET_CLOSURE_SWEEP"
	OriginFeeDebit           OriginType = "FEE_DEBIT"
	OriginInterestCredit     OriginType = "INTEREST_CREDIT"
	OriginInterestDebit      OriginType = "INTEREST_DEBIT"
	OriginFXConversionLeg    OriginType = "FX_CONVERSION_LEG"
	OriginSweepExecution     OriginType = "SWEEP_EXECUTION"
	OriginAdjustment         OriginType = "ADJUSTMENT"
	OriginCorrection         OriginType = "CORRECTION"
)

// EntryType distinguishes debit from credit ledger entries.
type EntryType string

const (
	EntryDebit  EntryType = "DEBIT"
	EntryCredit EntryType = "CREDIT"
)

// TransactionStatus is the lifecycle state of a transaction group.
type TransactionStatus string

const (
	TxStatusPending    TransactionStatus = "PENDING"
	TxStatusAuthorised TransactionStatus = "AUTHORISED"
	TxStatusSettled    TransactionStatus = "SETTLED"
	TxStatusReversed   TransactionStatus = "REVERSED"
	TxStatusFailed     TransactionStatus = "FAILED"
)

// ─── KYC types ────────────────────────────────────────────────────────────────

// KYCReviewType is the type of a KYC review.
type KYCReviewType string

const (
	KYCInitial       KYCReviewType = "INITIAL"
	KYCPeriodic      KYCReviewType = "PERIODIC"
	KYCTriggered     KYCReviewType = "TRIGGERED"
	KYCRemediation   KYCReviewType = "REMEDIATION"
	KYCVoluntary     KYCReviewType = "VOLUNTARY"
	KYCRegulatoryReq KYCReviewType = "REGULATORY_REQUEST"
)

// KYCOutcome is the result of a completed KYC review.
type KYCOutcome string

const (
	KYCPass         KYCOutcome = "PASS"
	KYCPassWithCond KYCOutcome = "PASS_WITH_CONDITIONS"
	KYCFail         KYCOutcome = "FAIL"
	KYCInconclusive KYCOutcome = "INCONCLUSIVE"
	KYCInProgress   KYCOutcome = "IN_PROGRESS"
	KYCExpired      KYCOutcome = "EXPIRED"
	KYCWithdrawn    KYCOutcome = "WITHDRAWN"
)

// IsPass reports whether this outcome satisfies the minimum KYC requirement.
func (o KYCOutcome) IsPass() bool {
	return o == KYCPass || o == KYCPassWithCond
}

// ReviewMethod is the method used to conduct a KYC review.
type ReviewMethod string

const (
	ReviewMethodAutomated ReviewMethod = "AUTOMATED"
	ReviewMethodManual    ReviewMethod = "MANUAL"
	ReviewMethodHybrid    ReviewMethod = "HYBRID"
)

// ReviewUrgency is the time-sensitivity of a triggered KYC review.
type ReviewUrgency string

const (
	UrgencyImmediate    ReviewUrgency = "IMMEDIATE"
	UrgencyWithin24H    ReviewUrgency = "WITHIN_24H"
	UrgencyWithin7Days  ReviewUrgency = "WITHIN_7_DAYS"
	UrgencyNextPeriodic ReviewUrgency = "NEXT_PERIODIC"
)

// CheckOutcome is the result of a single KYC check.
type CheckOutcome string

const (
	CheckPass         CheckOutcome = "PASS"
	CheckFail         CheckOutcome = "FAIL"
	CheckRefer        CheckOutcome = "REFER"
	CheckNotPerformed CheckOutcome = "NOT_PERFORMED"
)

// RequirementType is the category of a KYC requirement.
type RequirementType string

const (
	ReqProofOfIdentity     RequirementType = "PROOF_OF_IDENTITY"
	ReqProofOfAddress      RequirementType = "PROOF_OF_ADDRESS"
	ReqProofOfTaxResidency RequirementType = "PROOF_OF_TAX_RESIDENCY"
	ReqSourceOfFunds       RequirementType = "SOURCE_OF_FUNDS"
	ReqSanctionsScreen     RequirementType = "SANCTIONS_SCREENING"
	ReqPEPScreen           RequirementType = "PEP_SCREENING"
	ReqLivenessCheck       RequirementType = "LIVENESS_CHECK"
)

// ─── FX types ─────────────────────────────────────────────────────────────────

// FXProcess identifies how an FX rate is sourced.
type FXProcess string

const (
	FXProcessInternal FXProcess = "INTERNAL_RATE"
	FXProcessRealTime FXProcess = "REAL_TIME_MARKET"
	FXProcessQuoted   FXProcess = "QUOTED_ACCEPTED"
	FXProcessDailyFix FXProcess = "DAILY_FIXING"
	FXProcessExternal FXProcess = "EXTERNAL_PROVIDER"
	FXProcessManual   FXProcess = "MANUAL"
)

// FXConversionStatus tracks the lifecycle of an FX conversion.
type FXConversionStatus string

const (
	FXStatusPendingRate    FXConversionStatus = "PENDING_RATE_REQUEST"
	FXStatusRateObtained   FXConversionStatus = "RATE_OBTAINED"
	FXStatusQuotePresented FXConversionStatus = "QUOTE_PRESENTED"
	FXStatusQuoteAccepted  FXConversionStatus = "QUOTE_ACCEPTED"
	FXStatusQuoteRejected  FXConversionStatus = "QUOTE_REJECTED"
	FXStatusQuoteExpired   FXConversionStatus = "QUOTE_EXPIRED"
	FXStatusExecuting      FXConversionStatus = "EXECUTING"
	FXStatusExecuted       FXConversionStatus = "EXECUTED"
	FXStatusFailed         FXConversionStatus = "FAILED"
	FXStatusCancelled      FXConversionStatus = "CANCELLED"
)

// FixedSide indicates which side of an FX conversion has the fixed amount.
type FixedSide string

const (
	FixedSideSource FixedSide = "SOURCE"
	FixedSideTarget FixedSide = "TARGET"
)

// FXInstructionType is the type of operation that triggered an FX conversion.
type FXInstructionType string

const (
	FXInstrInterBucket   FXInstructionType = "INTER_BUCKET_TRANSFER"
	FXInstrBucketClosure FXInstructionType = "BUCKET_CLOSURE"
	FXInstrSweep         FXInstructionType = "SWEEP"
	FXInstrStandingOrder FXInstructionType = "STANDING_ORDER"
)

// ─── Sweep types ──────────────────────────────────────────────────────────────

// SweepRuleType distinguishes explicit from policy-based sweep rules.
type SweepRuleType string

const (
	SweepExplicit    SweepRuleType = "EXPLICIT"
	SweepPolicyBased SweepRuleType = "POLICY_BASED"
)

// SweepTrigger determines when a sweep rule fires.
type SweepTrigger string

const (
	SweepTriggerScheduled        SweepTrigger = "SCHEDULED"
	SweepTriggerBalanceThreshold SweepTrigger = "BALANCE_THRESHOLD"
	SweepTriggerExcessBalance    SweepTrigger = "EXCESS_BALANCE"
	SweepTriggerEOD              SweepTrigger = "EOD"
	SweepTriggerPaymentImminent  SweepTrigger = "PAYMENT_IMMINENT"
)

// SweepAmountType determines how the sweep amount is calculated.
type SweepAmountType string

const (
	SweepAmountFixed       SweepAmountType = "FIXED"
	SweepAmountFullBalance SweepAmountType = "FULL_BALANCE"
	SweepAmountExcessAbove SweepAmountType = "EXCESS_ABOVE_THRESHOLD"
	SweepAmountToTarget    SweepAmountType = "TO_TARGET_BALANCE"
)

// SweepExecutionStatus is the result of a sweep execution attempt.
type SweepExecutionStatus string

const (
	SweepCompleted SweepExecutionStatus = "COMPLETED"
	SweepFailed    SweepExecutionStatus = "FAILED"
	SweepPartial   SweepExecutionStatus = "PARTIAL"
	SweepSkipped   SweepExecutionStatus = "SKIPPED"
)

// ─── Interest / Fee types ─────────────────────────────────────────────────────

// InterestType categorises an interest structure.
type InterestType string

const (
	InterestCreditTiered    InterestType = "CREDIT_TIERED"
	InterestCreditFlat      InterestType = "CREDIT_FLAT"
	InterestOverdraftAuth   InterestType = "OVERDRAFT_AUTHORISED"
	InterestOverdraftUnauth InterestType = "OVERDRAFT_UNAUTHORISED"
	InterestPenalty         InterestType = "PENALTY"
)

// AccrualBasis is the day-count convention for interest accrual.
type AccrualBasis string

const (
	AccrualACT365 AccrualBasis = "ACT_365"
	AccrualACT360 AccrualBasis = "ACT_360"
	AccrualACTACT AccrualBasis = "ACT_ACT"
	Accrual30360  AccrualBasis = "30_360"
)

// DivisorDays returns the number of days in the accrual year.
func (a AccrualBasis) DivisorDays() int {
	if a == AccrualACT360 || a == Accrual30360 {
		return 360
	}
	return 365
}

// PaymentFrequency is the cadence for interest or fee postings.
type PaymentFrequency string

const (
	PayFreqMonthly    PaymentFrequency = "MONTHLY"
	PayFreqQuarterly  PaymentFrequency = "QUARTERLY"
	PayFreqAnnually   PaymentFrequency = "ANNUALLY"
	PayFreqAtMaturity PaymentFrequency = "AT_MATURITY"
)

// RateType classifies an interest rate.
type RateType string

const (
	RateFixed    RateType = "FIXED"
	RateVariable RateType = "VARIABLE"
	RateTracker  RateType = "TRACKER"
	RateAER      RateType = "AER_PUBLISHED"
)

// FeeType describes how a fee amount is calculated.
type FeeType string

const (
	FeeFlat       FeeType = "FLAT"
	FeePercentage FeeType = "PERCENTAGE"
	FeeTiered     FeeType = "TIERED"
	FeeMinimum    FeeType = "MINIMUM"
)

// FeeTrigger is the event that causes a fee to be charged.
type FeeTrigger string

const (
	FeeTriggerMonthlyMaintenance         FeeTrigger = "MONTHLY_MAINTENANCE"
	FeeTriggerTransactionDebit           FeeTrigger = "TRANSACTION_DEBIT"
	FeeTriggerTransactionCredit          FeeTrigger = "TRANSACTION_CREDIT"
	FeeTriggerInterBucketTransfer        FeeTrigger = "INTER_BUCKET_TRANSFER"
	FeeTriggerFXConversion               FeeTrigger = "FX_CONVERSION"
	FeeTriggerOverdraftDaily             FeeTrigger = "OVERDRAFT_USAGE_DAILY"
	FeeTriggerUnauthorisedOverdraftDaily FeeTrigger = "UNAUTHORISED_OVERDRAFT_DAILY"
	FeeTriggerEarlyWithdrawal            FeeTrigger = "PARTIAL_WITHDRAWAL"
	FeeTriggerEarlyClosure               FeeTrigger = "EARLY_CLOSURE"
)

// ─── Domain events ────────────────────────────────────────────────────────────

// EventType names a domain event emitted by a service operation.
type EventType string

const (
	EventIdentityCreated          EventType = "IdentityCreated"
	EventIdentityLegalNameChanged EventType = "IdentityLegalNameChanged"
	EventIdentityPrimaryChanged   EventType = "IdentityPrimaryAddressChanged"
	EventIdentitySecAddrAdded     EventType = "IdentitySecondaryAddressAdded"
	EventIdentityRiskChanged      EventType = "IdentityRiskClassificationChanged"
	EventAccountCreated           EventType = "AccountCreated"
	EventAccountStatusChanged     EventType = "AccountStatusChanged"
	EventAccountClosed            EventType = "AccountClosed"
	EventBucketCreated            EventType = "BucketCreated"
	EventBucketClosed             EventType = "BucketClosed"
	EventBucketConfigChanged      EventType = "BucketConfigurationChanged"
	EventLedgerEntryPosted        EventType = "LedgerEntryPosted"
	EventTransactionSettled       EventType = "TransactionSettled"
	EventKYCReviewRequired        EventType = "KYCReviewRequired"
	EventKYCReviewCompleted       EventType = "KYCReviewCompleted"
	EventFXConversionExecuted     EventType = "FXConversionExecuted"
	EventSweepExecuted            EventType = "SweepExecuted"
	EventEoDCompleted             EventType = "EoDProcessingCompleted"
)

// DomainEvent is emitted by a service operation for audit and integration.
type DomainEvent struct {
	EventID       ID        `json:"event_id"`
	EventType     EventType `json:"event_type"`
	SourceID      ID        `json:"source_entity_id"`
	OccurredAt    time.Time `json:"occurred_at"`
	RecordedAt    time.Time `json:"recorded_at"`
	PrincipalID   ID        `json:"principal_id"`
	CorrelationID ID        `json:"correlation_id"`
	Payload       any       `json:"payload,omitempty"`
}

// NewEvent creates a new domain event.
func NewEvent(typ EventType, sourceID, principalID, correlationID ID, payload any) DomainEvent {
	now := Now()
	return DomainEvent{
		EventID:       NewID(),
		EventType:     typ,
		SourceID:      sourceID,
		OccurredAt:    now,
		RecordedAt:    now,
		PrincipalID:   principalID,
		CorrelationID: correlationID,
		Payload:       payload,
	}
}
