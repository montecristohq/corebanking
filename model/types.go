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
	IdentityTypeNaturalPerson IdentityType = "NATURAL_PERSON" // an individual human being
	IdentityTypeLegalEntity   IdentityType = "LEGAL_ENTITY"   // a registered company or organisation
	IdentityTypeSoleTrader    IdentityType = "SOLE_TRADER"     // a self-employed individual without a separate legal entity
)

// RiskClassification is the AML risk rating of an identity.
type RiskClassification string

const (
	RiskLow        RiskClassification = "LOW"        // standard risk; no enhanced due diligence required
	RiskMedium     RiskClassification = "MEDIUM"     // elevated risk; enhanced monitoring applied
	RiskHigh       RiskClassification = "HIGH"       // high risk; full enhanced due diligence required
	RiskPEP        RiskClassification = "PEP"        // politically exposed person; enhanced scrutiny
	RiskSanctioned RiskClassification = "SANCTIONED" // subject to sanctions; transactions blocked
)

// AddressType categorises an address record.
type AddressType string

const (
	AddressTypeResidential    AddressType = "RESIDENTIAL"       // home address for a natural person
	AddressTypeRegistered     AddressType = "REGISTERED_OFFICE" // statutory registered address for a legal entity
	AddressTypeTrading        AddressType = "TRADING"           // principal place of business
	AddressTypeCorrespondence AddressType = "CORRESPONDENCE"    // mailing address only; not jurisdiction-defining
	AddressTypeAccount        AddressType = "ACCOUNT"           // banking-specific account address
	AddressTypePrevious       AddressType = "PREVIOUS"          // historical address retained for audit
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
	AddressRolePrimary   AddressRole = "PRIMARY"   // the identity's main jurisdiction address; exactly one at any time
	AddressRoleSecondary AddressRole = "SECONDARY" // additional address; may define a secondary jurisdiction
)

// TaxIdentifierType classifies a tax identifier.
type TaxIdentifierType string

const (
	TaxIDNINumber   TaxIdentifierType = "NI_NUMBER"   // UK National Insurance number
	TaxIDUTR        TaxIdentifierType = "UTR"         // UK Unique Taxpayer Reference
	TaxIDCompanyReg TaxIdentifierType = "COMPANY_REG" // Companies House registration number
	TaxIDEIN        TaxIdentifierType = "EIN"         // US Employer Identification Number
	TaxIDLEI        TaxIdentifierType = "LEI"         // Legal Entity Identifier (ISO 17442)
	TaxIDVAT        TaxIdentifierType = "VAT"         // VAT registration number
	TaxIDOther      TaxIdentifierType = "OTHER"        // any other tax or regulatory identifier
)

// ─── Account types ────────────────────────────────────────────────────────────

// OwnershipType classifies how many owners an account has and what rules apply.
type OwnershipType string

const (
	OwnershipSole     OwnershipType = "SOLE"     // exactly 1 owner; immutable
	OwnershipJoint    OwnershipType = "JOINT"    // exactly 2 owners; immutable
	OwnershipMultiple OwnershipType = "MULTIPLE" // N ≥ 1 owners; mutable
)

// AccountStatus is the lifecycle state of an account.
type AccountStatus string

const (
	AccountStatusPending    AccountStatus = "PENDING"    // opened but not yet KYC-approved; transitions to ACTIVE via ActivateAccount
	AccountStatusActive     AccountStatus = "ACTIVE"     // fully operational
	AccountStatusRestricted AccountStatus = "RESTRICTED" // limited operations; e.g. AML hold
	AccountStatusDormant    AccountStatus = "DORMANT"    // no activity for the configured dormancy period
	AccountStatusClosed     AccountStatus = "CLOSED"     // permanently closed; no further transactions permitted
)

// IdentifierScheme is the external payment scheme for account identification.
type IdentifierScheme string

const (
	SchemeUKBACS        IdentifierScheme = "UK_BACS"         // UK sort code + account number
	SchemeUKOpenBanking IdentifierScheme = "UK_OPEN_BANKING"  // UK Open Banking account identifier
	SchemeIBANBIC       IdentifierScheme = "IBAN_BIC"         // international IBAN + BIC pair
	SchemeUSACH         IdentifierScheme = "US_ACH"           // US routing number + account number
	SchemeVirtual       IdentifierScheme = "VIRTUAL_ACCOUNT"  // internal virtual account reference
)

// UsabilityLevel is the operational capability of an account, derived from KYC.
type UsabilityLevel string

const (
	UsabilityFull     UsabilityLevel = "FULL_ACCESS"    // all operations permitted
	UsabilityLimited  UsabilityLevel = "LIMITED_ACCESS" // restricted subset of operations; e.g. no outbound payments
	UsabilityInbound  UsabilityLevel = "INBOUND_ONLY"   // credits only; debits and transfers blocked
	UsabilityReadOnly UsabilityLevel = "READ_ONLY"      // balance and history queries only; no transactions
	UsabilityBlocked  UsabilityLevel = "BLOCKED"        // all operations blocked; e.g. sanctions or KYC failure
)

// CutOffBasis determines whether EoD cut-off uses calendar or business days.
type CutOffBasis string

const (
	CutOffCalendarDay CutOffBasis = "CALENDAR_DAY" // cut-off advances every midnight regardless of weekends/holidays
	CutOffBusinessDay CutOffBasis = "BUSINESS_DAY" // cut-off advances only on business days per the configured calendar
)

// ─── Bucket types ─────────────────────────────────────────────────────────────

// BucketStatus is the operational state of a bucket.
type BucketStatus string

const (
	BucketStatusActive         BucketStatus = "ACTIVE"          // fully operational
	BucketStatusFrozen         BucketStatus = "FROZEN"          // temporarily suspended; credits allowed, debits blocked
	BucketStatusPendingClosure BucketStatus = "PENDING_CLOSURE" // closure in progress; residual balance being swept
	BucketStatusClosed         BucketStatus = "CLOSED"          // permanently closed; no further operations permitted
)

// BucketTypeTrait is a composable behaviour flag for a bucket.
type BucketTypeTrait string

const (
	TraitTransactional     BucketTypeTrait = "TRANSACTIONAL"     // standard current-account bucket; always set on the Default Bucket
	TraitSavings           BucketTypeTrait = "SAVINGS"           // savings product; may combine with notice/fixed-term traits
	TraitNoticePeriod      BucketTypeTrait = "NOTICE_PERIOD"     // withdrawal requires advance notice; requires WithdrawalNoticeDays in rule set
	TraitFixedTerm         BucketTypeTrait = "FIXED_TERM"        // funds locked until MaturityDate; requires MaturityDate in rule set
	TraitInvestmentWindow  BucketTypeTrait = "INVESTMENT_WINDOW" // deposits accepted only within a defined window; requires window fields in rule set
	TraitForeignCurrency   BucketTypeTrait = "FOREIGN_CURRENCY"  // bucket currency differs from the account's primary currency
	TraitOverdraftEligible BucketTypeTrait = "OVERDRAFT_ELIGIBLE" // balance may go negative up to the configured authorised limit
	TraitEscrow            BucketTypeTrait = "ESCROW"            // funds held pending a defined release condition; requires escrow fields in rule set
	TraitCreditFacility    BucketTypeTrait = "CREDIT_FACILITY"   // revolving credit; balance represents an outstanding facility draw-down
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
	OriginExternalCredit     OriginType = "EXTERNAL_CREDIT"     // inbound payment from outside the system (e.g. salary, BACS credit)
	OriginExternalDebit      OriginType = "EXTERNAL_DEBIT"      // outbound payment to outside the system
	OriginDirectDebit        OriginType = "DIRECT_DEBIT"        // pull payment collected under a direct debit mandate
	OriginStandingOrder      OriginType = "STANDING_ORDER"      // scheduled recurring outbound payment
	OriginOwnerTransfer      OriginType = "OWNER_TRANSFER"      // inter-bucket transfer initiated by the account owner
	OriginBucketClosureSweep OriginType = "BUCKET_CLOSURE_SWEEP" // automatic residual-balance sweep during bucket closure
	OriginFeeDebit           OriginType = "FEE_DEBIT"           // fee charged by the institution
	OriginInterestCredit     OriginType = "INTEREST_CREDIT"     // interest paid to the customer
	OriginInterestDebit      OriginType = "INTEREST_DEBIT"      // interest charged to the customer (e.g. overdraft)
	OriginFXConversionLeg    OriginType = "FX_CONVERSION_LEG"  // one leg of a cross-currency FX conversion
	OriginSweepExecution     OriginType = "SWEEP_EXECUTION"     // automated inter-bucket sweep driven by a SweepRule
	OriginAdjustment         OriginType = "ADJUSTMENT"          // manual balance adjustment by an operator
	OriginCorrection         OriginType = "CORRECTION"          // reversal entry correcting a previously posted entry
)

// EntryType distinguishes debit from credit ledger entries.
type EntryType string

const (
	EntryDebit  EntryType = "DEBIT"  // money leaving the bucket (balance decreases)
	EntryCredit EntryType = "CREDIT" // money entering the bucket (balance increases)
)

// TransactionStatus is the lifecycle state of a transaction group.
type TransactionStatus string

const (
	TxStatusPending    TransactionStatus = "PENDING"    // created but not yet settled
	TxStatusAuthorised TransactionStatus = "AUTHORISED" // authorised; funds reserved but not yet posted
	TxStatusSettled    TransactionStatus = "SETTLED"    // fully posted; ledger entries are final
	TxStatusReversed   TransactionStatus = "REVERSED"   // all entries have been reversed by a correction
	TxStatusFailed     TransactionStatus = "FAILED"     // processing failed; no ledger entries posted
)

// ─── KYC types ────────────────────────────────────────────────────────────────

// KYCReviewType is the type of a KYC review.
type KYCReviewType string

const (
	KYCInitial       KYCReviewType = "INITIAL"             // first KYC review for a new identity/jurisdiction
	KYCPeriodic      KYCReviewType = "PERIODIC"            // scheduled re-verification (e.g. annual review)
	KYCTriggered     KYCReviewType = "TRIGGERED"           // triggered by a domain event (e.g. name change, large transaction)
	KYCRemediation   KYCReviewType = "REMEDIATION"         // follow-up review to resolve a prior fail or inconclusive
	KYCVoluntary     KYCReviewType = "VOLUNTARY"           // customer-initiated re-verification
	KYCRegulatoryReq KYCReviewType = "REGULATORY_REQUEST"  // review mandated by a regulatory authority
)

// KYCOutcome is the result of a completed KYC review.
type KYCOutcome string

const (
	KYCPass         KYCOutcome = "PASS"                 // all checks passed; no conditions
	KYCPassWithCond KYCOutcome = "PASS_WITH_CONDITIONS" // passed but subject to ongoing conditions (e.g. periodic review)
	KYCFail         KYCOutcome = "FAIL"                 // checks failed; account usability downgraded
	KYCInconclusive KYCOutcome = "INCONCLUSIVE"         // unable to reach a clear pass or fail; requires further action
	KYCInProgress   KYCOutcome = "IN_PROGRESS"          // review initiated but not yet completed
	KYCExpired      KYCOutcome = "EXPIRED"              // a previous pass has lapsed past its next_review_due date
	KYCWithdrawn    KYCOutcome = "WITHDRAWN"             // review withdrawn; treated as fail for usability purposes
)

// IsPass reports whether this outcome satisfies the minimum KYC requirement.
func (o KYCOutcome) IsPass() bool {
	return o == KYCPass || o == KYCPassWithCond
}

// ReviewMethod is the method used to conduct a KYC review.
type ReviewMethod string

const (
	ReviewMethodAutomated ReviewMethod = "AUTOMATED" // fully automated; no human reviewer involved
	ReviewMethodManual    ReviewMethod = "MANUAL"    // reviewed entirely by a human analyst
	ReviewMethodHybrid    ReviewMethod = "HYBRID"    // automated screening followed by human sign-off
)

// ReviewUrgency is the time-sensitivity of a triggered KYC review.
type ReviewUrgency string

const (
	UrgencyImmediate    ReviewUrgency = "IMMEDIATE"     // must be resolved before any further transactions
	UrgencyWithin24H    ReviewUrgency = "WITHIN_24H"    // must be completed within 24 hours
	UrgencyWithin7Days  ReviewUrgency = "WITHIN_7_DAYS" // must be completed within 7 days
	UrgencyNextPeriodic ReviewUrgency = "NEXT_PERIODIC" // can be deferred to the next scheduled review cycle
)

// CheckOutcome is the result of a single KYC check.
type CheckOutcome string

const (
	CheckPass         CheckOutcome = "PASS"          // check cleared with no adverse findings
	CheckFail         CheckOutcome = "FAIL"          // check returned adverse findings
	CheckRefer        CheckOutcome = "REFER"         // result is ambiguous; requires manual review
	CheckNotPerformed CheckOutcome = "NOT_PERFORMED" // check was not performed (e.g. waived or unavailable)
)

// RequirementType is the category of a KYC requirement.
type RequirementType string

const (
	ReqProofOfIdentity     RequirementType = "PROOF_OF_IDENTITY"       // government-issued ID document (passport, driving licence)
	ReqProofOfAddress      RequirementType = "PROOF_OF_ADDRESS"        // utility bill, bank statement, or official letter
	ReqProofOfTaxResidency RequirementType = "PROOF_OF_TAX_RESIDENCY"  // tax return, HMRC letter, or equivalent
	ReqSourceOfFunds       RequirementType = "SOURCE_OF_FUNDS"         // documentation explaining origin of deposited funds
	ReqSanctionsScreen     RequirementType = "SANCTIONS_SCREENING"     // automated check against sanctions lists (e.g. OFAC, HMT)
	ReqPEPScreen           RequirementType = "PEP_SCREENING"           // politically exposed person screening
	ReqLivenessCheck       RequirementType = "LIVENESS_CHECK"          // biometric or video verification of physical presence
)

// ─── FX types ─────────────────────────────────────────────────────────────────

// FXProcess identifies how an FX rate is sourced.
type FXProcess string

const (
	FXProcessInternal FXProcess = "INTERNAL_RATE"     // rate published internally by the institution
	FXProcessRealTime FXProcess = "REAL_TIME_MARKET"  // live market rate fetched from an external feed
	FXProcessQuoted   FXProcess = "QUOTED_ACCEPTED"   // customer-accepted quoted rate (with expiry window)
	FXProcessDailyFix FXProcess = "DAILY_FIXING"      // daily fixing rate (e.g. ECB, WM/Reuters)
	FXProcessExternal FXProcess = "EXTERNAL_PROVIDER" // rate obtained from a named third-party provider
	FXProcessManual   FXProcess = "MANUAL"            // manually entered by an operator
)

// FXConversionStatus tracks the lifecycle of an FX conversion.
type FXConversionStatus string

const (
	FXStatusPendingRate    FXConversionStatus = "PENDING_RATE_REQUEST" // created; awaiting rate look-up
	FXStatusRateObtained   FXConversionStatus = "RATE_OBTAINED"        // rate fetched; not yet presented to customer
	FXStatusQuotePresented FXConversionStatus = "QUOTE_PRESENTED"      // rate shown to customer; awaiting acceptance
	FXStatusQuoteAccepted  FXConversionStatus = "QUOTE_ACCEPTED"       // customer accepted; pending execution
	FXStatusQuoteRejected  FXConversionStatus = "QUOTE_REJECTED"       // customer declined the quote; terminal
	FXStatusQuoteExpired   FXConversionStatus = "QUOTE_EXPIRED"        // quote validity window elapsed without acceptance; terminal
	FXStatusExecuting      FXConversionStatus = "EXECUTING"            // ledger posting in progress
	FXStatusExecuted       FXConversionStatus = "EXECUTED"             // successfully posted; terminal
	FXStatusFailed         FXConversionStatus = "FAILED"               // execution failed; no ledger entries posted; terminal
	FXStatusCancelled      FXConversionStatus = "CANCELLED"            // cancelled by operator or system; terminal
)

// FixedSide indicates which side of an FX conversion has the fixed amount.
type FixedSide string

const (
	FixedSideSource FixedSide = "SOURCE" // the source (debit) amount is fixed; target amount is derived from the rate
	FixedSideTarget FixedSide = "TARGET" // the target (credit) amount is fixed; source amount is derived from the rate
)

// FXInstructionType is the type of operation that triggered an FX conversion.
type FXInstructionType string

const (
	FXInstrInterBucket   FXInstructionType = "INTER_BUCKET_TRANSFER" // cross-currency transfer between two buckets
	FXInstrBucketClosure FXInstructionType = "BUCKET_CLOSURE"        // FX triggered as part of a bucket closure sweep
	FXInstrSweep         FXInstructionType = "SWEEP"                 // FX triggered by an automated sweep rule
	FXInstrStandingOrder FXInstructionType = "STANDING_ORDER"        // FX triggered by a standing order instruction
)

// ─── Sweep types ──────────────────────────────────────────────────────────────

// SweepRuleType distinguishes explicit from policy-based sweep rules.
type SweepRuleType string

const (
	SweepExplicit    SweepRuleType = "EXPLICIT"      // rule targets a specific source and/or target bucket
	SweepPolicyBased SweepRuleType = "POLICY_BASED"  // rule is driven by account-level policy; buckets resolved at runtime
)

// SweepTrigger determines when a sweep rule fires.
type SweepTrigger string

const (
	SweepTriggerScheduled        SweepTrigger = "SCHEDULED"          // time-based trigger via an external scheduler
	SweepTriggerBalanceThreshold SweepTrigger = "BALANCE_THRESHOLD"  // fires when balance crosses a configured threshold
	SweepTriggerExcessBalance    SweepTrigger = "EXCESS_BALANCE"     // fires when balance exceeds a target level
	SweepTriggerEOD              SweepTrigger = "EOD"                // triggered automatically by EoDService.RunEoD
	SweepTriggerPaymentImminent  SweepTrigger = "PAYMENT_IMMINENT"   // pre-payment top-up sweep before a scheduled outgoing
)

// SweepAmountType determines how the sweep amount is calculated.
type SweepAmountType string

const (
	SweepAmountFixed       SweepAmountType = "FIXED"                 // sweep a fixed minor-unit amount (capped to available balance)
	SweepAmountFullBalance SweepAmountType = "FULL_BALANCE"          // sweep the entire available balance
	SweepAmountExcessAbove SweepAmountType = "EXCESS_ABOVE_THRESHOLD" // sweep balance in excess of a configured threshold
	SweepAmountToTarget    SweepAmountType = "TO_TARGET_BALANCE"     // sweep down to a configured target balance
)

// SweepExecutionStatus is the result of a sweep execution attempt.
type SweepExecutionStatus string

const (
	SweepCompleted SweepExecutionStatus = "COMPLETED" // ledger entries posted successfully
	SweepFailed    SweepExecutionStatus = "FAILED"    // transfer attempted but failed; no balance change
	SweepPartial   SweepExecutionStatus = "PARTIAL"   // only part of the intended amount was swept
	SweepSkipped   SweepExecutionStatus = "SKIPPED"   // amount was zero or below minimum; no ledger entries
)

// ─── Interest / Fee types ─────────────────────────────────────────────────────

// InterestType categorises an interest structure.
type InterestType string

const (
	InterestCreditTiered    InterestType = "CREDIT_TIERED"          // credit interest with balance-based rate tiers
	InterestCreditFlat      InterestType = "CREDIT_FLAT"            // credit interest at a single flat rate
	InterestOverdraftAuth   InterestType = "OVERDRAFT_AUTHORISED"   // interest on an approved overdraft facility
	InterestOverdraftUnauth InterestType = "OVERDRAFT_UNAUTHORISED" // higher-rate interest on unapproved overdraft usage
	InterestPenalty         InterestType = "PENALTY"                // penalty interest (e.g. fixed-term early withdrawal)
)

// AccrualBasis is the day-count convention for interest accrual.
type AccrualBasis string

const (
	AccrualACT365 AccrualBasis = "ACT_365" // actual days elapsed over a 365-day year
	AccrualACT360 AccrualBasis = "ACT_360" // actual days elapsed over a 360-day year (money market convention)
	AccrualACTACT AccrualBasis = "ACT_ACT" // actual days over actual days in the year (ISDA convention)
	Accrual30360  AccrualBasis = "30_360"  // each month treated as 30 days, year as 360 days (bond convention)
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
	PayFreqMonthly    PaymentFrequency = "MONTHLY"     // interest or fee posted once per calendar month
	PayFreqQuarterly  PaymentFrequency = "QUARTERLY"   // posted once every three months
	PayFreqAnnually   PaymentFrequency = "ANNUALLY"    // posted once per year
	PayFreqAtMaturity PaymentFrequency = "AT_MATURITY" // posted as a single lump sum when the term ends
)

// RateType classifies an interest rate.
type RateType string

const (
	RateFixed    RateType = "FIXED"         // rate does not change for the term
	RateVariable RateType = "VARIABLE"      // rate may change at the institution's discretion
	RateTracker  RateType = "TRACKER"       // rate moves in lockstep with a reference rate (e.g. base rate)
	RateAER      RateType = "AER_PUBLISHED" // published Annual Equivalent Rate; used for display/comparison only
)

// FeeType describes how a fee amount is calculated.
type FeeType string

const (
	FeeFlat       FeeType = "FLAT"       // fixed minor-unit charge regardless of transaction size
	FeePercentage FeeType = "PERCENTAGE" // percentage of the transaction or balance amount
	FeeTiered     FeeType = "TIERED"     // rate or amount varies by balance or volume tier
	FeeMinimum    FeeType = "MINIMUM"    // percentage fee subject to a minimum floor amount
)

// FeeTrigger is the event that causes a fee to be charged.
type FeeTrigger string

const (
	FeeTriggerMonthlyMaintenance         FeeTrigger = "MONTHLY_MAINTENANCE"          // recurring monthly account or bucket maintenance fee
	FeeTriggerTransactionDebit           FeeTrigger = "TRANSACTION_DEBIT"            // fee charged on each outgoing debit transaction
	FeeTriggerTransactionCredit          FeeTrigger = "TRANSACTION_CREDIT"           // fee charged on each incoming credit transaction
	FeeTriggerInterBucketTransfer        FeeTrigger = "INTER_BUCKET_TRANSFER"        // fee charged when funds move between buckets
	FeeTriggerFXConversion               FeeTrigger = "FX_CONVERSION"               // fee charged on a foreign exchange conversion
	FeeTriggerOverdraftDaily             FeeTrigger = "OVERDRAFT_USAGE_DAILY"        // daily charge for authorised overdraft usage
	FeeTriggerUnauthorisedOverdraftDaily FeeTrigger = "UNAUTHORISED_OVERDRAFT_DAILY" // daily charge for unauthorised overdraft usage
	FeeTriggerEarlyWithdrawal            FeeTrigger = "PARTIAL_WITHDRAWAL"           // fee for a partial withdrawal from a fixed-term bucket
	FeeTriggerEarlyClosure               FeeTrigger = "EARLY_CLOSURE"               // penalty fee for closing a fixed-term bucket before maturity
)

// ─── Domain events ────────────────────────────────────────────────────────────

// EventType names a domain event emitted by a service operation.
type EventType string

const (
	EventIdentityCreated          EventType = "IdentityCreated"                  // new identity record created
	EventIdentityLegalNameChanged EventType = "IdentityLegalNameChanged"         // identity legal name updated
	EventIdentityPrimaryChanged   EventType = "IdentityPrimaryAddressChanged"    // primary address replaced or promoted
	EventIdentitySecAddrAdded     EventType = "IdentitySecondaryAddressAdded"    // a secondary address was added
	EventIdentityRiskChanged      EventType = "IdentityRiskClassificationChanged" // risk classification updated
	EventAccountCreated           EventType = "AccountCreated"                   // new account opened
	EventAccountStatusChanged     EventType = "AccountStatusChanged"             // account status transitioned (e.g. PENDING → ACTIVE)
	EventAccountClosed            EventType = "AccountClosed"                    // account fully closed
	EventAccountOwnerAdded        EventType = "AccountOwnerAdded"                // owner added to a MULTIPLE account
	EventAccountOwnerRemoved      EventType = "AccountOwnerRemoved"              // owner removed from a MULTIPLE account
	EventBucketCreated            EventType = "BucketCreated"                    // new bucket added to an account
	EventBucketClosed             EventType = "BucketClosed"                     // bucket closed (residual swept)
	EventBucketConfigChanged      EventType = "BucketConfigurationChanged"       // bucket rule-set updated
	EventLedgerEntryPosted        EventType = "LedgerEntryPosted"                // a debit or credit ledger entry posted
	EventTransactionSettled       EventType = "TransactionSettled"               // a pending transaction reached SETTLED status
	EventKYCReviewRequired        EventType = "KYCReviewRequired"                // a KYC review has been opened and requires action
	EventKYCReviewCompleted       EventType = "KYCReviewCompleted"               // a KYC review reached a terminal outcome
	EventFXConversionExecuted     EventType = "FXConversionExecuted"             // an FX conversion was executed
	EventSweepExecuted            EventType = "SweepExecuted"                    // a sweep rule completed with COMPLETED status
	EventEoDCompleted             EventType = "EoDProcessingCompleted"           // EoD processing finished for a business day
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
