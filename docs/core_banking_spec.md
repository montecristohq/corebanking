# Core Banking Account Specification
## Multi-Bucket Account Model — Reference and Operational Data Architecture

**Version:** 1.3.0
**Status:** Draft
**Domain:** Core Banking — Account Management
**Jurisdiction Reference:** UK Open Banking / FCA Framework (adaptable to other jurisdictions)
**Supersedes:** v1.2.0

---

## Change Log

| Version | Date | Summary |
|---|---|---|
| 1.0.0 | 2026-03 | Initial specification |
| 1.1.0 | 2026-03 | Multi-address/multi-jurisdiction KYC; trigger rule engine; account usability conditions |
| 1.2.0 | 2026-03 | Reference/operational data separation; bi-temporal history throughout; Default Bucket immutability; identity mutability with KYC triggers; composable bucket types; BucketRuleSet extended; FXConversionRequest decoupled from ledger; sweep rules with policy engine and history; account End-of-Day cut-off for interest/fee calculation |
| 1.3.0 | 2026-03 | Multi-owner account support: SOLE/JOINT/MULTIPLE ownership types; AccountOwner table; KYC-gated usability derived from worst-case across all current owners; ChangeOwners atomic operation; ResidualFundsAccountID on account version at closure; updated lifecycle, events, error codes, and data model |

---

## Table of Contents

1. [Overview and Architecture Principles](#1-overview-and-architecture-principles)
2. [Bi-Temporal Data Model](#2-bi-temporal-data-model)
3. [Address and Jurisdiction Model](#3-address-and-jurisdiction-model)
4. [Identity Reference Data](#4-identity-reference-data)
5. [Identity Mutability and Change Management](#5-identity-mutability-and-change-management)
6. [KYC Jurisdiction Rules](#6-kyc-jurisdiction-rules)
7. [KYC History and Status](#7-kyc-history-and-status)
8. [KYC Review Trigger Engine](#8-kyc-review-trigger-engine)
9. [Account Reference Data](#9-account-reference-data)
   - 9.4 [Account Ownership Model](#94-account-ownership-model)
   - 9.5 [Ownership Change Operations](#95-ownership-change-operations)
10. [Account Usability Conditions](#10-account-usability-conditions)
11. [External Account Identification](#11-external-account-identification)
12. [Account End-of-Day Cut-Off](#12-account-end-of-day-cut-off)
13. [Bucket Reference Data](#13-bucket-reference-data)
14. [Bucket Types — Composable Traits](#14-bucket-types-composable-traits)
15. [Bucket Rule Sets](#15-bucket-rule-sets)
16. [Default Bucket](#16-default-bucket)
17. [Bucket Operational State](#17-bucket-operational-state)
18. [Bucket Closure](#18-bucket-closure)
19. [Ledger and Transaction Model](#19-ledger-and-transaction-model)
20. [FX Conversion Model](#20-fx-conversion-model)
21. [Fee Structures](#21-fee-structures)
22. [Overdraft Configuration](#22-overdraft-configuration)
23. [Interest Structures](#23-interest-structures)
24. [End-of-Day Processing](#24-end-of-day-processing)
25. [Standing Orders and Direct Debits](#25-standing-orders-and-direct-debits)
26. [Sweep Rules and Policy Engine](#26-sweep-rules-and-policy-engine)
27. [Transaction Authorisation Model](#27-transaction-authorisation-model)
28. [Lifecycle Management](#28-lifecycle-management)
29. [Audit, Compliance and Reporting](#29-audit-compliance-and-reporting)
30. [Data Model Summary](#30-data-model-summary)
31. [Error and Exception Handling](#31-error-and-exception-handling)
32. [Glossary](#32-glossary)

---

## 1. Overview and Architecture Principles

This specification defines the **Multi-Bucket Account** (MBA) model for a core banking system. The model supports a single externally-identifiable account that internally comprises an **arbitrary number of sub-accounts** called **Buckets**.

### 1.1 Fundamental Architectural Separation

The system draws a hard boundary between two categories of data:

**Reference Data** describes *what a thing is* — its identity, configuration, rules, and product definition. Reference data is slowly changing, versioned, and the source of truth for the shape of the system.

**Operational Data** describes *what a thing has done and currently looks like* — balances, transaction history, accruals, and state derived from processing. Operational data is append-only or immutable and is never conflated with reference data in the same record.

This boundary is enforced throughout:

| Concern | Category | Example |
|---|---|---|
| Bucket configuration, rules, type traits | Reference | `BucketDefinition`, `BucketRuleSet` |
| Bucket balances, accrued interest, locks | Operational | `BucketBalanceSnapshot`, `LedgerEntry` |
| Identity legal name, addresses | Reference | `IdentityVersion`, `IdentityAddress` |
| Identity KYC reviews, outcomes | Operational | `KYCRecord`, `KYCCheck` |
| Sweep rule configuration | Reference | `SweepRuleDefinition` |
| Sweep execution history | Operational | `SweepExecution` |
| FX rate records | Reference | `FXRateRecord` |
| FX conversion instructions and outcomes | Operational | `FXConversionRequest` |

### 1.2 Design Principles

- **Reference/operational separation**: Configuration and state are never stored in the same record.
- **Bi-temporal history**: Every mutable entity carries both a *valid time* dimension (when it was true in the real world) and a *system time* dimension (when it was recorded in the system), enabling point-in-time and as-of queries for any entity.
- **Default Bucket immutability**: The Default Bucket is permanently designated at account creation and can never be changed. The account currency is therefore immutable for the lifetime of the account.
- **Composable bucket types**: Bucket behaviour is determined by a set of composable trait flags, not a single enumerated type.
- **Identity mutability with traceability**: Identity reference data (name, address, etc.) may change, but every change creates a new versioned record and may trigger KYC review via the Trigger Engine.
- **Address promotion requires prior secondary status**: An address must exist as a secondary address before it can be promoted to primary, ensuring KYC for the new jurisdiction is initiated before the promotion completes.
- **Externalised sweep policy**: Sweep rules may be either explicit (defined by the owner) or policy-driven (selecting from institution-defined policies such as interest maximisation). Both explicit rules and policy selections are versioned and auditable.
- **End-of-Day cut-off**: Each account has a defined End-of-Day (EoD) cut-off time that determines which transactions fall into a given business day, governing interest accrual, fee calculation, and balance snapshots.
- **FX decoupled from ledger**: `FXConversionRequest` records are stored independently of ledger entries. Ledger entries reference conversion requests; the conversion detail is not embedded in the transaction.
- **Multi-owner accounts with KYC-gated usability**: Accounts may be SOLE, JOINT (exactly 2 owners), or MULTIPLE (N ≥ 1 owners). For JOINT and MULTIPLE accounts, usability is derived from the worst-case KYC state across all current owners. A single owner with a pending or failed review immediately constrains the whole account. Ownership changes on MULTIPLE accounts are atomic and trigger immediate usability recomputation.

---

## 2. Bi-Temporal Data Model

### 2.1 Overview

Every mutable entity in this system is bi-temporal. Two independent time axes are maintained:

**Valid Time** (`vt_from`, `vt_to`): When the fact was true in the real world. For example, a customer lived at an address from 1 January to 31 August. Controlled by the business process; may be back-dated or forward-dated.

**System Time** (`st_from`, `st_to`): When the system recorded the fact. Always set by the database at insertion and closed at logical deletion. Never modifiable after write.

`vt_to = null` means the record is currently valid in the real world.  
`st_to = null` means the record is the current system view (not yet superseded).

### 2.2 BiTemporalRecord Pattern

All mutable reference entities implement this pattern:

```
BiTemporalRecord {
  // Valid time — when the fact was true in the real world
  vt_from:      DateTime          // Inclusive
  vt_to:        DateTime?         // Exclusive; null = currently valid

  // System time — when the system recorded or corrected this view
  st_from:      DateTime          // Set by system at insert; immutable
  st_to:        DateTime?         // Set by system when superseded; null = current system view

  // Audit
  recorded_by:  UUID              // Principal that caused this record to be written
  record_reason: String           // Human-readable reason for this version
}
```

### 2.3 Query Patterns

| Query | Filter |
|---|---|
| Current real-world state | `vt_to IS NULL AND st_to IS NULL` |
| State as of real-world date D | `vt_from ≤ D AND (vt_to IS NULL OR vt_to > D) AND st_to IS NULL` |
| What the system believed on system date S | `st_from ≤ S AND (st_to IS NULL OR st_to > S) AND vt_to IS NULL` |
| State as of real-world D as believed on system date S | `vt_from ≤ D AND (vt_to > D OR vt_to IS NULL) AND st_from ≤ S AND (st_to > S OR st_to IS NULL)` |

### 2.4 Operational Records

Operational records (ledger entries, balance snapshots, KYC checks) are **immutable** once written. They are not bi-temporal in the update sense — they cannot be modified. Corrections are made by posting reversal or amendment records, which themselves are new immutable records. The audit trail is therefore naturally preserved.

---

## 3. Address and Jurisdiction Model

### 3.1 Purpose

An `Address` is shared reference infrastructure. It serves as:
1. A physical or registered location for an identity or account.
2. The mechanism by which a **jurisdiction** is assigned, determining which KYC rule set applies.

Address records are bi-temporal — they record both when the address was valid in the real world and when the system recorded that fact.

### 3.2 Address Record

```
Address {                              // Reference data; bi-temporal
  address_id:           UUID           // Immutable surrogate key
  // BiTemporalRecord fields (Section 2.2)
  vt_from, vt_to, st_from, st_to, recorded_by, record_reason

  address_type:         AddressType    // See 3.3
  line_1:               String
  line_2:               String?
  line_3:               String?
  city:                 String
  region:               String?        // State, county, province
  postal_code:          String?
  country:              ISO-3166-1 Alpha-2
  jurisdiction_code:    String         // Derived; format: {Alpha-2}[:{ISO-3166-2}]; see 3.4
  is_verified:          Boolean
  verified_at:          DateTime?
  verified_by:          String?        // Method or provider used for verification
}
```

### 3.3 Address Types

| AddressType | Jurisdiction-defining? | Description |
|---|---|---|
| `RESIDENTIAL` | ✅ | Home address of a natural person |
| `REGISTERED_OFFICE` | ✅ | Statutory registered address of a legal entity |
| `TRADING` | ✅ | Operating address, possibly distinct from registered office |
| `CORRESPONDENCE` | ❌ | Preferred mailing address only |
| `ACCOUNT` | ✅ | Address associated with a specific account |
| `PREVIOUS` | ❌ | Historical reference only; no active jurisdictional effect |

### 3.4 Jurisdiction Code

Format: `{ISO-3166-1 Alpha-2}[:{ISO-3166-2 sub-region}]`

Examples: `GB`, `GB:SCT`, `US:NY`, `DE`, `SG`.

Used as the lookup key into `KYCJurisdictionRuleSet` (Section 6).

---

## 4. Identity Reference Data

### 4.1 Identity Core Record

The Identity core record holds only **immutable** facts. All mutable facts (name, addresses, risk classification) are held in versioned child records using the bi-temporal pattern.

```
Identity {                             // Reference data; core record is immutable
  identity_id:        UUID             // Immutable surrogate key
  identity_type:      IdentityType     // NATURAL_PERSON | LEGAL_ENTITY | SOLE_TRADER
                                       // Identity type is immutable after creation
  created_at:         DateTime
  created_by:         UUID
}
```

### 4.2 IdentityVersion — Mutable Identity Attributes

Every change to an identity's name, display name, or other mutable core attributes creates a new `IdentityVersion` record. The previous version's `vt_to` is closed.

```
IdentityVersion {                      // Reference data; bi-temporal
  version_id:         UUID
  identity_id:        UUID             // FK → Identity.identity_id
  // BiTemporalRecord fields
  vt_from, vt_to, st_from, st_to, recorded_by, record_reason

  legal_name:         String           // Full registered/legal name at this version
  display_name:       String?          // Trading or preferred name
  contact_details:    ContactDetails
}
```

**Trigger**: Any change to `legal_name` MUST emit `IdentityLegalNameChanged` and be evaluated by the KYC Trigger Engine (Section 8).

### 4.3 IdentityRiskVersion — Risk Classification History

Risk classification is independently versioned, as it may change at different times and for different reasons than name or address.

```
IdentityRiskVersion {                  // Reference data; bi-temporal
  risk_version_id:      UUID
  identity_id:          UUID
  // BiTemporalRecord fields
  vt_from, vt_to, st_from, st_to, recorded_by, record_reason

  risk_classification:  RiskClassification  // LOW | MEDIUM | HIGH | PEP | SANCTIONED
  classification_basis: String              // Reason for classification
  review_source:        String?             // e.g. "SANCTIONS_SCREEN_20260301", "MANUAL_EDD"
}
```

### 4.4 TaxIdentifier — Per-Jurisdiction Tax IDs

```
TaxIdentifier {                        // Reference data; bi-temporal
  tax_id:               UUID
  identity_id:          UUID
  // BiTemporalRecord fields
  vt_from, vt_to, st_from, st_to, recorded_by, record_reason

  jurisdiction_code:    String
  identifier_type:      TaxIdentifierType  // NI_NUMBER | UTR | COMPANY_REG | EIN | LEI | VAT | OTHER
  identifier_value:     String
  is_primary:           Boolean
}
```

### 4.5 IdentityAddress — Address Linkage

```
IdentityAddress {                      // Reference data; bi-temporal
  link_id:                  UUID
  identity_id:              UUID
  address_id:               UUID       // FK → Address.address_id
  // BiTemporalRecord fields
  vt_from, vt_to, st_from, st_to, recorded_by, record_reason

  role:                     AddressRole     // PRIMARY | SECONDARY
  is_jurisdiction_active:   Boolean         // False for CORRESPONDENCE type
}
```

**Rules:**
- Exactly one `IdentityAddress` per identity with `role = PRIMARY` and `vt_to IS NULL AND st_to IS NULL`.
- `CORRESPONDENCE` type addresses always have `is_jurisdiction_active = false`.
- An identity's **active jurisdictions** = all `jurisdiction_code` values from `IdentityAddress` records where `is_jurisdiction_active = true AND vt_to IS NULL AND st_to IS NULL`.

---

## 5. Identity Mutability and Change Management

### 5.1 Principle

Identity reference data is mutable in the real world — people marry and change name, companies are acquired and renamed, addresses change. The system supports these changes via versioned records, but every significant change is evaluated by the KYC Trigger Engine.

### 5.2 Legal Name Change

**Process:**
1. Operator or owner submits `IdentityNameChangeRequest` with new `legal_name`, `vt_from`, and `record_reason`.
2. System closes the current `IdentityVersion.vt_to = request.vt_from`.
3. New `IdentityVersion` created with new `legal_name` and `vt_from = request.vt_from`.
4. `IdentityLegalNameChanged` event emitted.
5. KYC Trigger Engine evaluates the event — typically triggers a `TRIGGERED` review with urgency `WITHIN_7_DAYS` to re-verify identity documents bearing the new name.

### 5.3 Address Addition (Secondary)

**Process:**
1. Owner submits `AddSecondaryAddressRequest` with new address details.
2. New `Address` record created.
3. `IdentityAddress` record created with `role = SECONDARY`.
4. `IdentitySecondaryAddressAdded` event emitted.
5. If address type is jurisdiction-active, KYC Trigger Engine initiates an `INITIAL` review for the new jurisdiction.

### 5.4 Primary Address Promotion

**Constraint**: An address **MUST** exist as a verified secondary address before it can be promoted to primary. The purpose of this constraint is to ensure that KYC for the new jurisdiction has been initiated (and ideally completed) before the address becomes the identity's primary jurisdiction.

**Process:**
1. Owner submits `PromotePrimaryAddressRequest` referencing an existing secondary `address_id`.
2. System validates: `IdentityAddress` with `role = SECONDARY` and `vt_to IS NULL` exists for that address.
3. System validates: a `KYCRecord` for the new address's `jurisdiction_code` exists (any outcome — it is not required to have passed, but the review must have been at least initiated).
4. Current primary `IdentityAddress.vt_to` closed.
5. Target secondary `IdentityAddress` record superseded; new `IdentityAddress` created with `role = PRIMARY`.
6. `IdentityPrimaryAddressChanged` event emitted.
7. KYC Trigger Engine re-evaluates — if the new jurisdiction KYC has not yet reached `PASS` outcome, account usability is immediately updated (Section 10).

**Rejection**: If step 3 fails (no KYC record exists for the new jurisdiction), the promotion is rejected with `PRIMARY_PROMOTION_REQUIRES_PRIOR_KYC`. The owner must first add the address as secondary and allow the KYC process to at least be initiated.

### 5.5 Company Structural Changes

For `LEGAL_ENTITY` identities, structural changes (acquisition, merger, name change by deed) follow the same name-change process. Additionally:

- A change in beneficial ownership structure MUST trigger an `INITIAL` or `TRIGGERED` KYC review at `WITHIN_24H` urgency.
- A change in directors MUST trigger re-verification of `DIRECTORS_REGISTER` within the current `KYCJurisdictionRuleSet.review_period_months`.

---

## 6. KYC Jurisdiction Rules

### 6.1 Purpose and Separation of Concerns

`KYCJurisdictionRuleSet` records are reference data — they describe *what* must be collected and verified. They are versioned independently and may be updated without structural changes to identity or account data.

### 6.2 KYCJurisdictionRuleSet

```
KYCJurisdictionRuleSet {               // Reference data; versioned (not bi-temporal;
                                       // effective_from/to used instead)
  rule_set_id:              UUID
  jurisdiction_code:        String
  identity_type:            IdentityType?    // null = all types
  version:                  String           // Semantic version
  effective_from:           DateTime
  effective_to:             DateTime?        // null = currently active
  requirements:             KYCRequirement[]
  verification_levels:      VerificationLevel[]
  review_period_months:     Integer
  enhanced_due_diligence:   EDDConfig
  simplified_due_diligence: SDDConfig?
  description:              String
  regulatory_basis:         String
  created_by:               String
  created_at:               DateTime
}
```

### 6.3 KYCRequirement

```
KYCRequirement {
  requirement_id:         UUID
  requirement_type:       RequirementType
  is_mandatory:           Boolean
  alternative_group:      String?
  accepted_documents:     DocumentType[]
  max_age_days:           Integer?
  requires_certification: Boolean
  digital_verification:   Boolean
  applies_to_risk:        RiskClassification[]
  description:            String
}
```

| RequirementType | Description |
|---|---|
| `PROOF_OF_IDENTITY` | Government-issued photo ID |
| `PROOF_OF_ADDRESS` | Document confirming address in jurisdiction |
| `PROOF_OF_TAX_RESIDENCY` | Tax identification document |
| `SOURCE_OF_FUNDS` | Origin of account funds |
| `SOURCE_OF_WEALTH` | Broader wealth origin for high-risk/HNW |
| `COMPANY_REGISTRATION` | Certificate of incorporation |
| `BENEFICIAL_OWNERSHIP` | Ultimate beneficial owners ≥ 25% |
| `DIRECTORS_REGISTER` | Current directors |
| `SANCTIONS_SCREENING` | Check against sanctions lists |
| `PEP_SCREENING` | Politically Exposed Person screening |
| `ADVERSE_MEDIA` | Negative news/media screening |
| `CREDIT_REFERENCE` | Credit bureau check |
| `LIVENESS_CHECK` | Biometric liveness |
| `ONGOING_MONITORING` | Recurring transaction monitoring |

### 6.4 Verification Levels

```
VerificationLevel {
  level_code:             String
  level_ordinal:          Integer
  required_requirements:  String[]         // KYCRequirement.requirement_id subset
  permitted_operations:   OperationPermission[]
  description:            String
}

OperationPermission {
  operation:              OperationType
  max_transaction_amount: Decimal?
  max_monthly_volume:     Decimal?
  currency:               ISO-4217?
}
```

### 6.5 EDD and SDD Configurations

```
EDDConfig {
  triggers:                     RiskClassification[]
  additional_requirements:      String[]
  review_period_months:         Integer
  senior_approval_required:     Boolean
  ongoing_monitoring_intensity: MonitoringLevel    // STANDARD | ENHANCED | INTENSIVE
}

SDDConfig {
  eligibility_conditions: SDDCondition[]
  waived_requirements:    String[]
  max_account_balance:    Decimal?
  max_monthly_volume:     Decimal?
  regulatory_basis:       String
}
```

---

## 7. KYC History and Status

### 7.1 Design

KYC is modelled as an immutable history of `KYCRecord` operational records, one per jurisdiction per review event. There is no single status field — status is derived by querying the most recent record per jurisdiction.

### 7.2 KYCRecord

```
KYCRecord {                            // Operational data; immutable once completed
  kyc_record_id:        UUID
  identity_id:          UUID
  jurisdiction_code:    String
  rule_set_id:          UUID           // KYCJurisdictionRuleSet version in force at review time
  review_type:          KYCReviewType
  trigger_event_id:     UUID?          // FK → KYCTriggerEvent if triggered
  initiated_at:         DateTime
  completed_at:         DateTime?
  outcome:              KYCOutcome
  outcome_reason:       String?
  verification_level:   String?
  review_method:        ReviewMethod   // AUTOMATED | MANUAL | HYBRID
  reviewer_id:          String?
  next_review_due:      Date?
  notes:                String?
  // system time only (no valid time — the record represents when the review occurred)
  st_from:              DateTime       // Set at insert; immutable
}
```

| KYCReviewType | Description |
|---|---|
| `INITIAL` | First-time check for this jurisdiction |
| `PERIODIC` | Scheduled review |
| `TRIGGERED` | Initiated by Trigger Engine event |
| `REMEDIATION` | Follow-up after FAIL or INCOMPLETE |
| `VOLUNTARY` | Customer-initiated upgrade |
| `REGULATORY_REQUEST` | Mandated by regulatory instruction |

| KYCOutcome | Description |
|---|---|
| `PASS` | All required checks passed |
| `PASS_WITH_CONDITIONS` | Passed with operational restrictions |
| `FAIL` | Checks failed |
| `INCONCLUSIVE` | Insufficient information |
| `IN_PROGRESS` | Review not yet complete |
| `EXPIRED` | Previous pass has lapsed |
| `WITHDRAWN` | Review withdrawn |

### 7.3 KYCCheck and KYCDocument

```
KYCCheck {                             // Operational; immutable
  check_id:           UUID
  kyc_record_id:      UUID
  requirement_id:     UUID
  check_type:         RequirementType
  provider:           String?
  provider_reference: String?
  outcome:            CheckOutcome     // PASS | FAIL | REFER | NOT_PERFORMED
  outcome_detail:     String?
  performed_at:       DateTime?
  raw_response:       JSON?            // Encrypted at rest
  st_from:            DateTime
}

KYCDocument {                          // Operational; immutable
  document_id:        UUID
  kyc_record_id:      UUID
  requirement_id:     UUID
  document_type:      DocumentType
  issuing_country:    ISO-3166-1 Alpha-2
  issue_date:         Date?
  expiry_date:        Date?
  is_certified:       Boolean
  storage_reference:  String           // Secure document store reference
  submitted_at:       DateTime
  verified_at:        DateTime?
  verified_by:        String?
  st_from:            DateTime
}
```

### 7.4 Derived KYC Status View

```
IdentityKYCView {                      // Computed; not persisted
  identity_id:    UUID
  jurisdictions: [
    {
      jurisdiction_code:       String
      address_role:            AddressRole
      current_outcome:         KYCOutcome
      verification_level:      String?
      rule_set_version:        String
      last_review_completed:   DateTime?
      next_review_due:         Date?
      in_progress_review_id:   UUID?
      operational_permissions: OperationPermission[]
    }
  ]
  overall_usability:           AccountUsabilityState
}
```

---

## 8. KYC Review Trigger Engine

### 8.1 Design Principles

The KYC Review Trigger Engine is a **fully externalised, independently deployable rule service**. It has no write access to identity, account, or KYC records. Its only outputs are `KYCTriggerEvent` records and `KYCReviewRequired` domain events.

Trigger rules may be modified at any time without a core banking release. The active rule set is versioned independently.

### 8.2 KYCTriggerRuleSet

```
KYCTriggerRuleSet {                    // Reference data; versioned
  rule_set_id:    UUID
  version:        String
  effective_from: DateTime
  effective_to:   DateTime?
  rules:          KYCTriggerRule[]
  description:    String
  regulatory_basis: String?
  created_by:     String
  created_at:     DateTime
}
```

Exactly one `KYCTriggerRuleSet` with `effective_to = null` at any time.

### 8.3 KYCTriggerRule

```
KYCTriggerRule {
  rule_id:                  UUID
  rule_name:                String
  description:              String
  is_active:                Boolean
  event_types:              EventType[]
  conditions:               TriggerCondition[]
  condition_logic:          ConditionLogic        // AND | OR | CUSTOM_EXPRESSION
  custom_expression:        String?
  scope:                    TriggerScope          // IDENTITY | ACCOUNT | BOTH
  jurisdictions:            String[]              // [] = all
  identity_types:           IdentityType[]        // [] = all
  review_urgency:           ReviewUrgency         // IMMEDIATE | WITHIN_24H | WITHIN_7_DAYS | NEXT_PERIODIC
  review_types_to_initiate: KYCReviewType[]
  suppress_if_in_progress:  Boolean
  cooldown_days:            Integer?
  priority:                 Integer
}

TriggerCondition {
  condition_id: UUID
  field_path:   String             // JSONPath into event payload or entity state
  operator:     ConditionOperator  // EQ | NEQ | GT | LT | GTE | LTE | IN | NOT_IN
                                   // | CHANGED | CHANGED_TO | CHANGED_FROM
                                   // | EXCEEDS_THRESHOLD | PATTERN_MATCH
  value:        String
  value_type:   ValueType          // STRING | NUMBER | DATE | BOOLEAN | ENUM | LIST
}
```

### 8.4 Events That May Trigger KYC Review

**Identity events:** `IdentityLegalNameChanged`, `IdentityPrimaryAddressChanged`, `IdentitySecondaryAddressAdded`, `IdentitySecondaryAddressRemoved`, `IdentityRiskClassificationChanged`, `TaxIdentifierAdded`, `KYCDocumentExpired`, `KYCRecordExpired`, `BeneficialOwnershipChanged`, `DirectorRegistryChanged`

**Account events:** `AccountCreated`, `AccountAddressChanged`, `LargeTransactionDetected`, `UnusualTransactionPatternDetected`, `CounterpartyJurisdictionAlert`, `AccountDormancyEntered`

**External/regulatory events:** `SanctionsListUpdated`, `PEPListUpdated`, `RegulatoryDirectiveReceived`, `AdverseMediaAlert`

### 8.5 KYCTriggerEvent

```
KYCTriggerEvent {                      // Operational; immutable
  trigger_event_id:     UUID
  rule_id:              UUID
  rule_set_version:     String
  source_event_id:      UUID
  source_event_type:    EventType
  identity_id:          UUID
  account_id:           UUID?
  jurisdiction_code:    String
  review_urgency:       ReviewUrgency
  review_types:         KYCReviewType[]
  evaluation_timestamp: DateTime
  condition_outcomes:   ConditionOutcome[]
  suppressed:           Boolean
  suppression_reason:   String?
  st_from:              DateTime
}
```

**Guarantees:** Idempotent (deduplication by `source_event_id` + `rule_id`); `suppress_if_in_progress` prevents redundant triggers; `cooldown_days` prevents high-frequency re-triggering; all evaluations (including non-firing) are logged.

---

## 9. Account Reference Data

### 9.1 Account Core Record

The Account core record holds only immutable facts. All mutable configuration is held in `AccountVersion`.

```
Account {                              // Reference data; core record immutable
  account_id:        UUID             // Immutable surrogate key
  ownership_type:    OwnershipType    // SOLE | JOINT | MULTIPLE; immutable after creation
  default_bucket_id: UUID             // FK → BucketDefinition.bucket_id; immutable; see Section 16
  opened_at:         DateTime         // Immutable
  created_at:        DateTime
  created_by:        UUID
}
```

Owners are not stored on the `Account` core record. Instead, a separate `AccountOwner` table holds the full set of current and historical owners (Section 9.4). The `OwnershipType` is fixed at account creation and determines which ownership rules apply for the lifetime of the account.

### 9.2 AccountVersion — Mutable Account Configuration

```
AccountVersion {                       // Reference data; bi-temporal
  version_id:       UUID
  account_id:       UUID
  // BiTemporalRecord fields
  vt_from, vt_to, st_from, st_to, recorded_by, record_reason

  account_name:               String       // As presented externally; changes trigger CoP update
  account_status:             AccountStatus  // PENDING | ACTIVE | RESTRICTED | DORMANT | CLOSED
  address_id:                 UUID         // FK → Address.address_id; defines account jurisdiction
  product_code:               String
  eod_config_id:              UUID         // FK → EndOfDayConfig; see Section 12
  closed_at:                  DateTime?
  residual_funds_account_id:  UUID?        // External account to receive residual funds on closure;
                                           // null until account is CLOSED; set by CloseAccount
}
```

### 9.3 Account Status Transitions

```
PENDING     → ACTIVE       (All usability conditions met; Section 10)
ACTIVE      → RESTRICTED   (KYC review triggered; regulatory hold; fraud flag)
ACTIVE      → DORMANT      (Inactivity threshold reached)
DORMANT     → ACTIVE       (Customer activity; usability re-evaluated)
DORMANT     → RESTRICTED   (KYC expired during dormancy)
RESTRICTED  → ACTIVE       (Hold lifted; usability conditions re-met)
RESTRICTED  → CLOSED       (Regulatory closure)
ACTIVE      → CLOSED       (Customer request; all buckets at zero)
DORMANT     → CLOSED       (Dormancy escalation)
```

### 9.4 Account Ownership Model

#### 9.4.1 OwnershipType

| OwnershipType | Owners | Owner Set Mutable? | Who May Close |
|---|---|---|---|
| `SOLE` | Exactly 1 | No | The sole owner |
| `JOINT` | Exactly 2 | No | Either owner |
| `MULTIPLE` | N ≥ 1 | Yes (via `ChangeOwners`) | Any current owner |

`OwnershipType` is set at account creation and **never changes**. Changing the ownership model requires closing the existing account and opening a new one.

#### 9.4.2 AccountOwner — System-Time Versioned Ownership Record

`AccountOwner` records are **system-time only** (no valid time). Each record represents one ownership tenure: the period between when an owner was added (`st_from`) and when they were removed (`st_to`). `st_to IS NULL` means the owner is currently active.

```
AccountOwner {                         // System-time versioned; one record per tenure
  owner_record_id:            UUID     // Immutable surrogate key
  account_id:                 UUID     // FK → Account.account_id
  identity_id:                UUID     // FK → Identity.identity_id
  st_from:                    DateTime // When this owner was added
  st_to:                      DateTime? // When this owner was removed; null = currently active

  // Add audit
  add_initiated_by_owner:     UUID     // identity_id of the owner who requested the add
                                       // (empty for accounts opened with multiple initial owners)
  added_by:                   UUID     // principal_id of the executing actor (may be support staff)
  add_reason:                 String

  // Remove audit (null while owner is active)
  remove_initiated_by_owner:  UUID?    // identity_id of the owner who requested removal
  removed_by:                 UUID?    // principal_id of the executing actor
  remove_reason:              String?
}
```

**Cardinality rules:**
- For `SOLE` accounts: exactly 1 `AccountOwner` record with `st_to IS NULL` at all times.
- For `JOINT` accounts: exactly 2 `AccountOwner` records with `st_to IS NULL` at all times.
- For `MULTIPLE` accounts: ≥ 1 `AccountOwner` record with `st_to IS NULL` at all times.
- When an account is `CLOSED`, all `AccountOwner` records are closed (`st_to` set) atomically with the closing `AccountVersion`.

#### 9.4.3 KYC Gating for Multi-Owner Accounts

For **SOLE** accounts, usability evaluation considers only the single owner's KYC state (existing behaviour — see Section 10).

For **JOINT** and **MULTIPLE** accounts, usability is the **worst-case** level derived by evaluating every current owner's KYC state independently and taking the most restrictive result. Formally:

```
usability_level = min_ordinal(
  evaluate_owner_kyc(owner)
  for each AccountOwner where account_id = this AND st_to IS NULL
)
```

Where `evaluate_owner_kyc(owner)` applies the same logic as the single-owner case (Section 10.2–10.3): it checks each jurisdiction linked to the owner's addresses and returns a usability level.

**Consequence**: Adding a new owner whose KYC review is `IN_PROGRESS` immediately downgrads the account's usability (typically to `INBOUND_ONLY`). The account's full usability is only restored once that owner's KYC reaches `PASS` or `PASS_WITH_CONDITIONS`.

**Activation**: For JOINT and MULTIPLE accounts, `ActivateAccount` does not force `FULL_ACCESS` directly. It calls `RecomputeUsability`, which evaluates all current owners' KYC states and sets the level accordingly. A JOINT account activated before either owner has passed KYC will not reach `FULL_ACCESS` until both have passed.

---

### 9.5 Ownership Change Operations

Ownership changes apply only to **MULTIPLE** accounts. SOLE and JOINT accounts have fixed owner sets; attempting to change owners on these returns `OWNERSHIP_CHANGE_NOT_PERMITTED`.

#### 9.5.1 ChangeOwnersRequest

```
ChangeOwnersRequest {
  account_id:           UUID
  add_identity_ids:     UUID[]     // Identities to add as owners; may be empty
  remove_identity_ids:  UUID[]     // Current owners to remove; may be empty
  initiated_by_owner_id: UUID      // Must be a current owner; the owner requesting the change
  principal_id:         UUID       // Executing actor (may be support staff; recorded separately)
  correlation_id:       UUID
  change_reason:        String
}
```

At least one of `add_identity_ids` or `remove_identity_ids` must be non-empty.

#### 9.5.2 Validation Rules

| Rule | Error Code |
|---|---|
| `account.ownership_type ≠ MULTIPLE` | `OWNERSHIP_CHANGE_NOT_PERMITTED` |
| `account_status` not in `{ACTIVE, RESTRICTED}` | `ACCOUNT_NOT_ACTIVE` |
| `initiated_by_owner_id` is not a current owner | `INITIATOR_NOT_AN_OWNER` |
| `initiated_by_owner_id` appears in `add_identity_ids` | `INITIATOR_IN_ADD_LIST` |
| Any identity appears in both `add_identity_ids` and `remove_identity_ids` | `IDENTITY_IN_BOTH_LISTS` |
| Any identity in `remove_identity_ids` is not a current owner | `NOT_AN_OWNER` |
| Any identity in `add_identity_ids` is already a current owner | `ALREADY_AN_OWNER` |
| `len(current_owners) - len(removes) + len(adds) < 1` | `WOULD_REMOVE_ALL_OWNERS` |

Note: `initiated_by_owner_id` **may** appear in `remove_identity_ids` — an owner may remove themselves as part of a batch change (self-removal). The `WOULD_REMOVE_ALL_OWNERS` check ensures the result of a self-removal still leaves at least one owner.

#### 9.5.3 Execution (Atomic Transaction)

```
ChangeOwners execution:

1. Read current owners (inside transaction).
2. Apply validation rules (Section 9.5.2).
3. Removes first: for each identity in remove_identity_ids,
     close AccountOwner record (st_to = now,
       remove_initiated_by_owner = initiated_by_owner_id,
       removed_by = principal_id,
       remove_reason = change_reason).
4. Then adds: for each identity in add_identity_ids,
     insert new AccountOwner record (st_from = now,
       add_initiated_by_owner = initiated_by_owner_id,
       added_by = principal_id,
       add_reason = change_reason).
5. Commit transaction.
6. RecomputeUsability — re-derives usability from the new owner set's KYC states.
7. Emit AccountOwnerRemoved event for each removed identity.
8. Emit AccountOwnerAdded event for each added identity.
```

Removes always execute before adds within the same transaction, so a "replace owner A with owner B" change never temporarily violates the ≥1 owner constraint.

---

## 10. Account Usability Conditions

### 10.1 Usability Evaluation

Account usability is derived from KYC status across relevant jurisdictions and identity risk classification. It is computed by the **Account Usability Service** and stored as `AccountUsabilityState` in the operational layer.

```
AccountUsabilityState {                // Operational; derived; persisted for efficiency
  state_id:         UUID
  account_id:       UUID
  computed_at:      DateTime
  usability_level:  UsabilityLevel    // FULL_ACCESS | LIMITED_ACCESS | INBOUND_ONLY
                                      // | READ_ONLY | BLOCKED
  blocking_reasons: BlockingReason[]
  st_from:          DateTime
  st_to:            DateTime?         // Closed when re-evaluated
}
```

### 10.2 Minimum Conditions for Any Access

For **SOLE** accounts (single owner), the following conditions are evaluated for that owner:

```
CONDITION_A: Latest KYCRecord for identity primary jurisdiction → outcome IN (PASS, PASS_WITH_CONDITIONS) AND next_review_due > today
CONDITION_B: Latest KYCRecord for account jurisdiction → outcome IN (PASS, PASS_WITH_CONDITIONS) AND next_review_due > today
CONDITION_C: No IMMEDIATE urgency review unresolved
CONDITION_D: Identity risk_classification ≠ SANCTIONED
CONDITION_E: No urgency window expired without resolution
```

If the identity and account share the same jurisdiction, one `KYCRecord` satisfies both A and B.

For **JOINT** and **MULTIPLE** accounts, conditions A–E are evaluated independently for **every current owner**. The resulting usability level for each owner is computed individually; the account's `AccountUsabilityState` is set to the most restrictive result across all owners:

```
account_usability = min_ordinal(
  evaluate_conditions_A_to_E(owner)
  for each current AccountOwner
)
```

This means:
- A single owner with an `IN_PROGRESS` KYC review restricts the whole account to `INBOUND_ONLY`.
- A single `SANCTIONED` owner blocks the whole account regardless of other owners.
- The account reaches `FULL_ACCESS` only when every current owner satisfies all conditions at FULL level.

`RecomputeUsability` is called automatically after:
- `ActivateAccount` (for JOINT/MULTIPLE)
- `ChangeOwners` (after every add/remove batch)
- `CompleteKYCReview` when `recompute_usability = true` and an `account_id` is provided

### 10.3 Graduated Usability Levels

| UsabilityLevel | Conditions | Permitted Operations |
|---|---|---|
| `FULL_ACCESS` | All conditions; STANDARD+ verification level | All operations |
| `LIMITED_ACCESS` | A and B at BASIC level | Inbound credits; outbound within VerificationLevel limits |
| `INBOUND_ONLY` | Review triggered; not urgency-blocking | Inbound credits only |
| `READ_ONLY` | IMMEDIATE review unresolved past urgency window | Balance/statement enquiry only |
| `BLOCKED` | SANCTIONED identity; court/regulatory order | No transactions |

---

## 11. External Account Identification

### 11.1 ExternalIdentifier

```
ExternalIdentifier {                   // Reference data; bi-temporal
  identifier_id:  UUID
  account_id:     UUID
  // BiTemporalRecord fields
  vt_from, vt_to, st_from, st_to, recorded_by, record_reason

  scheme:         IdentifierScheme
  identifiers:    Map<String, String>  // Scheme-specific fields
  is_primary:     Boolean
}
```

| Scheme | Fields | Notes |
|---|---|---|
| `UK_BACS` | `sort_code`, `account_number`, `account_name` | UK domestic; Faster Payments, BACS |
| `UK_OPEN_BANKING` | `sort_code`, `account_number`, `account_name`, `iban` | OBIE compliant |
| `IBAN_BIC` | `iban`, `bic` | SEPA, SWIFT |
| `US_ACH` | `routing_number`, `account_number`, `account_type` | US domestic |
| `VIRTUAL_ACCOUNT` | `virtual_iban` | Pooled/virtual overlay |

---

## 12. Account End-of-Day Cut-Off

### 12.1 Purpose

Every account has a defined **End-of-Day (EoD) cut-off** time. This cut-off:

- Determines which transactions are included in a given **business day** for that account.
- Governs the **closing balance** used for daily interest accrual and fee calculation.
- Produces an auditable, reproducible `DailyBalanceSnapshot` for every bucket.
- Ensures that the same transaction is never counted in two business days.

The EoD cut-off is held in an independently versioned `EndOfDayConfig` record, so it can be changed (e.g. when an account migrates to a new processing system) without altering the account record itself, and the history of which cut-off applied on which day is fully preserved.

### 12.2 EndOfDayConfig

```
EndOfDayConfig {                       // Reference data; bi-temporal
  config_id:        UUID
  // BiTemporalRecord fields
  vt_from, vt_to, st_from, st_to, recorded_by, record_reason

  config_name:      String             // e.g. "UK_STANDARD", "NYC_0700"
  cut_off_time:     Time               // Wall-clock time, e.g. 22:00:00
  cut_off_timezone: IANA TZ            // e.g. "Europe/London", "America/New_York"
  cut_off_basis:    CutOffBasis        // CALENDAR_DAY | BUSINESS_DAY
  business_day_calendar: String?       // Calendar ID if BUSINESS_DAY (e.g. "UK_BANKING")
  description:      String
}
```

**Interpretation**: A transaction with `booking_datetime = 2026-03-07T23:15:00Z` on an account with `cut_off_time = 22:00:00 Europe/London` falls into business day 2026-03-08, not 2026-03-07 (assuming BST/GMT = UTC at that date).

### 12.3 DailyBalanceSnapshot

```
DailyBalanceSnapshot {                 // Operational; immutable; produced by EoD processing
  snapshot_id:          UUID
  bucket_id:            UUID
  account_id:           UUID
  business_day:         Date           // The business day this snapshot represents
  eod_config_id:        UUID           // Which config was in force; for audit
  cut_off_datetime:     DateTime       // Exact UTC moment the day ended for this account
  opening_balance:      Decimal(28,8)  // Equals prior day's closing_balance
  closing_balance:      Decimal(28,8)  // Balance at cut_off_datetime
  credit_count:         Integer
  credit_total:         Decimal(28,8)
  debit_count:          Integer
  debit_total:          Decimal(28,8)
  accrued_interest:     Decimal(28,8)  // Interest accrued on this day's closing balance
  accrued_fee:          Decimal(28,8)  // Fees accrued this day (maintenance, overdraft, etc.)
  currency:             ISO-4217
  produced_at:          DateTime       // When EoD processing ran
  produced_by:          String         // Process identifier
  is_corrected:         Boolean        // True if a later correction snapshot supersedes
  correction_of:        UUID?          // Original snapshot_id if this is a correction
  st_from:              DateTime
}
```

Snapshots are **immutable**. If a correction is needed (e.g. a late posting is backdated), a new correction snapshot is produced and the original is flagged `is_corrected = true`. Both are retained for full audit.

### 12.4 Interest and Fee Accrual

- Interest accrues daily on the **closing balance** of each bucket, using the `DailyBalanceSnapshot.closing_balance` and the `InterestStructure` in force at `cut_off_datetime`.
- Fee accrual (e.g. daily overdraft fee) uses the same snapshot.
- Accrued amounts are held in `DailyBalanceSnapshot.accrued_interest` and `accrued_fee` — they are **not** immediately posted to the ledger. They are posted according to `InterestStructure.payment_frequency` and `FeeSchedule` payment schedule.
- Because the `EndOfDayConfig` is versioned and referenced from the snapshot, an auditor can always reproduce exactly which cut-off time produced which closing balance on any historical business day.

---

## 13. Bucket Reference Data

### 13.1 Separation of Bucket Definition from Bucket State

The Bucket is split into two distinct stores:

- `BucketDefinition` — **reference data**: what the bucket *is*, its type traits, rules, and configuration.
- `BucketBalance` / `DailyBalanceSnapshot` — **operational data**: what the bucket *contains* at any point in time.

This separation means that changing a bucket's name or rule set never touches the operational balance records, and balance queries never need to inspect configuration tables.

### 13.2 BucketDefinition

```
BucketDefinition {                     // Reference data; core record immutable
  bucket_id:          UUID             // Immutable surrogate key
  account_id:         UUID             // FK → Account.account_id; immutable
  currency:           ISO-4217         // Immutable after creation; see 13.4
  is_default:         Boolean          // Immutable after creation; see Section 16
  opened_at:          DateTime         // Immutable
  created_at:         DateTime
  created_by:         UUID
}
```

### 13.3 BucketVersion — Mutable Bucket Configuration

```
BucketVersion {                        // Reference data; bi-temporal
  version_id:             UUID
  bucket_id:              UUID
  // BiTemporalRecord fields
  vt_from, vt_to, st_from, st_to, recorded_by, record_reason

  bucket_name:            String
  bucket_status:          BucketStatus       // ACTIVE | FROZEN | PENDING_CLOSURE | CLOSED
  type_traits:            BucketTypeTrait[]  // Composable; see Section 14
  rule_set_id:            UUID              // FK → BucketRuleSet; see Section 15
  interest_structure_id:  UUID?             // FK → InterestStructure; see Section 23
  fee_schedule_id:        UUID?             // FK → FeeSchedule; see Section 21
  overdraft_config_id:    UUID?             // FK → OverdraftConfig; see Section 22
  display_order:          Integer
}
```

### 13.4 Currency Immutability

`BucketDefinition.currency` is set at creation and **never changes**. To hold a different currency, a new bucket must be created. This ensures that all historical ledger entries for a bucket share a single currency and no retroactive FX ambiguity arises.

---

## 14. Bucket Types — Composable Traits

### 14.1 Design

In v1.0 and v1.1, bucket type was a single enumerated value. In v1.2, bucket behaviour is determined by a **set of composable trait flags** stored as `BucketTypeTrait[]` on `BucketVersion`. Each trait activates a specific behavioural module. Traits may be combined freely, subject to compatibility rules (Section 14.3).

### 14.2 BucketTypeTrait Values

| BucketTypeTrait | Effect |
|---|---|
| `TRANSACTIONAL` | Standard debit/credit operations; unrestricted origin types |
| `SAVINGS` | Enforces `min_balance ≥ 0`; debits restricted to `OWNER_TRANSFER` only |
| `NOTICE_PERIOD` | Withdrawals require advance notice; `withdrawal_notice_days` in RuleSet is mandatory |
| `FIXED_TERM` | Funds locked until `maturity_date`; limited early withdrawal per `partial_withdrawal_config` |
| `INVESTMENT_WINDOW` | Accepts credits only during `investment_window_open` to `investment_window_close`; rejects credits outside window |
| `FOREIGN_CURRENCY` | Bucket currency differs from account primary currency; FX always required for inter-bucket transfers |
| `OVERDRAFT_ELIGIBLE` | Bucket may carry an `OverdraftConfig`; balance may go negative up to `authorised_limit` |
| `ESCROW` | Funds held for a specified third-party purpose; release requires `escrow_release_condition` |
| `CREDIT_FACILITY` | Bucket is itself a credit line; opening balance is a negative limit |

### 14.3 Trait Compatibility Rules

| Trait Combination | Permitted? | Notes |
|---|---|---|
| `SAVINGS` + `NOTICE_PERIOD` | ✅ | Notice savings account; withdrawal requires notice AND balance ≥ 0 |
| `SAVINGS` + `FOREIGN_CURRENCY` | ✅ | Foreign-currency savings; FX on inter-bucket transfers |
| `FIXED_TERM` + `INVESTMENT_WINDOW` | ✅ | Standard fixed-term deposit with subscription window |
| `FIXED_TERM` + `NOTICE_PERIOD` | ✅ | Fixed term with notice required even after maturity |
| `FIXED_TERM` + `SAVINGS` | ✅ | Fixed term with minimum balance floor post-maturity |
| `SAVINGS` + `OVERDRAFT_ELIGIBLE` | ❌ | Incompatible; SAVINGS enforces min_balance ≥ 0 |
| `FIXED_TERM` + `OVERDRAFT_ELIGIBLE` | ❌ | Incompatible; fixed term funds are locked |
| `ESCROW` + `OVERDRAFT_ELIGIBLE` | ❌ | Incompatible |
| `TRANSACTIONAL` + any other trait | ✅ | TRANSACTIONAL is the baseline; may be combined with restrictions |
| `CREDIT_FACILITY` + `OVERDRAFT_ELIGIBLE` | ❌ | Redundant; credit facility is inherently overdraft-eligible |

Incompatible combinations MUST be rejected at bucket creation with `INCOMPATIBLE_BUCKET_TRAITS`.

### 14.4 Trait-Specific Configuration in BucketRuleSet

When a trait is present, the corresponding configuration fields in `BucketRuleSet` (Section 15) become mandatory:

| Trait | Mandatory RuleSet Fields |
|---|---|
| `NOTICE_PERIOD` | `withdrawal_notice_days` |
| `FIXED_TERM` | `maturity_date`, `partial_withdrawal_config` |
| `INVESTMENT_WINDOW` | `investment_window_open`, `investment_window_close` |
| `ESCROW` | `escrow_purpose`, `escrow_release_condition` |
| `OVERDRAFT_ELIGIBLE` | `overdraft_config_id` on `BucketVersion` |

---

## 15. Bucket Rule Sets

### 15.1 BucketRuleSet

`BucketRuleSet` is reference data — it is versioned and referenced by `BucketVersion.rule_set_id`. When rules change for a bucket, a new `BucketVersion` is created pointing to the new `BucketRuleSet`. The old rule set is retained for historical audit.

```
BucketRuleSet {                        // Reference data; immutable once created
  rule_set_id:                UUID
  created_at:                 DateTime
  created_by:                 UUID
  description:                String

  // Balance constraints
  min_balance:                Decimal?         // Absolute floor (null = no floor)
  max_balance:                Decimal?         // Absolute ceiling (null = no ceiling)

  // Single transaction limits
  min_transaction_debit:      Decimal?
  max_transaction_debit:      Decimal?
  min_transaction_credit:     Decimal?
  max_transaction_credit:     Decimal?

  // Volume limits (rolling)
  daily_debit_limit:          Decimal?
  monthly_debit_limit:        Decimal?
  daily_credit_limit:         Decimal?
  monthly_credit_limit:       Decimal?

  // Origin restrictions
  allowed_debit_origins:      OriginType[]
  allowed_credit_origins:     OriginType[]

  // NOTICE_PERIOD trait
  withdrawal_notice_days:     Integer?

  // FIXED_TERM trait
  maturity_date:              Date?
  partial_withdrawal_config:  PartialWithdrawalConfig?    // See 15.2

  // INVESTMENT_WINDOW trait
  investment_window_open:     DateTime?        // Credits only accepted from this moment
  investment_window_close:    DateTime?        // Credits rejected after this moment

  // ESCROW trait
  escrow_purpose:             String?
  escrow_release_condition:   String?          // Human-readable; machine-actionable via event

  // Authentication
  requires_owner_auth:        Boolean          // MFA required for debits
  cooling_off_hours:          Integer?         // Post-creation delay before debits allowed
}
```

### 15.2 PartialWithdrawalConfig

Supports FIXED_TERM buckets that permit limited early withdrawal of principal.

```
PartialWithdrawalConfig {
  allowed_withdrawals_per_term: Integer?    // Max number of partial withdrawals; null = unlimited
  max_withdrawal_pct_per_event: Decimal?    // Max % of current balance per withdrawal; null = no limit
  max_withdrawal_pct_per_term:  Decimal?    // Cumulative max % of opening balance per term
  early_withdrawal_penalty:     FeeRuleRef? // Reference to FeeRule applied on each withdrawal
  min_residual_balance:         Decimal?    // Minimum balance that must remain after any withdrawal
}
```

### 15.3 Rule Evaluation Order

Evaluated on every proposed transaction in strict order; failure at any step rejects the transaction:

1. `AccountVersion.account_status = ACTIVE`
2. `BucketVersion.bucket_status = ACTIVE`
3. `AccountUsabilityState.usability_level` not `BLOCKED` or `READ_ONLY`
4. KYC Verification Level permits the operation type and amount
5. `allowed_debit_origins` / `allowed_credit_origins`
6. Investment window check (if `INVESTMENT_WINDOW` trait): credit rejected outside window
7. `maturity_date` check (if `FIXED_TERM`): debit rejected before maturity unless partial withdrawal
8. `withdrawal_notice_days` check (if `NOTICE_PERIOD`): debit requires lodged notice
9. `PartialWithdrawalConfig` checks (if applicable): count and percentage limits
10. `min_transaction_debit` / `max_transaction_debit`
11. `daily_debit_limit` / `monthly_debit_limit`
12. `available_balance + overdraft_limit ≥ transaction_amount`
13. `min_balance` floor (post-transaction projection)
14. `max_balance` ceiling (credits)
15. `requires_owner_auth` — MFA token check
16. `cooling_off_hours` — post-creation hold
17. Fee calculation and reservation

---

## 16. Default Bucket

### 16.1 Immutability

The Default Bucket is designated at account creation via `Account.default_bucket_id` and is **permanently immutable**. It cannot be changed, reassigned, or overridden for any reason during the lifetime of the account. This design decision enforces:

- **Account currency immutability**: `Account.primary_currency` is derived from `DefaultBucket.currency`. Since neither the default bucket designation nor the bucket's currency can change, the account's primary currency is fixed for life.
- **Predictability of payment routing**: All external payment schemes, Direct Debit mandates, and Standing Orders reference the account via its external identifier. The currency of inbound/outbound payments is always known and never requires retroactive FX reasoning.
- **Auditability**: There is never ambiguity about which bucket processed a given external payment.

### 16.2 Default Bucket Traits

The Default Bucket MUST include the `TRANSACTIONAL` trait. It MAY include `OVERDRAFT_ELIGIBLE`. It MUST NOT include `SAVINGS`, `FIXED_TERM`, `NOTICE_PERIOD`, `INVESTMENT_WINDOW`, or `ESCROW` traits.

### 16.3 Role and Responsibilities

| Responsibility | Detail |
|---|---|
| Inbound external payments | All credits from external sources posted to Default Bucket |
| Outbound external payments | All debits to external destinations drawn from Default Bucket |
| Standing Orders | Always executed against Default Bucket |
| Direct Debits | Always collected from Default Bucket |
| Account primary currency | `BucketDefinition.currency` of Default Bucket defines `Account.primary_currency` |
| Sweep target | Default Bucket is the implicit target for bucket closure sweeps (Section 18) |

### 16.4 Default Bucket Closure

The Default Bucket **cannot be closed in isolation**. It may only be closed as part of **account closure** (Section 28.5). On account closure:

1. All non-default buckets are closed first (Section 18).
2. After all non-default bucket balances are swept to the Default Bucket, the Default Bucket balance represents the total residual account balance.
3. An external destination must be provided: `closure_payment_instruction` specifying counterparty account details.
4. The residual balance is transferred to the external destination via the appropriate payment scheme.
5. Once the transfer is confirmed and the Default Bucket balance reaches zero, the account status transitions to `CLOSED`.

---

## 17. Bucket Operational State

### 17.1 Separation from Reference Data

Bucket balances and accruals are held entirely in the operational layer, separate from `BucketDefinition` and `BucketVersion`.

### 17.2 BucketBalance

```
BucketBalance {                        // Operational; maintained by ledger processing
  balance_id:             UUID
  bucket_id:              UUID
  account_id:             UUID
  // System time (the balance is a current-view record, closed when updated)
  st_from:                DateTime
  st_to:                  DateTime?    // Null = current balance

  current_balance:        Decimal(28,8)    // Settled ledger balance
  available_balance:      Decimal(28,8)    // current_balance - reserved_amount + overdraft headroom
  reserved_amount:        Decimal(28,8)    // Funds on hold (pending authorisations, fees reserved)
  accrued_interest:       Decimal(28,8)    // Interest accrued since last payment; not yet posted
  accrued_fees:           Decimal(28,8)    // Fees accrued since last posting
  currency:               ISO-4217         // Denormalised from BucketDefinition for query efficiency
}
```

`BucketBalance` records are **never updated in place**. Each change closes the current record (`st_to = now`) and inserts a new record. The full balance history is therefore queryable as a time series.

### 17.3 Derived Balance for Overdraft-Eligible Buckets

```
available_balance = current_balance
                  + (overdraft_config.authorised_limit if OVERDRAFT_ELIGIBLE else 0)
                  - reserved_amount
```

---

## 18. Bucket Closure

### 18.1 Closure Initiation

Bucket closure may be initiated by the account owner for any non-default bucket. The closure process is structured to handle the residual balance automatically.

### 18.2 Closure Process

```
1. Owner submits CloseBucketRequest {
     bucket_id:             UUID
     target_bucket_id:      UUID?    // Destination for residual balance; null = Default Bucket
     fx_process:            FXProcess?  // Override FX process for the closure sweep; null = account default
   }

2. System validates:
   a. bucket_id ≠ account.default_bucket_id (Default Bucket cannot be individually closed)
   b. BucketVersion.bucket_status = ACTIVE
   c. No pending (unconfirmed) transactions against the bucket
   d. No unexpired WithdrawalNotice records (NOTICE_PERIOD trait)
   e. If FIXED_TERM and maturity_date > today: early closure permitted only if
      PartialWithdrawalConfig allows it; penalty fee calculated

3. BucketVersion updated: bucket_status = PENDING_CLOSURE (new bi-temporal version created)

4. Residual sweep:
   a. target = target_bucket_id ?? account.default_bucket_id
   b. If bucket.currency == target.currency: direct transfer (no FX)
   c. If bucket.currency ≠ target.currency:
      - FXConversionRequest created (Section 20)
      - If fx_process = QUOTED_ACCEPTED: quote presented to owner; closure pauses
        pending acceptance
      - On acceptance (or for non-quote processes): FX conversion executed
   d. Ledger entry posted: DEBIT closing bucket, CREDIT target bucket
   e. Originating LedgerEntry.origin_type = BUCKET_CLOSURE_SWEEP

5. Once current_balance = 0 and reserved_amount = 0:
   BucketVersion updated: bucket_status = CLOSED
   BucketBalance closed with st_to = now
   BucketClosed event emitted

6. Any SweepRuleDefinition records with source_bucket_id or target_bucket_id = this bucket
   are deactivated (new BucketVersion of the SweepRuleDefinition with is_active = false)
```

### 18.3 Fixed-Term Early Closure

If the bucket has the `FIXED_TERM` trait and `maturity_date > today`:
- Closure is permitted only if `PartialWithdrawalConfig` allows it (or if `early_closure_permitted = true` on the rule set).
- `early_withdrawal_penalty` fee is calculated and posted against the bucket before the sweep.
- The closure instruction is recorded on the `CloseBucketRequest` as `early_closure = true`.

---

## 19. Ledger and Transaction Model

### 19.1 Principles

- The ledger is **append-only** and **immutable** — individual entries are never modified or deleted.
- Every balance movement produces a pair of double-entry `LedgerEntry` records (debit and credit), linked by `related_entry_id`.
- FX conversion details are **not embedded** in the ledger entry. A `LedgerEntry` that results from an FX conversion carries a `fx_conversion_id` reference to the separate `FXConversionRequest` record (Section 20).

### 19.2 LedgerEntry

```
LedgerEntry {                          // Operational; immutable
  entry_id:             UUID
  bucket_id:            UUID
  account_id:           UUID
  transaction_id:       UUID           // Groups the debit/credit pair (and fee entries)
  entry_type:           EntryType      // DEBIT | CREDIT
  amount:               Decimal(28,8)
  currency:             ISO-4217
  origin_type:          OriginType     // See 19.3
  principal_id:         UUID           // Authenticated principal that caused the entry
  balance_before:       Decimal(28,8)  // BucketBalance.current_balance before this entry
  balance_after:        Decimal(28,8)  // BucketBalance.current_balance after this entry
  value_date:           Date           // Economic value date
  booking_datetime:     DateTime       // When entry was processed (UTC)
  business_day:         Date           // Derived from EoD cut-off; see Section 12
  narrative:            String
  payment_reference:    String?        // External payment reference
  fx_conversion_id:     UUID?          // FK → FXConversionRequest.request_id (if applicable)
  related_entry_id:     UUID?          // The paired debit or credit entry
  mandate_id:           UUID?          // FK → DirectDebitMandate or StandingOrder if applicable
  sweep_execution_id:   UUID?          // FK → SweepExecution if applicable
  is_reversed:          Boolean
  reversal_entry_id:    UUID?          // FK → the reversal LedgerEntry
  st_from:              DateTime       // Set at insert; immutable
}
```

### 19.3 Origin Types

```
EXTERNAL_CREDIT          // Inbound from external counterparty
EXTERNAL_DEBIT           // Outbound to external counterparty
DIRECT_DEBIT             // Collected under mandate
STANDING_ORDER           // Scheduled outbound
OWNER_TRANSFER           // Owner-initiated inter-bucket transfer
BUCKET_CLOSURE_SWEEP     // Closure residual sweep
FEE_DEBIT                // System-generated fee charge
INTEREST_CREDIT          // Interest payment to bucket
INTEREST_DEBIT           // Interest charge (e.g. overdraft)
FX_CONVERSION_LEG        // One leg of an FX conversion
SWEEP_EXECUTION          // Automated sweep rule
ADJUSTMENT               // Manual adjustment by operator
CORRECTION               // Reversal or correction
```

### 19.4 Transaction Record

```
Transaction {                          // Operational; groups related ledger entries
  transaction_id:       UUID
  account_id:           UUID
  instruction_id:       UUID?          // Source instruction (payment, transfer, sweep, etc.)
  origin_type:          OriginType
  initiated_by:         UUID           // Principal
  initiated_at:         DateTime
  status:               TransactionStatus  // PENDING | AUTHORISED | SETTLED | REVERSED | FAILED
  entries:              UUID[]         // FK → LedgerEntry.entry_id
  settled_at:           DateTime?
  st_from:              DateTime
}
```

---

## 20. FX Conversion Model

### 20.1 Decoupling from Ledger

`FXConversionRequest` records are stored in a dedicated store, separate from the ledger. A `LedgerEntry` that involves an FX conversion carries `fx_conversion_id` as a foreign key reference. The conversion detail — rate, spread, provider, quote lifecycle — is never embedded in the ledger entry itself. This means:

- The ledger remains clean and currency-homogeneous per bucket.
- FX conversion history can be queried and audited independently.
- Rate disputes and reconciliation can be resolved without touching ledger records.

### 20.2 FXConversionRequest

```
FXConversionRequest {                  // Operational; append-only lifecycle
  request_id:             UUID
  account_id:             UUID
  triggering_instruction: UUID         // The transfer, closure, or sweep that required FX
  instruction_type:       FXInstructionType  // INTER_BUCKET_TRANSFER | BUCKET_CLOSURE | SWEEP | STANDING_ORDER
  source_bucket_id:       UUID
  target_bucket_id:       UUID
  source_currency:        ISO-4217
  target_currency:        ISO-4217
  fixed_side:             FixedSide    // SOURCE | TARGET (which amount is fixed)
  fixed_amount:           Decimal(28,8)
  fx_process:             FXProcess    // See 20.3
  status:                 FXConversionStatus  // See 20.4

  // Rate information (populated when quote is obtained)
  rate_record_id:         UUID?        // FK → FXRateRecord
  quoted_mid_rate:        Decimal?
  quoted_spread_bps:      Decimal?
  applied_rate:           Decimal?     // Actual rate used (sell or buy)
  rate_valid_from:        DateTime?
  rate_valid_to:          DateTime?    // Quote expiry (for QUOTED_ACCEPTED)

  // Calculated amounts
  source_amount:          Decimal?     // Populated after rate applied
  target_amount:          Decimal?
  fee_amount:             Decimal?     // FX_CONVERSION fee
  fee_currency:           ISO-4217?

  // Quote acceptance (for QUOTED_ACCEPTED)
  quote_presented_at:     DateTime?
  quote_accepted_at:      DateTime?
  quote_rejected_at:      DateTime?
  quote_expired_at:       DateTime?

  // Execution
  executed_at:            DateTime?
  provider_reference:     String?      // External provider trade ID
  debit_entry_id:         UUID?        // FK → LedgerEntry (source bucket debit)
  credit_entry_id:        UUID?        // FK → LedgerEntry (target bucket credit)
  fee_entry_id:           UUID?        // FK → LedgerEntry (fee charge)

  st_from:                DateTime
}
```

### 20.3 FX Process Types

| FXProcess | Description | Quote Step |
|---|---|---|
| `INTERNAL_RATE` | Institution's published rate card | No |
| `REAL_TIME_MARKET` | Live market feed at execution moment | No |
| `QUOTED_ACCEPTED` | Firm quote; owner must explicitly accept within expiry | Yes |
| `DAILY_FIXING` | Institution's daily published fixing rate | No |
| `EXTERNAL_PROVIDER` | Named third-party provider (e.g. CurrencyCloud, Wise) | Provider-dependent |
| `MANUAL` | Operator-entered rate; senior approval required | No |

### 20.4 FX Conversion Lifecycle

```
FXConversionStatus progression:

PENDING_RATE_REQUEST
  → RATE_OBTAINED         (rate sourced)
  → [if QUOTED_ACCEPTED]
      QUOTE_PRESENTED      (quote shown to customer)
        → QUOTE_ACCEPTED   (customer accepted)
        → QUOTE_REJECTED   (customer rejected → request cancelled)
        → QUOTE_EXPIRED    (expiry passed → request cancelled)
  → EXECUTING             (source bucket debit reserved)
  → EXECUTED              (both legs posted; fee posted)
  → FAILED                (execution error; no ledger entries posted)
  → CANCELLED             (abandoned before execution)
```

### 20.5 FXRateRecord

```
FXRateRecord {                         // Reference data; immutable
  rate_id:          UUID
  base_currency:    ISO-4217
  quote_currency:   ISO-4217
  mid_rate:         Decimal(18,8)
  buy_rate:         Decimal(18,8)
  sell_rate:        Decimal(18,8)
  spread_bps:       Decimal
  source:           FXProcess
  source_reference: String?
  valid_from:       DateTime
  valid_to:         DateTime
  created_at:       DateTime
}
```

---

## 21. Fee Structures

### 21.1 FeeSchedule

```
FeeSchedule {                          // Reference data; versioned
  schedule_id:    UUID
  created_at:     DateTime
  created_by:     UUID
  description:    String
  fees:           FeeRule[]
  effective_from: DateTime
  effective_to:   DateTime?
}
```

Referenced by `BucketVersion.fee_schedule_id`. When fee rules change, a new `FeeSchedule` is created and a new `BucketVersion` references it. The prior schedule is retained.

### 21.2 FeeRule

```
FeeRule {
  fee_rule_id:        UUID
  trigger:            FeeTrigger        // See 21.3
  fee_type:           FeeType           // FLAT | PERCENTAGE | TIERED | MINIMUM
  flat_amount:        Decimal?
  percentage_rate:    Decimal?
  tiers:              FeeTier[]?
  currency:           ISO-4217
  charge_to_bucket:   UUID?             // Target bucket for fee; null = same bucket
  cap_amount:         Decimal?
  floor_amount:       Decimal?
  waiver_conditions:  WaiverCondition[]
  description:        String
}

FeeTier {
  from_amount:    Decimal
  to_amount:      Decimal?
  rate_or_flat:   Decimal
}
```

### 21.3 Fee Triggers

| FeeTrigger | Description |
|---|---|
| `MONTHLY_MAINTENANCE` | Periodic maintenance |
| `TRANSACTION_DEBIT` | Per outbound transaction |
| `TRANSACTION_CREDIT` | Per inbound transaction |
| `INTER_BUCKET_TRANSFER` | Per inter-bucket transfer |
| `FX_CONVERSION` | Cross-currency conversion |
| `OVERDRAFT_USAGE_DAILY` | Daily authorised overdraft usage |
| `UNAUTHORISED_OVERDRAFT_DAILY` | Daily unauthorised overdraft |
| `UNAUTHORISED_OVERDRAFT_ENTRY` | Per-occurrence entry into unauthorised zone |
| `RETURNED_PAYMENT` | Outbound payment returned |
| `UNPAID_DIRECT_DEBIT` | Direct Debit returned unpaid |
| `EARLY_CLOSURE` | FIXED_TERM early closure |
| `PARTIAL_WITHDRAWAL` | FIXED_TERM partial withdrawal |
| `WITHDRAWAL_NOTICE_BREAK` | Instant access on NOTICE_PERIOD bucket |
| `DORMANCY` | Dormancy fee |
| `STATEMENT` | Paper statement |
| `CARD_REPLACEMENT` | Card replacement |
| `KYC_REMEDIATION` | Operator-assisted KYC review |

### 21.4 Waiver Conditions

| WaiverType | Description |
|---|---|
| `MIN_BALANCE_MET` | Waived if closing balance ≥ threshold throughout period |
| `PRODUCT_TIER` | Waived for specific product tier |
| `INTRODUCTORY_PERIOD` | Waived for first N days |
| `RELATIONSHIP_LINKED` | Waived if linked account meets criteria |
| `REGULATORY_EXEMPTION` | Waived per regulatory requirement |

---

## 22. Overdraft Configuration

### 22.1 OverdraftConfig

```
OverdraftConfig {                      // Reference data; versioned
  config_id:              UUID
  created_at:             DateTime
  created_by:             UUID
  description:            String

  authorised_limit:       Decimal      // Pre-agreed facility; 0 = no facility
  buffer_amount:          Decimal      // Tolerance zone; no fee/interest in this range
  unauthorised_threshold: Decimal      // Amount past authorised_limit before "unauthorised" triggers
  grace_period_hours:     Integer      // Window to cure before fee/interest begins

  authorised_interest_id:    UUID      // FK → InterestStructure
  unauthorised_interest_id:  UUID      // FK → InterestStructure
  authorised_fee_rule_id:    UUID?     // FK → FeeRule (availability fee)
  unauthorised_fee_rule_id:  UUID?     // FK → FeeRule (per-occurrence or daily)
  arrangement_fee_rule_id:   UUID?     // FK → FeeRule (one-time setup)

  requires_credit_check:  Boolean
  credit_check_reference: String?
  annual_review_date:     Date?
}
```

Referenced by `BucketVersion.overdraft_config_id`. Only applicable when `OVERDRAFT_ELIGIBLE` trait is present.

### 22.2 Available Balance with Overdraft

```
available_balance = current_balance + authorised_limit - reserved_amount
```

Enters **authorised overdraft** when `current_balance < 0`.  
Enters **unauthorised overdraft** when `current_balance < -(authorised_limit - buffer_amount)`.

| Bucket Trait | Authorised Overdraft | Unauthorised Overdraft |
|---|---|---|
| `TRANSACTIONAL` + `OVERDRAFT_ELIGIBLE` | ✅ | ✅ (policy) |
| `CREDIT_FACILITY` | ✅ (inherent) | ✅ |
| `SAVINGS` | ❌ | ❌ |
| `FIXED_TERM` | ❌ | ❌ |
| `NOTICE_PERIOD` | ❌ | ❌ |
| `ESCROW` | ❌ | ❌ |
| `FOREIGN_CURRENCY` (no OVERDRAFT_ELIGIBLE) | ❌ | ❌ |

---

## 23. Interest Structures

### 23.1 InterestStructure

```
InterestStructure {                    // Reference data; versioned
  structure_id:         UUID
  created_at:           DateTime
  created_by:           UUID
  description:          String

  structure_type:       InterestType
  tiers:                InterestTier[]
  accrual_basis:        AccrualBasis        // ACT_365 | ACT_360 | ACT_ACT | 30_360
  accrual_frequency:    AccrualFrequency    // DAILY (standard) | MONTHLY | QUARTERLY
  payment_frequency:    PaymentFrequency    // MONTHLY | QUARTERLY | ANNUALLY | AT_MATURITY
  payment_bucket_id:    UUID?              // Target for payments; null = same bucket
  compounding:          Boolean
  rate_type:            RateType           // FIXED | VARIABLE | TRACKER | AER_PUBLISHED
  base_rate_reference:  String?            // e.g. "BOE_BASE_RATE"
  margin_bps:           Decimal?
  effective_from:       DateTime
  effective_to:         DateTime?
}

InterestTier {
  from_balance:   Decimal
  to_balance:     Decimal?
  annual_rate:    Decimal
}
```

| InterestType | Description |
|---|---|
| `CREDIT_TIERED` | Positive interest by balance tier |
| `CREDIT_FLAT` | Single rate on full credit balance |
| `OVERDRAFT_AUTHORISED` | Charged on authorised negative balance |
| `OVERDRAFT_UNAUTHORISED` | Charged on unauthorised negative balance |
| `PENALTY` | Punitive rate (e.g. FIXED_TERM early break) |

### 23.2 Interest Posting

Interest accrues daily via `DailyBalanceSnapshot.accrued_interest`. On the payment date determined by `payment_frequency`, the sum of accrued interest since last payment is posted as a `LedgerEntry` with `origin_type = INTEREST_CREDIT` or `INTEREST_DEBIT`. If `payment_bucket_id` differs from the accruing bucket currency, an `FXConversionRequest` is created for the cross-currency payment leg.

---

## 24. End-of-Day Processing

### 24.1 EoD Processing Pipeline

EoD processing runs once per business day per account, triggered at the account's `EndOfDayConfig.cut_off_datetime` (converted to UTC). It is idempotent — re-running for the same business day produces the same result, or a correction snapshot if new late postings have occurred.

```
EoD Pipeline (per account per business day):

1. DETERMINE CUT-OFF
   Resolve cut_off_datetime for this business_day from active EndOfDayConfig

2. COLLECT TRANSACTIONS
   Gather all LedgerEntry records where:
     booking_datetime ≤ cut_off_datetime
     AND business_day IS NULL (not yet assigned)
   Set business_day = this business_day on each entry

3. COMPUTE CLOSING BALANCES (per bucket)
   closing_balance = opening_balance + sum(credits) - sum(debits) for this day

4. ACCRUE INTEREST (per bucket)
   Using InterestStructure in force at cut_off_datetime and closing_balance
   accrued_interest_today = closing_balance × (annual_rate / accrual_basis_divisor)

5. ACCRUE FEES (per bucket)
   For any FeeRule with daily accrual trigger (e.g. OVERDRAFT_USAGE_DAILY):
     Evaluate against closing_balance and overdraft status

6. PRODUCE DailyBalanceSnapshot (per bucket)
   Persist immutable snapshot (Section 12.3)

7. POST ACCRUED AMOUNTS (where payment schedule triggers)
   If payment_frequency period has elapsed:
     Sum accrued_interest from DailyBalanceSnapshots since last payment
     Post LedgerEntry (INTEREST_CREDIT / INTEREST_DEBIT)
     Reset accrued_interest in new BucketBalance record

8. EVALUATE SWEEP RULES (Section 26)
   Run SCHEDULED sweeps whose schedule triggers on this business_day

9. EMIT EoDCompleted EVENT
   Includes: account_id, business_day, bucket_summary[]
```

### 24.2 Late Postings

A `LedgerEntry` may arrive with a `booking_datetime` that falls in a past business day (e.g. a returned payment backdated to the original value date). In this case:

- The entry is posted to the ledger normally.
- A **correction `DailyBalanceSnapshot`** is produced for each affected past business day.
- The correction snapshot references `correction_of = original_snapshot_id`.
- Interest and fee accruals are recalculated for affected days.
- Any delta in interest/fee postings already made is reconciled as an `ADJUSTMENT` ledger entry in the current business day.

---

## 25. Standing Orders and Direct Debits

### 25.1 Standing Orders

```
StandingOrder {                        // Reference data; bi-temporal
  order_id:         UUID
  account_id:       UUID
  // BiTemporalRecord fields
  vt_from, vt_to, st_from, st_to, recorded_by, record_reason

  payee_identifier: ExternalPayeeRef   // Counterparty account details
  amount:           Decimal
  currency:         ISO-4217           // If differs from Default Bucket currency, FX applies
  frequency:        PaymentFrequency
  first_payment:    Date
  last_payment:     Date?
  reference:        String?
  fx_process:       FXProcess?         // For cross-currency; null = account default
}
```

- All Standing Orders execute against the **Default Bucket** without exception.
- If `currency ≠ DefaultBucket.currency`, an `FXConversionRequest` is created at execution time.
- Insufficient funds result in a failed standing order event (not an automatic overdraft unless overdraft policy permits).

### 25.2 Direct Debit Mandates

```
DirectDebitMandate {                   // Reference data; bi-temporal
  mandate_id:       UUID
  account_id:       UUID
  // BiTemporalRecord fields
  vt_from, vt_to, st_from, st_to, recorded_by, record_reason

  creditor_name:    String
  creditor_scheme_id: String           // e.g. UK SUN (Service User Number)
  mandate_reference: String
  max_amount:       Decimal?           // Agreed maximum; null = no limit
  currency:         ISO-4217
}
```

- All Direct Debits collected from the **Default Bucket**.
- If `currency ≠ DefaultBucket.currency`, FX conversion applies.
- Unpaid: `UNPAID_DIRECT_DEBIT` fee posted; `DirectDebitReturned` event emitted.
- Authorised overdraft may be used to honour a Direct Debit per overdraft policy.

---

## 26. Sweep Rules and Policy Engine

### 26.1 Design

Sweep rules allow the owner to automate fund movements between buckets. In v1.2, sweep rules are enhanced in two ways:

1. **Explicit rules**: Owner-defined, specifying precise source, target, amount, and schedule.
2. **Policy-based rules**: Owner selects an institution-defined policy (e.g. "Maximise Interest", "Minimise Overdraft Fee") and the engine determines the optimal sweep at each EoD.

All sweep rule definitions are **reference data** with full bi-temporal history. All sweep executions are **operational data** that is immutable and independently auditable.

### 26.2 SweepRuleDefinition

```
SweepRuleDefinition {                  // Reference data; bi-temporal
  rule_id:              UUID
  account_id:           UUID
  // BiTemporalRecord fields
  vt_from, vt_to, st_from, st_to, recorded_by, record_reason

  rule_name:            String
  rule_type:            SweepRuleType  // EXPLICIT | POLICY_BASED
  is_active:            Boolean
  priority:             Integer        // Lower = evaluated first when multiple rules apply

  // For EXPLICIT rules:
  source_bucket_id:     UUID?
  target_bucket_id:     UUID?
  trigger:              SweepTrigger?  // SCHEDULED | BALANCE_THRESHOLD | EXCESS_BALANCE | EOD
  amount_type:          SweepAmountType?  // FIXED | FULL_BALANCE | EXCESS_ABOVE_THRESHOLD | TO_TARGET_BALANCE
  fixed_amount:         Decimal?
  threshold_amount:     Decimal?       // For BALANCE_THRESHOLD and EXCESS_ABOVE_THRESHOLD
  target_balance:       Decimal?       // For TO_TARGET_BALANCE
  schedule:             CronExpression?  // For SCHEDULED trigger
  fx_process:           FXProcess?     // Overrides account default if cross-currency

  // For POLICY_BASED rules:
  policy_id:            UUID?          // FK → SweepPolicy
  policy_parameters:    Map<String,String>? // Owner-supplied overrides for the policy

  // Applied to both:
  max_single_sweep:     Decimal?       // Cap on any single sweep execution
  min_single_sweep:     Decimal?       // Minimum meaningful sweep; smaller amounts skipped
}
```

### 26.3 SweepTrigger Types

| SweepTrigger | Description |
|---|---|
| `SCHEDULED` | Fires on a cron schedule (e.g. `0 0 1 * *` = first of month) |
| `BALANCE_THRESHOLD` | Fires when source balance falls below `threshold_amount` |
| `EXCESS_BALANCE` | Fires at EoD when source balance exceeds `threshold_amount` |
| `EOD` | Fires at every EoD processing run |
| `PAYMENT_IMMINENT` | Fires when a Direct Debit or Standing Order is due within N days and Default Bucket may be insufficient |

### 26.4 SweepPolicy — Institution-Defined Policies

```
SweepPolicy {                          // Reference data; versioned
  policy_id:            UUID
  policy_name:          String         // e.g. "MAXIMISE_INTEREST", "MINIMISE_OVERDRAFT",
                                       //      "CREDIT_DEFAULT_BEFORE_DD", "BALANCE_SPREADING"
  version:              String
  effective_from:       DateTime
  effective_to:         DateTime?
  description:          String
  algorithm_reference:  String         // Reference to the policy implementation
  configurable_parameters: PolicyParameter[]
  applicable_traits:    BucketTypeTrait[]  // Bucket types this policy considers
}

PolicyParameter {
  parameter_name:   String
  parameter_type:   ValueType
  default_value:    String
  description:      String
}
```

**Example policies:**

| Policy | Behaviour |
|---|---|
| `MAXIMISE_INTEREST` | At EoD, sweeps excess balance from Default (low/no interest) to highest-rate eligible SAVINGS bucket, subject to that bucket's rules |
| `MINIMISE_OVERDRAFT` | Before EoD, checks if Default Bucket will be in overdraft; sweeps from highest-balance non-SAVINGS bucket to cover |
| `CREDIT_DEFAULT_BEFORE_DD` | N days before each scheduled Direct Debit, sweeps sufficient funds from a designated savings bucket to the Default Bucket |
| `BALANCE_SPREADING` | Distributes incoming credits across nominated buckets per configurable percentage shares |
| `ROUND_UP_SAVINGS` | After each EXTERNAL_DEBIT, rounds up to nearest configured unit and sweeps difference to designated SAVINGS bucket |

### 26.5 SweepExecution

```
SweepExecution {                       // Operational; immutable
  execution_id:         UUID
  rule_id:              UUID           // FK → SweepRuleDefinition (bi-temporal; version at execution)
  rule_vt_from:         DateTime       // Identifies which version of the rule was in force
  account_id:           UUID
  source_bucket_id:     UUID
  target_bucket_id:     UUID
  trigger_type:         SweepTrigger
  trigger_context:      JSON?          // e.g. balance at trigger, DD amount upcoming
  policy_id:            UUID?          // If POLICY_BASED
  policy_rationale:     String?        // Human-readable explanation of policy decision
  sweep_amount:         Decimal
  source_currency:      ISO-4217
  target_currency:      ISO-4217
  fx_conversion_id:     UUID?          // FK → FXConversionRequest if cross-currency
  debit_entry_id:       UUID           // FK → LedgerEntry
  credit_entry_id:      UUID           // FK → LedgerEntry
  executed_at:          DateTime
  business_day:         Date
  status:               SweepExecutionStatus  // COMPLETED | FAILED | PARTIAL | SKIPPED
  skip_reason:          String?        // If SKIPPED (e.g. below min_single_sweep)
  failure_reason:       String?
  st_from:              DateTime
}
```

### 26.6 Sweep Rule History and Explainability

Because `SweepRuleDefinition` is bi-temporal, the exact rule that was in force on any given business day is always queryable. Combined with the immutable `SweepExecution` record (which captures `rule_vt_from` and `policy_rationale`), the system can fully explain, for any historical sweep:

- What rule or policy authorised the sweep.
- What version of that rule was active at the time.
- What the policy algorithm decided and why (via `policy_rationale`).
- The FX rate applied (via `fx_conversion_id`).
- The exact ledger entries produced.

This supports regulatory explainability obligations (e.g. FCA BCOBS, consumer duty) and customer dispute resolution.

---

## 27. Transaction Authorisation Model

### 27.1 Principal Hierarchy

| Principal Type | Permitted Origin Types |
|---|---|
| `OWNER` (authenticated identity) | All origin types |
| `DELEGATED_TPP` | `EXTERNAL_DEBIT`, `STANDING_ORDER` (Default Bucket only) |
| `SYSTEM` | `FEE_DEBIT`, `INTEREST_CREDIT`, `INTEREST_DEBIT`, `SWEEP_EXECUTION`, `STANDING_ORDER`, `DIRECT_DEBIT` |
| `OPERATOR` | `ADJUSTMENT`, `CORRECTION` (dual authorisation required) |

### 27.2 Inter-Bucket Transfer Restriction

```
if origin_type == OWNER_TRANSFER or BUCKET_CLOSURE_SWEEP:
  assert authenticated_principal.identity_id IN current_owners(account)
  assert account.usability_level IN (FULL_ACCESS, LIMITED_ACCESS)
  assert auth_level >= AUTH_LEVEL_STANDARD
  if bucket.rule_set.requires_owner_auth:
    assert auth_level >= AUTH_LEVEL_MFA
```

`current_owners(account)` returns the set of `identity_id` values from `AccountOwner` records where `account_id = account.account_id AND st_to IS NULL`. For SOLE accounts this is always a set of one. For JOINT and MULTIPLE accounts, any current owner may initiate inter-bucket transfers.

Non-owner principals (including TPPs) attempting inter-bucket transfers are rejected with `AUTHORISATION_DENIED_OWNER_ONLY` and the attempt is logged as a security event.

### 27.3 Sweep Rule Authorisation

Sweep rules execute as `SYSTEM` principal. The authorisation is the owner's act of creating and activating the `SweepRuleDefinition`. Deactivating a sweep rule (closing the bi-temporal record with `vt_to = now`) immediately stops future executions.

---

## 28. Lifecycle Management

### 28.1 Account Opening

1. One or more `Identity` records created (or existing identities referenced) — one per intended owner.
2. Primary address set on each identity; `IdentityAddress` with `role = PRIMARY` created.
3. KYC initiated for each identity's primary jurisdiction.
4. `Account` core record created with `ownership_type` set to the requested type:
   - `SOLE` requires exactly 1 owner identity.
   - `JOINT` requires exactly 2 owner identities.
   - `MULTIPLE` requires ≥ 1 owner identities.
5. One `AccountOwner` record created per owner identity (`st_from = now`, `add_initiated_by_owner = ""` for initial opening, `added_by = principal_id`).
6. `AccountVersion` created with `status = PENDING`.
7. Account address assigned; if different jurisdiction from any owner's primary, KYC for account jurisdiction also initiated.
8. Default Bucket created: `BucketDefinition` (with `is_default = true`) and initial `BucketVersion`.
9. Initial `BucketBalance` record created with all balances = 0.
10. `EndOfDayConfig` assigned via `AccountVersion.eod_config_id`.
11. Account transitions to `ACTIVE` via `ActivateAccount`. For SOLE accounts this forces `FULL_ACCESS`; for JOINT and MULTIPLE accounts `RecomputeUsability` is called and usability reflects the current KYC state of all owners.

### 28.2 Adding a Non-Default Bucket

1. Owner submits `CreateBucketRequest` specifying `currency`, `bucket_name`, `type_traits[]`, and optionally `rule_set_id`.
2. System validates: trait compatibility (Section 14.3), `product.max_buckets` limit, account usability ≥ `LIMITED_ACCESS`, mandatory rule set fields present for specified traits.
3. `BucketDefinition` created; `BucketVersion` created; `BucketBalance` initialised at zero.
4. `BucketCreated` event emitted.

### 28.3 Modifying Bucket Configuration

Changes to bucket name, rule set, interest structure, or fee schedule are made by creating a new `BucketVersion` with updated references. The prior version's `vt_to` is closed. All changes require owner authentication and emit a `BucketConfigurationChanged` event.

### 28.4 Identity Reference Data Changes

See Section 5 for name changes, address additions, and primary address promotion. All changes emit domain events and are evaluated by the KYC Trigger Engine.

### 28.5 Account Closure

#### CloseAccountRequest

```
CloseAccountRequest {
  account_id:               UUID
  initiated_by_owner_id:    UUID      // Must be a current owner
  principal_id:             UUID      // Executing actor
  correlation_id:           UUID
  close_reason:             String
  residual_funds_account_id: UUID     // External account to receive remaining funds; recorded
                                      // for audit and downstream fund movement instructions
  closure_payment_instruction: ClosurePaymentInstruction?  // Optional: direct payment details
}
```

**Who may close:**
- `SOLE` — the sole owner.
- `JOINT` — either current owner.
- `MULTIPLE` — any current owner.

`initiated_by_owner_id` must be a current `AccountOwner` (i.e. present with `st_to IS NULL`).

#### Closure Process

```
1. Validate: initiated_by_owner_id is a current owner.

2. Validate: all non-default buckets have status = CLOSED or PENDING_CLOSURE.
   If not: initiate closure for each active non-default bucket (Section 18).
   Each closure sweeps residual balance to Default Bucket (via FX if needed).

3. Once all non-default buckets are CLOSED:
   Default Bucket holds the total residual balance.

4. Atomic transaction:
   a. Close all AccountOwner records for this account:
        AccountOwner.st_to = now,
        remove_initiated_by_owner = initiated_by_owner_id,
        removed_by = principal_id,
        remove_reason = "Account closed: " + close_reason
   b. Insert new AccountVersion:
        account_status = CLOSED,
        closed_at = now,
        residual_funds_account_id = request.residual_funds_account_id
   c. Close the prior AccountVersion (vt_to = now).
   d. All active SweepRuleDefinitions deactivated.
   e. All active StandingOrder and DirectDebitMandate records closed.

5. If closure_payment_instruction provided:
   If Default Bucket currency ≠ counterparty currency:
     FXConversionRequest created; FX quote obtained if process requires it.
   Outbound payment instruction submitted to payment scheme.
   LedgerEntry: DEBIT Default Bucket, origin_type = EXTERNAL_DEBIT, narrative = "Account closure"
   On payment confirmation:
     Default Bucket balance = 0.
     BucketVersion updated: bucket_status = CLOSED.

   Note: residual_funds_account_id is always recorded regardless of whether a
   closure_payment_instruction is supplied. Actual fund movement is the
   caller's responsibility; the field provides the audit reference.

6. AccountClosed event emitted.

7. Records retained for statutory period (minimum 7 years UK AML).
```

### 28.6 Dormancy

- Triggered after `product.dormancy_threshold_days` with no customer-initiated transactions.
- New `AccountVersion` with `status = DORMANT` created.
- Inbound credits continue; outbound debits blocked.
- KYC Trigger Engine evaluates dormancy entry.
- On reactivation, `AccountUsabilityState` re-evaluated; KYC expired during dormancy requires remediation before `FULL_ACCESS` is restored.

---

## 29. Audit, Compliance and Reporting

### 29.1 Audit Coverage

Every entity in the system produces an auditable trail through one of the following mechanisms:

| Data Category | Audit Mechanism |
|---|---|
| Reference data (identity, bucket, account config) | Bi-temporal versioning; every change creates a new version |
| Operational data (ledger, balances, KYC checks) | Immutable append-only records; corrections via new records |
| FX conversions | Dedicated `FXConversionRequest` store; lifecycle events recorded |
| Sweep rules | `SweepRuleDefinition` bi-temporal + `SweepExecution` immutable |
| EoD processing | `DailyBalanceSnapshot` immutable per bucket per day |
| KYC reviews | `KYCRecord` + `KYCCheck` + `KYCDocument` immutable |
| Trigger engine evaluations | `KYCTriggerEvent` immutable |

### 29.2 Domain Event Stream

The system emits domain events for all significant state changes. All events carry: `event_id`, `event_type`, `source_entity_id`, `occurred_at`, `recorded_at`, `principal_id`, `correlation_id`.

**Identity events:** `IdentityCreated`, `IdentityLegalNameChanged`, `IdentityPrimaryAddressChanged`, `IdentitySecondaryAddressAdded`, `IdentitySecondaryAddressRemoved`, `IdentityRiskClassificationChanged`, `TaxIdentifierAdded`, `TaxIdentifierRemoved`

**KYC events:** `KYCReviewRequired`, `KYCReviewInitiated`, `KYCReviewCompleted`, `KYCDocumentSubmitted`, `KYCDocumentExpired`, `KYCJurisdictionRuleSetPublished`, `KYCTriggerRuleSetPublished`, `KYCTriggerFired`

**Account events:** `AccountCreated`, `AccountStatusChanged`, `AccountUsabilityChanged`, `AccountAddressChanged`, `AccountOwnerAdded`, `AccountOwnerRemoved`, `AccountClosed`

**Bucket events:** `BucketCreated`, `BucketConfigurationChanged`, `BucketClosureInitiated`, `BucketClosed`, `BucketStatusChanged`

**Transaction events:** `LedgerEntryPosted`, `TransactionSettled`, `TransactionReversed`, `TransactionFailed`

**FX events:** `FXConversionRequested`, `FXRateObtained`, `FXQuotePresented`, `FXQuoteAccepted`, `FXQuoteRejected`, `FXQuoteExpired`, `FXConversionExecuted`, `FXConversionFailed`

**Financial events:** `OverdraftEntered`, `UnauthorisedOverdraftEntered`, `OverdraftCleared`, `FeeCharged`, `InterestAccrued`, `InterestPaid`, `DirectDebitReturned`, `UnpaidDirectDebit`

**Sweep events:** `SweepRuleCreated`, `SweepRuleModified`, `SweepRuleDeactivated`, `SweepExecuted`, `SweepFailed`, `SweepSkipped`

**EoD events:** `EoDProcessingStarted`, `EoDProcessingCompleted`, `DailyBalanceSnapshotProduced`, `EoDCorrectionProduced`

### 29.3 Regulatory Reporting

- **FCA Product Sales Data**: Reportable from `BucketVersion` fee schedules and interest structures.
- **CASS / Client Money**: `ESCROW` trait buckets flagged.
- **CRS / FATCA**: All active `TaxIdentifier` records support multi-country automatic information exchange.
- **UK Open Banking**: Account and transaction data exposable via OBIE API on consent; balance = Default Bucket + FX-converted non-default buckets (mid-market rate).
- **AML Transaction Monitoring**: `ONGOING_MONITORING` KYC requirement links to transaction monitoring; alerts feed back as Trigger Engine event sources.
- **Interest and fee auditability**: `DailyBalanceSnapshot` + `InterestStructure` version + `EndOfDayConfig` version provides a fully reproducible calculation for any historical day.

---

## 30. Data Model Summary

```
//── REFERENCE DATA ─────────────────────────────────────────────────────────//

KYCJurisdictionRuleSet (versioned per jurisdiction_code + identity_type)
  └── KYCRequirement[]
  └── VerificationLevel[] → OperationPermission[]

KYCTriggerRuleSet (single active version; global)
  └── KYCTriggerRule[] → TriggerCondition[]

SweepPolicy (versioned; institution-defined)

EndOfDayConfig (bi-temporal)

FXRateRecord (immutable)

Address (bi-temporal)

Identity (immutable core)
  ├── IdentityVersion[] (bi-temporal; mutable attributes)
  ├── IdentityRiskVersion[] (bi-temporal)
  ├── TaxIdentifier[] (bi-temporal)
  └── IdentityAddress[] (bi-temporal; links to Address)

Account (immutable core; ownership_type fixed at creation)
  ├── AccountOwner[] (system-time versioned; current and historical owners)
  ├── AccountVersion[] (bi-temporal; status, address, product, EoD config)
  ├── ExternalIdentifier[] (bi-temporal)
  ├── StandingOrder[] (bi-temporal)
  ├── DirectDebitMandate[] (bi-temporal)
  └── SweepRuleDefinition[] (bi-temporal)
        └── [references SweepPolicy if POLICY_BASED]

BucketDefinition (immutable core; one Default per Account)
  └── BucketVersion[] (bi-temporal; name, status, traits, rule refs)
        ├── BucketRuleSet (immutable; referenced by version)
        ├── InterestStructure (immutable; referenced by version)
        ├── FeeSchedule (immutable; referenced by version)
        │     └── FeeRule[]
        └── OverdraftConfig (immutable; referenced by version)

//── OPERATIONAL DATA ───────────────────────────────────────────────────────//

KYCTriggerEvent (immutable; emitted by Trigger Engine)
KYCRecord (immutable once completed)
  ├── KYCCheck[] (immutable)
  └── KYCDocument[] (immutable)

AccountOwner (system-time versioned; one record per owner tenure)
AccountUsabilityState (derived; system-time versioned; worst-case across all current owners for JOINT/MULTIPLE)

BucketBalance (system-time versioned; never in-place updated)
DailyBalanceSnapshot (immutable; one per bucket per business day)

Transaction (immutable)
LedgerEntry (immutable; append-only)
FXConversionRequest (lifecycle record; append-only state transitions)
SweepExecution (immutable)
```

**Key cardinality rules:**
- One `Account` → one or more `AccountOwner` records with `st_to IS NULL` (SOLE: exactly 1; JOINT: exactly 2; MULTIPLE: ≥ 1)
- One `Account` → exactly one `BucketDefinition` where `is_default = true` (immutable)
- One `Identity` → exactly one active `IdentityAddress` with `role = PRIMARY`
- One `Identity` → zero or more active `IdentityAddress` with `role = SECONDARY`
- One `Identity` → zero or more `KYCRecord` entries (one per jurisdiction per review event)
- One `BucketDefinition` → one active `BucketVersion` (current configuration)
- One `BucketDefinition` → one active `BucketBalance` (current balance)
- One `BucketDefinition` → one `DailyBalanceSnapshot` per business day
- One `LedgerEntry` → zero or one `FXConversionRequest` (referenced, not embedded)
- One `SweepExecution` → zero or one `FXConversionRequest`
- Exactly one `KYCJurisdictionRuleSet` active per `jurisdiction_code` + `identity_type`
- Exactly one `KYCTriggerRuleSet` active at any time

---

## 31. Error and Exception Handling

| Error Code | Trigger | Recommended Action |
|---|---|---|
| `INSUFFICIENT_FUNDS` | Available balance below transaction amount | Decline; notify |
| `INSUFFICIENT_FUNDS_SAVINGS` | SAVINGS `min_balance` would be breached | Decline; no overdraft |
| `BUCKET_FIXED_TERM_ACTIVE` | Debit before maturity; no partial withdrawal configured | Decline; offer break |
| `PARTIAL_WITHDRAWAL_LIMIT_EXCEEDED` | Partial withdrawal count or percentage exceeded | Decline |
| `INVESTMENT_WINDOW_CLOSED` | Credit outside `investment_window_open`/`close` | Decline |
| `WITHDRAWAL_NOTICE_REQUIRED` | NOTICE_PERIOD debit without lodged notice | Decline; offer instant access |
| `DAILY_LIMIT_EXCEEDED` | Rolling 24h limit breached | Decline |
| `MONTHLY_LIMIT_EXCEEDED` | Rolling monthly limit breached | Decline |
| `ORIGIN_NOT_PERMITTED` | Origin type not in allowed set | Decline |
| `AUTH_REQUIRED` | MFA required; not authenticated at required level | Challenge |
| `AUTHORISATION_DENIED_OWNER_ONLY` | Inter-bucket transfer by non-owner | Decline; log security event |
| `INCOMPATIBLE_BUCKET_TRAITS` | Requested trait combination not permitted | Reject creation |
| `DEFAULT_BUCKET_CHANGE_NOT_PERMITTED` | Attempt to change or close Default Bucket individually | Reject; explain immutability |
| `DEFAULT_BUCKET_CURRENCY_IMMUTABLE` | Attempt to change bucket currency | Reject |
| `FX_QUOTE_EXPIRED` | Quote accepted past `rate_valid_to` | Decline; offer re-quote |
| `FX_RATE_UNAVAILABLE` | Provider unreachable | Defer; retry; alert ops |
| `ACCOUNT_NOT_ACTIVE` | Transaction on non-ACTIVE account | Decline |
| `BUCKET_NOT_ACTIVE` | Transaction on FROZEN/CLOSED/PENDING_CLOSURE bucket | Decline |
| `KYC_IDENTITY_JURISDICTION_FAILED` | Identity primary jurisdiction KYC not passed | Decline; initiate review |
| `KYC_ACCOUNT_JURISDICTION_FAILED` | Account jurisdiction KYC not passed | Decline; initiate review |
| `KYC_REVIEW_IMMEDIATE_PENDING` | IMMEDIATE urgency review unresolved | Block debits |
| `IDENTITY_SANCTIONED` | Risk classification = SANCTIONED | Block all; notify compliance |
| `ACCOUNT_USABILITY_INSUFFICIENT` | Operation exceeds current usability level | Decline; inform |
| `PRIMARY_PROMOTION_REQUIRES_PRIOR_KYC` | Address not yet secondary, or no KYC initiated | Reject; prompt secondary addition |
| `CLOSURE_EXTERNAL_DESTINATION_REQUIRED` | Account closure attempted without payment instruction | Reject |
| `PENDING_TRANSACTIONS_EXIST` | Bucket closure with unconfirmed transactions | Reject; await settlement |
| `SWEEP_BELOW_MINIMUM` | Sweep amount below `min_single_sweep` | Skip (logged as `SKIPPED`) |
| `MAX_BUCKETS_REACHED` | `product.max_buckets` exceeded | Reject creation |
| `BALANCE_NOT_ZERO_ON_CLOSE` | Bucket closure with non-zero balance (internal guard) | Should not occur; alert |
| `OWNERSHIP_CHANGE_NOT_PERMITTED` | `ChangeOwners` attempted on a SOLE or JOINT account | Reject; explain immutability |
| `INITIATOR_NOT_AN_OWNER` | `initiated_by_owner_id` is not a current owner | Reject |
| `INITIATOR_IN_ADD_LIST` | `initiated_by_owner_id` appears in `add_identity_ids` | Reject |
| `IDENTITY_IN_BOTH_LISTS` | Same identity in both `add_identity_ids` and `remove_identity_ids` | Reject |
| `NOT_AN_OWNER` | Identity in `remove_identity_ids` is not a current owner | Reject |
| `ALREADY_AN_OWNER` | Identity in `add_identity_ids` is already a current owner | Reject |
| `WOULD_REMOVE_ALL_OWNERS` | Removal would leave zero owners | Reject; requires simultaneous add |
| `WRONG_OWNER_COUNT_FOR_TYPE` | Owner list provided at opening violates SOLE/JOINT cardinality | Reject account opening |

---

## 32. Glossary

| Term | Definition |
|---|---|
| **Account** | The externally-visible banking account; immutable core record with `ownership_type` |
| **AccountOwner** | System-time versioned record of one owner's tenure on an account; holds full add/remove audit trail |
| **Account Primary Jurisdiction** | The jurisdiction derived from `Account.address_id` |
| **AccountUsabilityState** | Operational record of the account's current operational capability level; for JOINT/MULTIPLE accounts reflects worst-case across all current owners |
| **AccountVersion** | Bi-temporal record of mutable account configuration |
| **AER** | Annual Equivalent Rate |
| **Bi-temporal** | Data model maintaining both valid time and system time for all mutable records |
| **BucketBalance** | Operational record of a bucket's current balances; system-time versioned |
| **BucketDefinition** | Immutable core record of a bucket (currency, account, default flag) |
| **BucketRuleSet** | Immutable reference record of operational rules for a bucket |
| **BucketTypeTrait** | A composable flag defining one aspect of bucket behaviour |
| **BucketVersion** | Bi-temporal record of mutable bucket configuration (name, status, traits, rule refs) |
| **CoP** | Confirmation of Payee — UK scheme to verify payee identity |
| **DailyBalanceSnapshot** | Immutable operational record of a bucket's closing balance for a business day |
| **Default Bucket** | The permanently designated bucket for all external payment routing; immutable |
| **Direct Debit** | A pull payment initiated by a payee under a signed mandate |
| **EDD** | Enhanced Due Diligence |
| **End-of-Day (EoD) Cut-Off** | The time that defines the end of a business day for a given account |
| **EndOfDayConfig** | Bi-temporal reference record defining the EoD cut-off time and calendar for an account |
| **FCA** | Financial Conduct Authority — UK financial services regulator |
| **FX** | Foreign Exchange |
| **FXConversionRequest** | Operational record of a single FX conversion lifecycle, stored independently of ledger entries |
| **FXRateRecord** | Immutable reference record of a published FX rate |
| **Identity** | The legal person or entity that owns an account; immutable core record |
| **IdentityAddress** | Bi-temporal link between an identity and an address |
| **IdentityRiskVersion** | Bi-temporal record of identity risk classification at a point in time |
| **IdentityVersion** | Bi-temporal record of mutable identity attributes (name, contact details) |
| **Identity Primary Jurisdiction** | The jurisdiction derived from the identity's primary address |
| **Jurisdiction Code** | Structured string (`{ISO-3166-1}[:{ISO-3166-2}]`) identifying a regulatory jurisdiction |
| **KYC** | Know Your Customer |
| **KYCJurisdictionRuleSet** | Versioned rules defining requirements for an identity in a given jurisdiction |
| **KYCRecord** | Immutable operational record of a single KYC review event |
| **KYCTriggerEvent** | Immutable record of a trigger engine evaluation result |
| **KYCTriggerRuleSet** | Versioned externalised rules defining when a KYC review must be initiated |
| **LedgerEntry** | Immutable operational record of a single debit or credit to a bucket |
| **MBA** | Multi-Bucket Account |
| **MULTIPLE account** | An account with `ownership_type = MULTIPLE`: N ≥ 1 mutable owners; any current owner may initiate changes or close the account |
| **JOINT account** | An account with `ownership_type = JOINT`: exactly 2 owners; owner set is fixed; either owner may close |
| **Operational Data** | Data describing what the system has done and its current derived state (balances, history) |
| **OBIE** | Open Banking Implementation Entity |
| **Overdraft** | A negative balance in a bucket |
| **PEP** | Politically Exposed Person |
| **Reference Data** | Data describing configuration, rules, and identity — the shape of the system |
| **RecomputeUsability** | Service operation that re-derives `AccountUsabilityState` from the current KYC status of all active owners; called after account activation, ownership changes, and KYC review completion |
| **ResidualFundsAccountID** | External account reference stored on the closed `AccountVersion`, recording where remaining funds should be directed; actual fund movement is the caller's responsibility |
| **SDD** | Simplified Due Diligence |
| **SweepExecution** | Immutable operational record of a single sweep transaction |
| **SweepPolicy** | Institution-defined policy algorithm for automated fund management |
| **SweepRuleDefinition** | Bi-temporal reference record of an owner-configured or policy-based sweep rule |
| **SOLE account** | An account with `ownership_type = SOLE`: exactly 1 owner; owner set is fixed; only that owner may close |
| **System Time** | The time dimension recording when the system stored a fact |
| **Valid Time** | The time dimension recording when a fact was true in the real world |
| **Verification Level** | A named tier of KYC completeness granting specific operational permissions |

---

*End of Specification*

---
**Document Control**

| Field | Value |
|---|---|
| Author | Core Banking Architecture |
| Review Cycle | Annually or on material regulatory change |
| Next Review | 2027-Q1 |
| Classification | Internal — Confidential |
| Related Documents | Open Banking API Spec, FX Rate Management Policy, KYC/AML Policy, Fee Schedule Registry, KYC Trigger Rule Engine Operations Guide, EoD Processing Operations Manual, Sweep Policy Algorithm Specifications |