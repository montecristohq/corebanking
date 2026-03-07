# Core Banking Account Specification
## Multi-Bucket Account Model with Multi-Jurisdiction KYC

**Version:** 1.1.0  
**Status:** Draft  
**Domain:** Core Banking — Account Management  
**Jurisdiction Reference:** UK Open Banking / FCA Framework (adaptable to other jurisdictions)  
**Supersedes:** v1.0.0

---

## Change Log

| Version | Date | Summary |
|---|---|---|
| 1.0.0 | 2026-03 | Initial specification |
| 1.1.0 | 2026-03 | Extended Identity model with multi-address/multi-jurisdiction support; generalised KYC history; KYC trigger rule engine; account usability conditions updated |

---

## Table of Contents

1. [Overview](#1-overview)
2. [Address and Jurisdiction Model](#2-address-and-jurisdiction-model)
3. [Identity Model](#3-identity-model)
4. [KYC Jurisdiction Rules](#4-kyc-jurisdiction-rules)
5. [KYC History and Status](#5-kyc-history-and-status)
6. [KYC Review Trigger Engine](#6-kyc-review-trigger-engine)
7. [Account Model](#7-account-model)
8. [Account Usability Conditions](#8-account-usability-conditions)
9. [External Account Identification](#9-external-account-identification)
10. [Bucket Model](#10-bucket-model)
11. [Default Bucket](#11-default-bucket)
12. [Bucket Types and Rules](#12-bucket-types-and-rules)
13. [Fee Structures](#13-fee-structures)
14. [Overdraft Features](#14-overdraft-features)
15. [Inter-Bucket Transfers and FX](#15-inter-bucket-transfers-and-fx)
16. [Standing Orders and Direct Debits](#16-standing-orders-and-direct-debits)
17. [Transaction Authorisation Model](#17-transaction-authorisation-model)
18. [Interest Structures](#18-interest-structures)
19. [Lifecycle Management](#19-lifecycle-management)
20. [Audit, Compliance and Reporting](#20-audit-compliance-and-reporting)
21. [Data Model Summary](#21-data-model-summary)
22. [Error and Exception Handling](#22-error-and-exception-handling)
23. [Glossary](#23-glossary)

---

## 1. Overview

This specification defines the **Multi-Bucket Account** (MBA) model for a core banking system. The model supports a single externally-identifiable account that internally comprises an **arbitrary number of sub-accounts** called **Buckets** (also known as Jars or Pots). Each bucket operates with its own currency, balance rules, interest structure, and fee schedule.

### 1.1 Design Principles

- **Single external identity**: The account presents one external identity to the payments network (e.g. sort code + account number + account name in the UK), regardless of internal structure.
- **Bucket isolation**: Each bucket maintains its own ledger, currency, and operational rules independently.
- **Default Bucket primacy**: All inbound and outbound payments route through a designated Default Bucket, which defines the account's primary currency.
- **Owner-exclusive internal transfers**: Only the identity owning the account may initiate inter-bucket transfers.
- **FX-aware**: Cross-currency bucket transfers are mediated by a configurable FX process.
- **Rule-driven**: All balance constraints, interest accruals, fees, and overdraft conditions are governed by declarative rules attached to each bucket.
- **Multi-jurisdiction KYC**: An identity may have obligations across multiple jurisdictions. KYC requirements, history, and status are tracked per jurisdiction. Account usability depends on satisfying KYC obligations in the identity's primary jurisdiction and the account's associated jurisdiction as a minimum.
- **Externalised KYC trigger rules**: The conditions that initiate a KYC review are held in a separate, independently versioned rule engine. They are not embedded in the identity or account records and may change at any time without requiring structural changes to those records.

---

## 2. Address and Jurisdiction Model

### 2.1 Purpose

An **Address** record serves two functions:

1. It is a physical or registered location for an identity or account.
2. It is the mechanism by which a **jurisdiction** is assigned to an identity or account, which in turn determines which KYC rule set applies.

Addresses are shared infrastructure — an address record may be referenced by an identity (as primary or secondary) and by one or more accounts.

### 2.2 Address Record

```
Address {
  address_id:           UUID                  // Immutable internal identifier
  address_type:         AddressType           // See 2.3
  line_1:               String
  line_2:               String?
  line_3:               String?
  city:                 String
  region:               String?               // State, county, province
  postal_code:          String?
  country:              ISO-3166-1 Alpha-2    // Defines the jurisdiction
  jurisdiction_code:    String                // Derived from country; see 2.4
  is_verified:          Boolean               // Address verification performed
  verified_at:          DateTime?
  verified_by:          String?               // Method or service used for verification
  effective_from:       Date                  // When the identity began using this address
  effective_to:         Date?                 // null = currently active
  created_at:           DateTime
  updated_at:           DateTime
}
```

### 2.3 Address Types

| AddressType | Description |
|---|---|
| `RESIDENTIAL` | Home address of a natural person |
| `REGISTERED_OFFICE` | Statutory registered address of a legal entity |
| `TRADING` | Operating address, which may differ from registered office |
| `CORRESPONDENCE` | Preferred mailing address; does not define jurisdiction |
| `ACCOUNT` | Address associated with a specific account (see Section 7) |
| `PREVIOUS` | Historical address retained for audit |

> **Note:** Only `RESIDENTIAL`, `REGISTERED_OFFICE`, and `TRADING` address types are eligible to define a jurisdiction. `CORRESPONDENCE` addresses are for communication routing only and carry no jurisdictional weight.

### 2.4 Jurisdiction Code

The `jurisdiction_code` is a structured string derived from the address `country` and optionally a sub-national region, enabling fine-grained rule matching where jurisdictions differ within a country (e.g. devolved financial regulations, US state law).

Format: `{ISO-3166-1 Alpha-2}[:{ISO-3166-2 sub-region}]`

Examples:
- `GB` — United Kingdom (default, England & Wales law)
- `GB:SCT` — Scotland (distinct legal system)
- `US:NY` — New York State
- `US:CA` — California
- `DE` — Germany
- `SG` — Singapore

The `jurisdiction_code` is the key used to look up applicable `KYCJurisdictionRuleSet` records (Section 4).

### 2.5 Address Verification

Address verification is a prerequisite for a jurisdiction to be considered **active** for KYC purposes. Verification methods are recorded but not mandated by this spec — the applicable `KYCJurisdictionRuleSet` determines whether verification is required and which methods are acceptable.

---

## 3. Identity Model

### 3.1 Identity Types

An account is owned by exactly one **Identity**. An identity may be one of:

| Identity Type | Description |
|---|---|
| `NATURAL_PERSON` | An individual human being |
| `LEGAL_ENTITY` | A company, partnership, trust, charity, or other incorporated body |
| `SOLE_TRADER` | A natural person acting in a business capacity (hybrid identity) |

### 3.2 Identity Attributes

The identity record is rationalised from v1.0.0. The previously embedded `jurisdiction`, `kyc_status`, and `kyc_verified_at` fields are removed. Jurisdiction is now derived from the primary address; KYC status is derived from `KYCRecord` aggregation (Section 5).

```
Identity {
  identity_id:              UUID                // Immutable internal identifier
  identity_type:            IdentityType        // NATURAL_PERSON | LEGAL_ENTITY | SOLE_TRADER
  legal_name:               String              // Full registered/legal name
  display_name:             String?             // Optional trading or preferred name
  tax_identifiers:          TaxIdentifier[]     // One per jurisdiction; see 3.3
  primary_address_id:       UUID                // FK → Address.address_id; see 3.4
  contact_details:          ContactDetails
  risk_classification:      RiskClassification  // LOW | MEDIUM | HIGH | PEP | SANCTIONED
  risk_reviewed_at:         DateTime?
  created_at:               DateTime
  updated_at:               DateTime
}
```

### 3.3 Tax Identifiers

An identity may have tax obligations in multiple jurisdictions. Tax identifiers are held as a collection rather than a single field.

```
TaxIdentifier {
  tax_id:               UUID
  identity_id:          UUID
  jurisdiction_code:    String                  // e.g. "GB", "US:CA"
  identifier_type:      TaxIdentifierType       // NI_NUMBER | UTR | COMPANY_REG | EIN | LEI | VAT | OTHER
  identifier_value:     String
  is_primary:           Boolean                 // Primary tax jurisdiction
  effective_from:       Date
  effective_to:         Date?
}
```

### 3.4 Primary Address and Jurisdiction

The `primary_address_id` on an identity identifies the **primary address**, which must be of type `RESIDENTIAL` (for natural persons) or `REGISTERED_OFFICE` (for legal entities). This address:

- Defines the **identity primary jurisdiction** (`Address.jurisdiction_code`).
- Determines which `KYCJurisdictionRuleSet` is the baseline KYC obligation for this identity.
- Is used as the default jurisdiction for regulatory reporting obligations (e.g. CRS, FATCA tax residency).

Changing the primary address (e.g. change of country of residence) is a significant event that MUST:
1. Create a new `Address` record with the new details.
2. Set `effective_to` on the previous primary address link record.
3. Update `Identity.primary_address_id`.
4. Emit an `IdentityPrimaryAddressChanged` event.
5. Allow the KYC Trigger Engine to evaluate whether a KYC review is required in the new jurisdiction (Section 6).

### 3.5 Secondary Addresses

An identity may have any number of secondary addresses, linked via `IdentityAddress` records. Each secondary address with an eligible address type carries its own jurisdiction and therefore implies an additional `KYCJurisdictionRuleSet` obligation.

```
IdentityAddress {
  link_id:                UUID
  identity_id:            UUID                  // FK → Identity.identity_id
  address_id:             UUID                  // FK → Address.address_id
  role:                   AddressRole           // PRIMARY | SECONDARY
  address_type:           AddressType           // See 2.3
  is_jurisdiction_active: Boolean               // Whether this address creates a KYC obligation
  notes:                  String?
  created_at:             DateTime
  updated_at:             DateTime
}
```

**Rules:**
- Exactly one `IdentityAddress` record per identity MUST have `role = PRIMARY`.
- Zero or more records may have `role = SECONDARY`.
- `CORRESPONDENCE` type addresses MUST have `is_jurisdiction_active = false`.
- For all other eligible address types, `is_jurisdiction_active` defaults to `true` and creates an active KYC jurisdiction obligation.
- An identity's **set of active jurisdictions** is the union of all `jurisdiction_code` values across `IdentityAddress` records where `is_jurisdiction_active = true` and `address.effective_to IS NULL`.

---

## 4. KYC Jurisdiction Rules

### 4.1 Purpose and Separation of Concerns

KYC rule sets are **entirely external to the identity and account records**. They are versioned independently and may be updated by compliance teams, in response to regulatory change, or from new risk intelligence — without any structural change to identity or account data.

The `KYCJurisdictionRuleSet` describes **what must be collected and verified** for an identity in a given jurisdiction. The `KYCTriggerRuleSet` (Section 6) describes **when a review must occur**.

### 4.2 KYCJurisdictionRuleSet

```
KYCJurisdictionRuleSet {
  rule_set_id:              UUID
  jurisdiction_code:        String                  // Matches Address.jurisdiction_code
  identity_type:            IdentityType?           // null = applies to all identity types
  version:                  String                  // Semantic version, e.g. "3.2.1"
  effective_from:           DateTime
  effective_to:             DateTime?               // null = currently active
  requirements:             KYCRequirement[]        // See 4.3
  verification_levels:      VerificationLevel[]     // See 4.4
  review_period_months:     Integer                 // Periodic review interval
  enhanced_due_diligence:   EDDConfig               // See 4.5
  simplified_due_diligence: SDDConfig?              // See 4.6
  description:              String
  regulatory_basis:         String                  // e.g. "UK MLR 2017 as amended"
  created_by:               String
  created_at:               DateTime
}
```

Exactly one `KYCJurisdictionRuleSet` with `effective_to = null` may exist per `jurisdiction_code` + `identity_type` combination at any time. Historical versions are retained immutably for audit.

### 4.3 KYC Requirements

Each requirement specifies a document or check that must be satisfied.

```
KYCRequirement {
  requirement_id:         UUID
  requirement_type:       RequirementType           // See below
  is_mandatory:           Boolean                   // If false, satisfies an alternative group
  alternative_group:      String?                   // Requirements sharing a group: one must pass
  accepted_documents:     DocumentType[]
  max_age_days:           Integer?                  // Document must be issued within N days
  requires_certification: Boolean
  digital_verification:   Boolean                   // eIDV / biometric check acceptable
  applies_to_risk:        RiskClassification[]      // Requirement only active at these risk levels
  description:            String
}
```

| RequirementType | Description |
|---|---|
| `PROOF_OF_IDENTITY` | Government-issued photo ID |
| `PROOF_OF_ADDRESS` | Document confirming physical address in jurisdiction |
| `PROOF_OF_TAX_RESIDENCY` | Tax identification document |
| `SOURCE_OF_FUNDS` | Documentation evidencing origin of account funds |
| `SOURCE_OF_WEALTH` | Broader wealth origin for high-risk or HNW customers |
| `COMPANY_REGISTRATION` | Certificate of incorporation (legal entities) |
| `BENEFICIAL_OWNERSHIP` | Declaration of ultimate beneficial owners ≥ 25% |
| `DIRECTORS_REGISTER` | List of current directors (legal entities) |
| `SANCTIONS_SCREENING` | Check against applicable sanctions lists |
| `PEP_SCREENING` | Politically Exposed Person screening |
| `ADVERSE_MEDIA` | Negative news/media screening |
| `CREDIT_REFERENCE` | Credit bureau check |
| `LIVENESS_CHECK` | Biometric liveness for digital onboarding |
| `ONGOING_MONITORING` | Recurring automated transaction monitoring |

### 4.4 Verification Levels

The rule set defines the verification levels an identity can achieve, and which account operations each level permits.

```
VerificationLevel {
  level_code:             String                    // e.g. "BASIC", "STANDARD", "ENHANCED"
  level_ordinal:          Integer                   // Relative rank; higher = more verified
  required_requirements:  String[]                  // Subset of KYCRequirement.requirement_id
  permitted_operations:   OperationPermission[]     // What this level unlocks
  description:            String
}

OperationPermission {
  operation:              OperationType             // ACCOUNT_OPEN | TRANSACT | FULL_ACCESS | etc.
  max_transaction_amount: Decimal?
  max_monthly_volume:     Decimal?
  currency:               ISO-4217?
}
```

### 4.5 Enhanced Due Diligence (EDD) Configuration

```
EDDConfig {
  triggers:                       RiskClassification[]  // e.g. [HIGH, PEP]
  additional_requirements:        String[]              // Additional KYCRequirement IDs
  review_period_months:           Integer               // More frequent (e.g. 6 months)
  senior_approval_required:       Boolean
  ongoing_monitoring_intensity:   MonitoringLevel       // STANDARD | ENHANCED | INTENSIVE
}
```

### 4.6 Simplified Due Diligence (SDD) Configuration

Some jurisdictions permit simplified checks for lower-risk customers or product types.

```
SDDConfig {
  eligibility_conditions: SDDCondition[]            // Must all be true to apply SDD
  waived_requirements:    String[]                  // KYCRequirement IDs that may be waived
  max_account_balance:    Decimal?
  max_monthly_volume:     Decimal?
  regulatory_basis:       String
}
```

---

## 5. KYC History and Status

### 5.1 Design

KYC is modelled as a **history of records**, one per jurisdiction per review event per identity. There is no single "KYC status" field on the identity. The effective KYC status is **derived** by querying the most recent `KYCRecord` for each active jurisdiction. This design provides:

- Independent progression through KYC across jurisdictions.
- Full audit trail of all checks, outcomes, documents, and decisions.
- Temporal queries (e.g. "what was the KYC status in GB on date X?").
- A clean separation between what the rules require and what has been achieved.

### 5.2 KYCRecord

```
KYCRecord {
  kyc_record_id:            UUID                  // Immutable
  identity_id:              UUID                  // FK → Identity.identity_id
  jurisdiction_code:        String                // Jurisdiction this record applies to
  rule_set_id:              UUID                  // FK → KYCJurisdictionRuleSet (version at review time)
  review_type:              KYCReviewType         // See 5.3
  trigger_event_id:         UUID?                 // FK → KYCTriggerEvent; if trigger-initiated
  initiated_at:             DateTime
  completed_at:             DateTime?
  outcome:                  KYCOutcome            // See 5.4
  outcome_reason:           String?
  verification_level:       String?               // VerificationLevel.level_code achieved
  checks_performed:         KYCCheck[]            // See 5.5
  documents_submitted:      KYCDocument[]         // See 5.6
  reviewer_id:              String?               // Operator ID or system identifier
  review_method:            ReviewMethod          // AUTOMATED | MANUAL | HYBRID
  next_review_due:          Date?                 // Derived from rule_set.review_period_months
  notes:                    String?
  created_at:               DateTime
  updated_at:               DateTime
}
```

### 5.3 KYC Review Types

| KYCReviewType | Description |
|---|---|
| `INITIAL` | First-time onboarding check for this jurisdiction |
| `PERIODIC` | Scheduled review per `review_period_months` |
| `TRIGGERED` | Initiated by a KYC Trigger Event (Section 6) |
| `REMEDIATION` | Follow-up after a previous FAILED or INCOMPLETE outcome |
| `VOLUNTARY` | Initiated by customer (e.g. upgrading verification level) |
| `REGULATORY_REQUEST` | Mandated by a specific regulatory instruction or court order |

### 5.4 KYC Outcomes

| KYCOutcome | Description |
|---|---|
| `PASS` | All required checks passed; verification level assigned |
| `PASS_WITH_CONDITIONS` | Passed with restrictions (e.g. lower transaction limits pending further docs) |
| `FAIL` | Checks failed; account usability may be affected |
| `INCONCLUSIVE` | Insufficient information; further action required |
| `IN_PROGRESS` | Review initiated but not yet completed |
| `EXPIRED` | Previous pass record has lapsed; review required |
| `WITHDRAWN` | Review withdrawn (e.g. customer exited the process) |

### 5.5 KYCCheck

An individual check within a KYC review.

```
KYCCheck {
  check_id:             UUID
  kyc_record_id:        UUID
  requirement_id:       UUID                      // FK → KYCRequirement
  check_type:           RequirementType
  provider:             String?                   // e.g. "Experian", "LexisNexis", "manual"
  provider_reference:   String?
  outcome:              CheckOutcome              // PASS | FAIL | REFER | NOT_PERFORMED
  outcome_detail:       String?
  performed_at:         DateTime?
  raw_response:         JSON?                     // Provider response; encrypted at rest
}
```

### 5.6 KYCDocument

```
KYCDocument {
  document_id:          UUID
  kyc_record_id:        UUID
  requirement_id:       UUID
  document_type:        DocumentType              // PASSPORT | DRIVING_LICENCE | UTILITY_BILL | etc.
  issuing_country:      ISO-3166-1 Alpha-2
  issue_date:           Date?
  expiry_date:          Date?
  is_certified:         Boolean
  storage_reference:    String                    // Reference to secure document store (not inline)
  submitted_at:         DateTime
  verified_at:          DateTime?
  verified_by:          String?
}
```

### 5.7 Derived KYC Status

The system exposes a computed view of an identity's KYC posture across all jurisdictions:

```
IdentityKYCView {
  identity_id:                  UUID
  jurisdictions: [
    {
      jurisdiction_code:        String
      address_role:             AddressRole           // PRIMARY | SECONDARY
      current_outcome:          KYCOutcome
      verification_level:       String?
      rule_set_version:         String
      last_review_completed:    DateTime?
      next_review_due:          Date?
      in_progress_review_id:    UUID?
      operational_permissions:  OperationPermission[]
    }
  ]
  overall_usability:            AccountUsability      // Derived per Section 8
}
```

---

## 6. KYC Review Trigger Engine

### 6.1 Design Principles

The KYC Review Trigger Engine is a **fully externalised, independently deployable rule service**. It is intentionally decoupled from the identity, account, and KYC history data stores. This means:

- Trigger rules can be added, modified, or retired at any time by compliance or risk teams without a software release affecting core banking records.
- The same engine evaluates events for all identity types and all jurisdictions.
- The engine is **event-driven**: it receives domain events from the core banking event stream and evaluates them against the active rule set.
- It emits `KYCReviewRequired` events back to the core banking system, which then creates a `KYCRecord` with `review_type = TRIGGERED`.
- The engine has **no write access** to identity, account, or KYC records. Its only output is `KYCTriggerEvent` records and domain events.

### 6.2 KYCTriggerRuleSet

```
KYCTriggerRuleSet {
  rule_set_id:          UUID
  version:              String
  effective_from:       DateTime
  effective_to:         DateTime?               // null = currently active
  rules:                KYCTriggerRule[]
  description:          String
  regulatory_basis:     String?
  created_by:           String
  created_at:           DateTime
}
```

Exactly one `KYCTriggerRuleSet` may have `effective_to = null` at any time. Historical versions are retained immutably.

### 6.3 KYCTriggerRule

```
KYCTriggerRule {
  rule_id:                  UUID
  rule_name:                String
  description:              String
  is_active:                Boolean
  event_types:              EventType[]           // Domain events this rule evaluates
  conditions:               TriggerCondition[]    // Evaluated per condition_logic
  condition_logic:          ConditionLogic        // AND | OR | CUSTOM_EXPRESSION
  custom_expression:        String?               // Boolean expression if CUSTOM_EXPRESSION
  scope:                    TriggerScope          // IDENTITY | ACCOUNT | BOTH
  jurisdictions:            String[]              // Jurisdiction codes this rule applies to; [] = all
  identity_types:           IdentityType[]        // [] = all identity types
  review_urgency:           ReviewUrgency         // IMMEDIATE | WITHIN_24H | WITHIN_7_DAYS | NEXT_PERIODIC
  review_types_to_initiate: KYCReviewType[]       // Usually [TRIGGERED]
  suppress_if_in_progress:  Boolean               // Don't re-trigger if review already IN_PROGRESS
  cooldown_days:            Integer?              // Min days between triggers from same rule
  priority:                 Integer               // Lower = higher priority; used for deduplication
}
```

### 6.4 Trigger Conditions

```
TriggerCondition {
  condition_id:     UUID
  field_path:       String                        // JSONPath into event payload or entity state
  operator:         ConditionOperator             // EQ | NEQ | GT | LT | GTE | LTE | IN | NOT_IN
                                                  // | CHANGED | CHANGED_TO | CHANGED_FROM
                                                  // | EXCEEDS_THRESHOLD | PATTERN_MATCH
  value:            String                        // Comparison value (serialised)
  value_type:       ValueType                     // STRING | NUMBER | DATE | BOOLEAN | ENUM | LIST
}
```

### 6.5 Event Types That May Trigger a KYC Review

The trigger engine subscribes to the full domain event stream. Any event type may be referenced in a rule. The following illustrate common trigger scenarios.

**Identity events:**

| Event | Common Trigger Scenario |
|---|---|
| `IdentityPrimaryAddressChanged` | Move to new jurisdiction — triggers INITIAL review for new jurisdiction |
| `IdentitySecondaryAddressAdded` | New jurisdiction exposure |
| `IdentitySecondaryAddressRemoved` | Jurisdiction no longer active; review may close |
| `IdentityRiskClassificationChanged` | Upgrade to HIGH/PEP/SANCTIONED — triggers EDD |
| `TaxIdentifierAdded` | New tax jurisdiction identified |
| `IdentityLegalNameChanged` | Possible identity change — re-verify |
| `KYCDocumentExpired` | Passport/ID document past expiry |
| `KYCRecordExpired` | Periodic review interval reached |

**Account events:**

| Event | Common Trigger Scenario |
|---|---|
| `AccountCreated` | Triggers INITIAL KYC for account jurisdiction if not already held |
| `AccountAddressChanged` | Account jurisdiction changes |
| `AccountStatusChanged` to ACTIVE | Final check before first activation |
| `LargeTransactionDetected` | Transaction exceeds threshold — risk-based trigger |
| `UnusualTransactionPatternDetected` | Anomaly detection output |
| `CounterpartyJurisdictionAlert` | Payment to/from high-risk jurisdiction |
| `AccountDormancyEntered` | Re-verification may be required on reactivation |

**External and regulatory events:**

| Event | Common Trigger Scenario |
|---|---|
| `SanctionsListUpdated` | Re-screen all identities against updated list |
| `PEPListUpdated` | Re-screen for PEP status |
| `RegulatoryDirectiveReceived` | Jurisdiction-specific mandated review |
| `AdverseMediaAlert` | Negative news matched to identity |

### 6.6 KYCTriggerEvent

When a rule fires, the engine creates a `KYCTriggerEvent` record and emits a `KYCReviewRequired` domain event.

```
KYCTriggerEvent {
  trigger_event_id:     UUID
  rule_id:              UUID                      // FK → KYCTriggerRule
  rule_set_version:     String
  source_event_id:      UUID                      // The domain event that caused evaluation
  source_event_type:    EventType
  identity_id:          UUID
  account_id:           UUID?                     // If account-scoped trigger
  jurisdiction_code:    String                    // Which jurisdiction's KYC is required
  review_urgency:       ReviewUrgency
  review_types:         KYCReviewType[]
  evaluation_timestamp: DateTime
  condition_outcomes:   ConditionOutcome[]        // Audit of which conditions passed or failed
  suppressed:           Boolean                   // True if cooldown/in-progress suppression applied
  suppression_reason:   String?
  emitted_at:           DateTime
}
```

### 6.7 Rule Evaluation Guarantees

- The trigger engine is **idempotent**: evaluating the same event twice produces at most one `KYCTriggerEvent` per rule (deduplication by `source_event_id` + `rule_id`).
- `suppress_if_in_progress = true` ensures that if a `KYCRecord` with `outcome = IN_PROGRESS` already exists for the identity/jurisdiction, a new trigger for the same jurisdiction is suppressed — recorded but not actioned.
- `cooldown_days` prevents repeated triggers from the same rule within a short window.
- All evaluations, including non-firing evaluations, are logged for audit purposes.

---

## 7. Account Model

### 7.1 Account Attributes

The account is now associated with an **address** rather than an implicit jurisdiction, making the account's jurisdictional obligations explicit and traceable.

```
Account {
  account_id:           UUID                      // Immutable internal identifier
  owner_identity_id:    UUID                      // FK → Identity.identity_id
  account_name:         String                    // Account name as presented externally
  account_status:       AccountStatus             // PENDING | ACTIVE | RESTRICTED | DORMANT | CLOSED
  primary_currency:     ISO-4217                  // Derived from Default Bucket currency
  default_bucket_id:    UUID                      // FK → Bucket.bucket_id
  address_id:           UUID                      // FK → Address.address_id; see 7.2
  external_ids:         ExternalIdentifier[]      // One or more external identity records
  product_code:         String                    // Identifies the account product/tier
  opened_at:            DateTime
  closed_at:            DateTime?
  created_at:           DateTime
  updated_at:           DateTime
}
```

### 7.2 Account Address

The `address_id` on an account identifies the **account address**, which:

- MUST be an address of type `ACCOUNT`, `RESIDENTIAL`, or `REGISTERED_OFFICE`.
- Defines the **account primary jurisdiction** (`Address.jurisdiction_code`).
- Determines which `KYCJurisdictionRuleSet` applies to this specific account relationship — i.e. the KYC obligations imposed by the jurisdiction in which the account is held.

> The account address and the identity primary address may differ. An identity resident in France (`FR`) may hold an account with an address in the United Kingdom (`GB`). Both jurisdictions impose KYC obligations and both must be satisfied for the account to be usable (see Section 8).

Changing the account address MUST:
1. Create a new `Address` record.
2. Update `Account.address_id`.
3. Emit an `AccountAddressChanged` event.
4. Allow the KYC Trigger Engine to evaluate whether new KYC obligations arise.

### 7.3 Account Status Transitions

```
PENDING     → ACTIVE       (All usability conditions met; see Section 8)
ACTIVE      → RESTRICTED   (KYC review triggered; regulatory hold; fraud flag)
ACTIVE      → DORMANT      (No transactions for configurable inactivity period)
DORMANT     → ACTIVE       (Customer-initiated activity; usability re-evaluated)
DORMANT     → RESTRICTED   (KYC expired during dormancy)
RESTRICTED  → ACTIVE       (Hold lifted; all usability conditions re-met)
RESTRICTED  → CLOSED       (Regulatory closure; KYC failure; sanctions)
ACTIVE      → CLOSED       (Customer request; all buckets at zero balance)
DORMANT     → CLOSED       (Dormancy escalation per regulatory rules)
```

---

## 8. Account Usability Conditions

### 8.1 Definition

An account is considered **usable** (eligible for `ACTIVE` status and full transactional operation) only when all of the following conditions are simultaneously met:

```
AccountUsability = (
  CONDITION_A: identity_primary_jurisdiction_kyc_passed
  AND
  CONDITION_B: account_primary_jurisdiction_kyc_passed
  AND
  CONDITION_C: no_blocking_kyc_review_in_progress
  AND
  CONDITION_D: identity_risk_classification_not_blocking
  AND
  CONDITION_E: all_required_review_urgency_met
)
```

### 8.2 Condition Definitions

**CONDITION_A — Identity Primary Jurisdiction KYC Passed**

The most recent `KYCRecord` for the identity, scoped to the `jurisdiction_code` of `Identity.primary_address_id`, must have:
- `outcome IN (PASS, PASS_WITH_CONDITIONS)`
- `next_review_due > today` (not expired)
- `verification_level` sufficient for the requested operation per the relevant `VerificationLevel.permitted_operations`

**CONDITION_B — Account Primary Jurisdiction KYC Passed**

The most recent `KYCRecord` for the identity, scoped to the `jurisdiction_code` of `Account.address_id`, must have:
- `outcome IN (PASS, PASS_WITH_CONDITIONS)`
- `next_review_due > today`
- `verification_level` sufficient for the requested operation

> If the identity primary jurisdiction and account primary jurisdiction share the same `jurisdiction_code`, a single `KYCRecord` satisfies both CONDITION_A and CONDITION_B.

**CONDITION_C — No Blocking Review In Progress**

No `KYCRecord` for the identity in any jurisdiction relevant to this account may have:
- `outcome = IN_PROGRESS`
- `review_urgency = IMMEDIATE`

Reviews with `review_urgency = WITHIN_24H` or lower do not block immediately but escalate to a block if unresolved within their urgency window.

**CONDITION_D — Risk Classification Not Blocking**

`Identity.risk_classification` must not be `SANCTIONED`. An identity classified as `SANCTIONED` immediately causes all associated accounts to move to `RESTRICTED` status pending compliance review.

**CONDITION_E — Urgency Obligations Met**

Any `KYCTriggerEvent` with `review_urgency = IMMEDIATE` or `WITHIN_24H` that has not yet resulted in a completed `KYCRecord` must be resolved within its urgency window, or the account transitions to `RESTRICTED`.

### 8.3 Graduated Operational Restrictions

Rather than a binary usable/not-usable model, the system supports graduated operational restrictions tied to `verification_level` and outstanding KYC obligations:

| Usability State | Conditions | Permitted Operations |
|---|---|---|
| `FULL_ACCESS` | All conditions met at STANDARD+ level | All account operations |
| `LIMITED_ACCESS` | CONDITION_A and B met at BASIC level | Inbound credits; outbound up to volume/amount limits per VerificationLevel |
| `INBOUND_ONLY` | KYC review triggered but not yet urgency-blocking | Inbound credits only |
| `READ_ONLY` | IMMEDIATE review unresolved beyond urgency window | Balance and statement enquiry only |
| `BLOCKED` | SANCTIONED identity; regulatory closure order | No transactions |

The transition between usability states is evaluated by the **Account Usability Service**, which subscribes to `KYCRecordCompleted`, `KYCReviewRequired`, `IdentityRiskClassificationChanged`, and related events, and updates account state accordingly.

### 8.4 Multi-Jurisdiction Obligations Beyond the Minimum

CONDITION_A and B define the **minimum** requirement. KYC obligations arising from secondary addresses (Section 3.5) do not block account usability by default, but may impose additional operational restrictions under specific `KYCJurisdictionRuleSet` rules. For example, an identity with a US address may be subject to FATCA-related documentation requirements that, if outstanding, restrict cross-border transaction capabilities regardless of UK KYC status.

---

## 9. External Account Identification

### 9.1 Identifier Record

```
ExternalIdentifier {
  identifier_id:        UUID
  account_id:           UUID                      // FK → Account.account_id
  scheme:               IdentifierScheme          // See 9.2
  identifiers:          Map<String, String>       // Scheme-specific key-value fields
  is_primary:           Boolean                   // Primary identifier for inbound routing
  is_active:            Boolean
  effective_from:       DateTime
  effective_to:         DateTime?
}
```

### 9.2 Supported Identifier Schemes

| Scheme | Fields | Notes |
|---|---|---|
| `UK_BACS` | `sort_code`, `account_number`, `account_name` | UK domestic; Faster Payments, BACS |
| `UK_OPEN_BANKING` | `sort_code`, `account_number`, `account_name`, `iban` | Conforms to OBIE Account & Transaction API |
| `IBAN_BIC` | `iban`, `bic` | SEPA, SWIFT cross-border |
| `US_ACH` | `routing_number`, `account_number`, `account_type` | US domestic |
| `VIRTUAL_ACCOUNT` | `virtual_iban` | Pooled / virtual account overlay |

### 9.3 UK Open Banking Compliance

- `sort_code` MUST be 6 digits (`NNNNNN` or `NN-NN-NN`)
- `account_number` MUST be 8 digits
- `account_name` MUST match legal or trading name of the owning identity for Confirmation of Payee (CoP)
- Balance reporting MUST aggregate across all buckets in primary currency, with per-bucket breakdown available

---

## 10. Bucket Model

### 10.1 Overview

A **Bucket** is an internally-managed sub-account within an Account. Each bucket maintains its own ledger, currency, and rule set. Buckets are not visible to external payment counterparties.

### 10.2 Bucket Attributes

```
Bucket {
  bucket_id:            UUID
  account_id:           UUID
  bucket_name:          String
  bucket_type:          BucketType                // See 10.3
  currency:             ISO-4217
  current_balance:      Decimal(28,8)
  available_balance:    Decimal(28,8)
  reserved_amount:      Decimal(28,8)
  is_default:           Boolean
  display_order:        Integer
  rules:                BucketRuleSet
  interest_structure:   InterestStructure?
  fee_schedule:         FeeSchedule?
  overdraft_config:     OverdraftConfig?
  status:               BucketStatus              // ACTIVE | FROZEN | CLOSED
  opened_at:            DateTime
  closed_at:            DateTime?
  created_at:           DateTime
  updated_at:           DateTime
}
```

### 10.3 Bucket Types

| BucketType | Description |
|---|---|
| `CURRENT` | Standard transactional bucket; default type for the Default Bucket |
| `SAVINGS` | Restricted-withdrawal; balance floor enforced |
| `NOTICE` | Withdrawal requires advance notice period |
| `FIXED_TERM` | Funds locked until maturity date |
| `ESCROW` | Funds held for a specific purpose or third-party condition |
| `FOREIGN_CURRENCY` | Holds a non-primary currency; FX applies on all inter-bucket transfers |
| `CREDIT_FACILITY` | Overdraft / credit line; balance may be negative within limit |
| `CUSTOM` | Institution-defined type with explicit rule set |

### 10.4 Bucket Constraints

- Exactly **one** bucket per account where `is_default = true` at all times.
- No upper limit on number of buckets, subject to `product.max_buckets`.
- `currency` is immutable after creation.
- A bucket MUST NOT be closed while `current_balance ≠ 0`.

---

## 11. Default Bucket

### 11.1 Role and Responsibility

| Responsibility | Detail |
|---|---|
| Inbound payments | All external credits posted to Default Bucket |
| Outbound payments | All external debits drawn from Default Bucket |
| Standing Orders | Initiated from Default Bucket |
| Direct Debits | Collected from Default Bucket |
| Account currency | Default Bucket `currency` defines `Account.primary_currency` |
| Overdraft | Default Bucket is the only bucket eligible for unauthorised overdraft |

### 11.2 Default Bucket Rules

- Must be of type `CURRENT` or `CREDIT_FACILITY`.
- Cannot be closed without first designating a replacement default.
- Changing the default requires owner authentication and triggers an audit event.

### 11.3 Balance Aggregation

```
reported_balance = DEFAULT_BUCKET.current_balance
                 + Σ (BUCKET[i].current_balance converted to primary_currency
                       using FX_RATE(BUCKET[i].currency → primary_currency, rate_type=MID))
```

---

## 12. Bucket Types and Rules

### 12.1 BucketRuleSet

```
BucketRuleSet {
  min_balance:            Decimal?
  max_balance:            Decimal?
  min_transaction_debit:  Decimal?
  max_transaction_debit:  Decimal?
  min_transaction_credit: Decimal?
  max_transaction_credit: Decimal?
  daily_debit_limit:      Decimal?
  monthly_debit_limit:    Decimal?
  allowed_debit_origins:  OriginType[]
  allowed_credit_origins: OriginType[]
  withdrawal_notice_days: Integer?
  maturity_date:          Date?
  requires_owner_auth:    Boolean
  cooling_off_hours:      Integer?
}
```

### 12.2 Savings Bucket Rules

- `min_balance ≥ 0` — any transaction resulting in a negative balance is rejected with `INSUFFICIENT_FUNDS_SAVINGS`. No overdraft is permissible.
- `allowed_debit_origins` MUST NOT include `EXTERNAL_DEBIT`, `DIRECT_DEBIT`, or `STANDING_ORDER`.

### 12.3 Fixed-Term and Notice Bucket Rules

- **FIXED_TERM**: All debits rejected until `maturity_date`; `min_balance = opening_balance`.
- **NOTICE**: Debit requests create a `WithdrawalNotice`; actual debit executes after `withdrawal_notice_days`.

### 12.4 Rule Evaluation Order

1. `AccountStatus` — must be `ACTIVE`
2. `BucketStatus` — must be `ACTIVE`
3. **`AccountUsability`** — must not be `BLOCKED` or `READ_ONLY` *(added v1.1.0)*
4. **`KYC Verification Level`** — operation permitted at current level *(added v1.1.0)*
5. `allowed_debit_origins` / `allowed_credit_origins`
6. `maturity_date` (FIXED_TERM)
7. `withdrawal_notice_days` (NOTICE)
8. `min_transaction_debit` / `max_transaction_debit`
9. `daily_debit_limit` / `monthly_debit_limit`
10. `available_balance + overdraft_limit ≥ transaction_amount`
11. `min_balance` floor check (post-transaction projection)
12. `max_balance` ceiling check (credits)
13. `requires_owner_auth` — MFA check
14. Fee calculation and reservation

---

## 13. Fee Structures

### 13.1 FeeSchedule and FeeRule

```
FeeSchedule {
  schedule_id:    UUID
  bucket_id:      UUID
  fees:           FeeRule[]
  effective_from: DateTime
  effective_to:   DateTime?
}

FeeRule {
  fee_rule_id:       UUID
  trigger:           FeeTrigger
  fee_type:          FeeType             // FLAT | PERCENTAGE | TIERED | MINIMUM
  flat_amount:       Decimal?
  percentage_rate:   Decimal?
  tiers:             FeeTier[]?
  currency:          ISO-4217
  charge_to_bucket:  UUID?
  cap_amount:        Decimal?
  floor_amount:      Decimal?
  waiver_conditions: WaiverCondition[]
  description:       String
}
```

### 13.2 Fee Triggers

| FeeTrigger | Description |
|---|---|
| `MONTHLY_MAINTENANCE` | Periodic maintenance charge |
| `TRANSACTION_DEBIT` | Per outbound transaction |
| `TRANSACTION_CREDIT` | Per inbound transaction |
| `INTER_BUCKET_TRANSFER` | Per inter-bucket transfer |
| `FX_CONVERSION` | Cross-currency transfer |
| `OVERDRAFT_USAGE_DAILY` | Daily authorised overdraft usage |
| `UNAUTHORISED_OVERDRAFT` | Unauthorised overdraft occurrence |
| `RETURNED_PAYMENT` | Outbound payment returned |
| `UNPAID_DIRECT_DEBIT` | Direct Debit returned unpaid |
| `EARLY_CLOSURE` | FIXED_TERM bucket closed before maturity |
| `WITHDRAWAL_NOTICE_BREAK` | Instant access on NOTICE bucket |
| `DORMANCY` | Periodic dormancy fee |
| `STATEMENT` | Paper statement |
| `CARD_REPLACEMENT` | Card replacement |
| `KYC_REMEDIATION` | Operator-assisted KYC review (where permitted) |

### 13.3 Fee Waiver Conditions

| WaiverType | Description |
|---|---|
| `MIN_BALANCE_MET` | Waived if balance ≥ parameter throughout period |
| `PRODUCT_TIER` | Waived for specific product tiers |
| `INTRODUCTORY_PERIOD` | Waived for first N days |
| `RELATIONSHIP_LINKED` | Waived if linked account meets criteria |
| `REGULATORY_EXEMPTION` | Waived per regulatory requirement |

---

## 14. Overdraft Features

### 14.1 Overdraft Configuration

```
OverdraftConfig {
  config_id:              UUID
  bucket_id:              UUID
  authorised_limit:       Decimal
  authorised_interest:    InterestStructure
  unauthorised_threshold: Decimal
  unauthorised_interest:  InterestStructure
  buffer_amount:          Decimal
  authorised_fee:         FeeRule?
  unauthorised_fee:       FeeRule?
  arrangement_fee:        FeeRule?
  annual_review_date:     Date?
  requires_credit_check:  Boolean
  credit_check_reference: String?
}
```

### 14.2 Authorised Overdraft

`available_balance = current_balance + authorised_limit - reserved_amount`

### 14.3 Unauthorised Overdraft

Occurs when `current_balance` falls below `-authorised_limit`. On entry: `UNAUTHORISED_OVERDRAFT_ENTERED` event emitted, fee applied, interest accrual begins, owner notified.

### 14.4 Overdraft by Bucket Type

| Bucket Type | Authorised | Unauthorised |
|---|---|---|
| `CURRENT` (Default) | ✅ | ✅ (policy) |
| `CURRENT` (Non-default) | ✅ | ✅ (policy) |
| `CREDIT_FACILITY` | ✅ | ✅ |
| `SAVINGS` | ❌ | ❌ |
| `NOTICE` | ❌ | ❌ |
| `FIXED_TERM` | ❌ | ❌ |
| `FOREIGN_CURRENCY` | Configurable | Configurable |
| `ESCROW` | ❌ | ❌ |

---

## 15. Inter-Bucket Transfers and FX

### 15.1 Transfer Authorisation

```
assert authenticated_principal.identity_id == account.owner_identity_id
assert account.usability_state IN (FULL_ACCESS, LIMITED_ACCESS)
assert authenticated_principal.auth_level >= AUTH_LEVEL_STANDARD
if bucket.rules.requires_owner_auth:
  assert authenticated_principal.auth_level >= AUTH_LEVEL_MFA
```

Non-owner principals (including TPPs) are rejected with `AUTHORISATION_DENIED_OWNER_ONLY`.

### 15.2 Cross-Currency Transfers (FX)

```
FXConversionRequest {
  request_id:         UUID
  transfer_id:        UUID
  source_currency:    ISO-4217
  target_currency:    ISO-4217
  source_amount:      Decimal?
  target_amount:      Decimal?
  fx_process:         FXProcess
  quoted_rate:        Decimal?
  rate_expiry:        DateTime?
  spread_bps:         Decimal?
  fee_amount:         Decimal?
  status:             FXStatus
}
```

### 15.3 FX Process Types

| FXProcess | Description |
|---|---|
| `INTERNAL_RATE` | Institution's published rate card |
| `REAL_TIME_MARKET` | Live market feed; no quote step |
| `QUOTED_ACCEPTED` | Firm quote; customer must accept within expiry |
| `DAILY_FIXING` | Institution's daily fixing rate |
| `EXTERNAL_PROVIDER` | Named third-party FX provider |
| `MANUAL` | Operator-entered rate for large/bespoke transactions |

---

## 16. Standing Orders and Direct Debits

- All Standing Orders and Direct Debits are mandated against the **Default Bucket**.
- FX applies if the instruction is denominated in a currency different from the Default Bucket currency.
- Unpaid Direct Debits trigger the `UNPAID_DIRECT_DEBIT` fee and emit a `DirectDebitReturned` event.

### 16.1 Scheduled Internal Sweeps

```
SweepRule {
  sweep_id:         UUID
  account_id:       UUID
  source_bucket_id: UUID
  target_bucket_id: UUID
  trigger:          SweepTrigger      // SCHEDULED | BALANCE_THRESHOLD | EXCESS_BALANCE
  amount_type:      SweepAmountType   // FIXED | FULL_BALANCE | EXCESS_ABOVE_THRESHOLD
  amount:           Decimal?
  threshold:        Decimal?
  schedule:         CronExpression?
  fx_process:       FXProcess?
  is_active:        Boolean
}
```

---

## 17. Transaction Authorisation Model

### 17.1 Transaction Origins

```
EXTERNAL_CREDIT | EXTERNAL_DEBIT | DIRECT_DEBIT | STANDING_ORDER
OWNER_TRANSFER | FEE_DEBIT | INTEREST_CREDIT | INTEREST_DEBIT
FX_CONVERSION | SWEEP | ADJUSTMENT | CORRECTION
```

### 17.2 Principal Hierarchy

| Principal Type | Permitted Origins |
|---|---|
| `OWNER` | All OriginTypes |
| `DELEGATED_TPP` | `EXTERNAL_DEBIT`, `STANDING_ORDER` (Default Bucket only) |
| `SYSTEM` | `FEE_DEBIT`, `INTEREST_*`, `SWEEP`, `STANDING_ORDER`, `DIRECT_DEBIT` |
| `OPERATOR` | `ADJUSTMENT`, `CORRECTION` (dual authorisation required) |

---

## 18. Interest Structures

```
InterestStructure {
  structure_id:       UUID
  structure_type:     InterestType
  tiers:              InterestTier[]
  accrual_basis:      AccrualBasis      // ACT_365 | ACT_360 | ACT_ACT | 30_360
  accrual_frequency:  AccrualFrequency
  payment_frequency:  PaymentFrequency
  payment_bucket_id:  UUID?
  compounding:        Boolean
  rate_type:          RateType          // FIXED | VARIABLE | TRACKER | AER_PUBLISHED
  base_rate_reference: String?
  margin_bps:         Decimal?
  effective_from:     DateTime
  effective_to:       DateTime?
}

InterestTier {
  from_balance:   Decimal
  to_balance:     Decimal?
  annual_rate:    Decimal
}
```

| InterestType | Description |
|---|---|
| `CREDIT_TIERED` | Positive interest on credit balances by tier |
| `CREDIT_FLAT` | Single rate on entire credit balance |
| `OVERDRAFT_AUTHORISED` | Charged on authorised overdraft balance |
| `OVERDRAFT_UNAUTHORISED` | Charged on balance exceeding authorised limit |
| `PENALTY` | Punitive rate (e.g. FIXED_TERM early break) |

---

## 19. Lifecycle Management

### 19.1 Account Opening

1. Identity record created; primary address set; KYC initiated for identity primary jurisdiction.
2. If account address jurisdiction differs from identity primary jurisdiction, KYC for account jurisdiction also initiated.
3. Account created in `PENDING` status; Default Bucket created.
4. Account transitions to `ACTIVE` only when all Section 8 usability conditions are met.

### 19.2 Adding and Closing Buckets

- **Adding**: Owner submits `CreateBucketRequest`; system validates product limits and account usability.
- **Closing**: Balance must be zero; any remaining balance must be swept to Default Bucket first.

### 19.3 Address and Jurisdiction Changes

Changes to an identity's primary address or an account's address are high-significance events. The Trigger Engine evaluates each change and may initiate a `TRIGGERED` KYC review for any newly relevant jurisdiction. A `review_urgency = IMMEDIATE` review transitions the account to `RESTRICTED` until resolved.

### 19.4 Account Dormancy and Reactivation

- Dormancy triggered after `product.dormancy_threshold_days` (default 24 months).
- Inbound credits continue; outbound debits blocked; Trigger Engine evaluates dormancy entry.
- On reactivation, usability conditions re-evaluated; KYC expired during dormancy must be remediated before full access is restored.

### 19.5 Account Closure

1. All non-default buckets closed; balances swept or withdrawn.
2. Default Bucket balance reaches zero.
3. All mandates and sweep rules cancelled.
4. `AccountStatus = CLOSED`; records retained for statutory retention period.

---

## 20. Audit, Compliance and Reporting

### 20.1 Ledger Entry

```
LedgerEntry {
  entry_id:           UUID
  bucket_id:          UUID
  account_id:         UUID
  transaction_id:     UUID
  entry_type:         EntryType         // DEBIT | CREDIT
  amount:             Decimal(28,8)
  currency:           ISO-4217
  origin_type:        OriginType
  principal_id:       UUID
  balance_before:     Decimal(28,8)
  balance_after:      Decimal(28,8)
  value_date:         Date
  booking_date:       Date
  narrative:          String
  reference:          String?
  fx_rate_record_id:  UUID?
  related_entry_id:   UUID?
  is_reversed:        Boolean
  reversal_entry_id:  UUID?
  created_at:         DateTime
}
```

### 20.2 Event Stream

All events from v1.0.0 are retained. New events in v1.1.0:

| Event | Trigger |
|---|---|
| `AccountUsabilityChanged` | Usability state transition |
| `AccountAddressChanged` | Account address updated |
| `IdentityPrimaryAddressChanged` | Identity primary address updated |
| `IdentitySecondaryAddressAdded` | Secondary address linked |
| `IdentitySecondaryAddressRemoved` | Secondary address delinked |
| `IdentityRiskClassificationChanged` | Risk level updated |
| `KYCReviewRequired` | Trigger engine emitted a review requirement |
| `KYCReviewInitiated` | KYCRecord created with `IN_PROGRESS` outcome |
| `KYCReviewCompleted` | KYCRecord completed with final outcome |
| `KYCDocumentSubmitted` | Document added to a review |
| `KYCDocumentExpired` | Document past expiry |
| `KYCJurisdictionRuleSetPublished` | New jurisdiction rule set version activated |
| `KYCTriggerRuleSetPublished` | New trigger rule set version activated |

### 20.3 Regulatory Reporting

- **FCA Product Sales Data**: Account product, fees, and interest rates reportable.
- **CASS / Client Money**: Escrow buckets flagged for CASS compliance.
- **CRS / FATCA**: All active `TaxIdentifier` records feed multi-country automatic exchange of information reporting.
- **UK Open Banking**: Account and transaction data exposable via OBIE-compliant APIs on consent.
- **AML Transaction Monitoring**: `ONGOING_MONITORING` requirement type links to the transaction monitoring system; alerts may feed back as `KYCTriggerEvent` sources.

---

## 21. Data Model Summary

```
KYCJurisdictionRuleSet (global; versioned per jurisdiction_code + identity_type)
  └── KYCRequirement[]
  └── VerificationLevel[]
        └── OperationPermission[]

KYCTriggerRuleSet (global; single active version)
  └── KYCTriggerRule[]
        └── TriggerCondition[]

Address (shared infrastructure; referenced by IdentityAddress and Account)

Identity
  ├── TaxIdentifier[] (1:N)
  ├── IdentityAddress[] (1:N)  ← exactly one PRIMARY; N SECONDARY
  │     └── Address.jurisdiction_code → KYCJurisdictionRuleSet lookup
  └── KYCRecord[] (1:N, one per jurisdiction per review event)
        ├── KYCCheck[] (1:N)
        └── KYCDocument[] (1:N)

KYCTriggerEvent (emitted by Trigger Engine; refs KYCTriggerRule + source domain event)

Account
  ├── address_id → Address           (account primary jurisdiction)
  ├── owner_identity_id → Identity
  ├── ExternalIdentifier[] (1:N)
  ├── Bucket[] (1:N)
  │     ├── BucketRuleSet (1:1)
  │     ├── InterestStructure (1:0..1)
  │     ├── FeeSchedule (1:0..1)
  │     │     └── FeeRule[] (1:N)
  │     ├── OverdraftConfig (1:0..1)
  │     └── LedgerEntry[] (1:N)
  ├── SweepRule[] (1:N)
  ├── StandingOrder[] (1:N)             → Default Bucket only
  └── DirectDebitMandate[] (1:N)        → Default Bucket only

FXRateRecord (global)
FXConversionRequest (per transfer)
```

**Key cardinality rules:**
- One `Account` → exactly one `Identity` (owner)
- One `Account` → exactly one `Address` (account jurisdiction)
- One `Identity` → exactly one `IdentityAddress` with `role = PRIMARY`
- One `Identity` → zero or more `IdentityAddress` with `role = SECONDARY`
- One `Identity` → zero or more `KYCRecord` entries (one per jurisdiction per review event)
- One `Account` → exactly one `Bucket` where `is_default = true`
- Exactly one `KYCJurisdictionRuleSet` active per `jurisdiction_code` + `identity_type` combination at any time
- Exactly one `KYCTriggerRuleSet` active at any time (global)

---

## 22. Error and Exception Handling

| Error Code | Trigger | Recommended Action |
|---|---|---|
| `INSUFFICIENT_FUNDS` | Available balance below transaction amount | Decline; notify customer |
| `INSUFFICIENT_FUNDS_SAVINGS` | SAVINGS `min_balance` would be breached | Decline; no overdraft |
| `BUCKET_FIXED_TERM_ACTIVE` | Debit on FIXED_TERM before maturity | Decline; offer break clause |
| `WITHDRAWAL_NOTICE_REQUIRED` | Debit on NOTICE without notice | Decline; offer instant access |
| `DAILY_LIMIT_EXCEEDED` | Rolling 24h debit limit breached | Decline |
| `MONTHLY_LIMIT_EXCEEDED` | Rolling monthly limit breached | Decline |
| `ORIGIN_NOT_PERMITTED` | Transaction origin not in allowed origins | Decline |
| `AUTH_REQUIRED` | MFA required; not authenticated | Challenge |
| `AUTHORISATION_DENIED_OWNER_ONLY` | Inter-bucket transfer by non-owner | Decline; log |
| `FX_QUOTE_EXPIRED` | Quote accepted past `rate_expiry` | Decline; offer re-quote |
| `FX_RATE_UNAVAILABLE` | FX provider unreachable | Defer; retry; alert ops |
| `ACCOUNT_NOT_ACTIVE` | Transaction on non-ACTIVE account | Decline |
| `BUCKET_NOT_ACTIVE` | Transaction on FROZEN/CLOSED bucket | Decline |
| `KYC_IDENTITY_JURISDICTION_FAILED` | Identity primary jurisdiction KYC not passed | Decline; initiate review |
| `KYC_ACCOUNT_JURISDICTION_FAILED` | Account primary jurisdiction KYC not passed | Decline; initiate review |
| `KYC_REVIEW_IMMEDIATE_PENDING` | IMMEDIATE urgency review unresolved | Block debits; inbound only |
| `IDENTITY_SANCTIONED` | Identity is SANCTIONED | Block all; notify compliance |
| `ACCOUNT_USABILITY_INSUFFICIENT` | Operation not permitted at current usability level | Decline; inform customer |
| `MAX_BUCKETS_REACHED` | `max_buckets` exceeded | Decline bucket creation |
| `DEFAULT_BUCKET_CANNOT_CLOSE` | Closing Default Bucket without replacement | Decline; prompt replacement |
| `BALANCE_NOT_ZERO_ON_CLOSE` | Bucket closure with non-zero balance | Decline; prompt sweep |
| `ADDRESS_JURISDICTION_CHANGE_PENDING` | Address change triggered review not yet started | Warn; apply reduced operations |

---

## 23. Glossary

| Term | Definition |
|---|---|
| **Account** | The externally-visible banking account owned by an Identity |
| **Account Address** | The address associated with an account, defining its primary jurisdiction |
| **Account Primary Jurisdiction** | The jurisdiction derived from the account's address |
| **Account Usability** | The operational capability level of an account, derived from KYC status and risk classification |
| **AER** | Annual Equivalent Rate |
| **Authorised Overdraft** | Pre-agreed facility permitting the Default Bucket to go negative up to a limit |
| **Bucket / Jar / Pot** | An internally-managed sub-account with its own currency and rule set |
| **CoP** | Confirmation of Payee — UK scheme to verify payee name |
| **Default Bucket** | The single bucket designated as the gateway for all external transactions |
| **Direct Debit** | A pull payment initiated by a payee under a signed mandate |
| **EDD** | Enhanced Due Diligence — heightened KYC obligations for higher-risk customers |
| **FCA** | Financial Conduct Authority — UK financial services regulator |
| **FX** | Foreign Exchange |
| **Identity** | The legal person or entity that owns an account |
| **Identity Primary Jurisdiction** | The jurisdiction derived from the identity's primary address |
| **Jurisdiction Code** | A structured string (`{ISO-3166-1}[:{ISO-3166-2}]`) identifying a regulatory jurisdiction |
| **KYC** | Know Your Customer — regulatory identity verification process |
| **KYCJurisdictionRuleSet** | Versioned rules defining what must be collected/verified for an identity in a given jurisdiction |
| **KYCRecord** | A single KYC review event and its checks, documents, and outcome, for one identity/jurisdiction |
| **KYCTriggerEvent** | A record of a trigger engine evaluation that resulted in a `KYCReviewRequired` event |
| **KYCTriggerRuleSet** | Versioned, externalised rules defining when a KYC review must be initiated |
| **Ledger Entry** | An immutable record of a single debit or credit to a bucket |
| **MBA** | Multi-Bucket Account — the account model described in this specification |
| **OBIE** | Open Banking Implementation Entity |
| **Overdraft** | A negative balance in a bucket |
| **PEP** | Politically Exposed Person |
| **Primary Address** | The address defining an identity's primary jurisdiction |
| **Primary Currency** | The currency of the Default Bucket; the account's reporting currency |
| **SDD** | Simplified Due Diligence — reduced KYC obligations for lower-risk customers or products |
| **Secondary Address** | An additional address linked to an identity, potentially creating additional jurisdictional KYC obligations |
| **Spread** | The margin applied by the institution on an FX rate |
| **Standing Order** | A recurring outbound payment instruction set by the account owner |
| **Sweep** | An automated inter-bucket transfer triggered by schedule or balance threshold |
| **TPP** | Third Party Provider — FCA-authorised party accessing accounts via Open Banking APIs |
| **Unauthorised Overdraft** | A balance below zero or below the authorised limit without prior arrangement |
| **Verification Level** | A named tier of KYC completeness, granting specific operational permissions |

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
| Related Documents | Open Banking API Spec, FX Rate Management Policy, KYC/AML Policy, Fee Schedule Registry, KYC Trigger Rule Engine Operations Guide |