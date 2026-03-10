# Data Dictionary

**Storage conventions (apply to all tables):**

| Convention | Rule |
|---|---|
| Monetary amounts | `INTEGER` in the currency's minor units (pence, cents, etc.) |
| Timestamps | `TEXT` in RFC3339Nano UTC (e.g. `2026-03-07T12:00:00.000000000Z`) |
| UUIDs | `TEXT` |
| JSON arrays/objects | `TEXT` |
| Booleans | `INTEGER` (0 = false, 1 = true) |
| Exchange rates | `REAL` |

---

## 1. Entities

One row per database table. Temporal model describes how the table tracks changes over time.

| Entity | Domain | Description | Temporal Model |
|---|---|---|---|
| `address` | Reference | Physical or postal address record, bi-temporally versioned and chain-signed for tamper detection | Bi-temporal |
| `identity` | Reference | Immutable anchor record for a natural person or legal entity; all mutable attributes live in versioned child tables | Immutable |
| `identity_version` | Reference | Mutable identity attributes (legal name, display name, contact details), bi-temporally versioned and chain-signed | Bi-temporal |
| `identity_risk_version` | Reference | AML/KYC risk classification per identity, bi-temporally versioned and chain-signed; independent cadence from identity_version | Bi-temporal |
| `tax_identifier` | Reference | Tax identifier (TIN, VAT, UTR, etc.) per identity and jurisdiction, bi-temporally versioned | Bi-temporal |
| `identity_address` | Reference | Bi-temporal link associating an identity with an address and assigning it a role (PRIMARY, SECONDARY) | Bi-temporal |
| `kyc_jurisdiction_rule_set` | KYC Config | KYC check requirements applicable in a given jurisdiction, optionally filtered by identity type; immutable once published | Immutable (effective date range) |
| `kyc_trigger_rule_set` | KYC Config | Rules that cause KYC reviews to be triggered from business events; immutable once published | Immutable (effective date range) |
| `end_of_day_config` | Account Config | End-of-day cut-off time and business day calendar configuration, bi-temporally versioned | Bi-temporal |
| `account` | Account | Immutable anchor record for a Multi-Bucket Account; stores the ownership type (SOLE, JOINT, MULTIPLE) | Immutable |
| `account_owner` | Account | System-time versioned record of each identity that owns an account; supports SOLE, JOINT, and MULTIPLE ownership models with full add/remove audit trail | System-time |
| `account_version` | Account | Mutable account attributes (name, status, product code, postal address, sweep optimise flag, residual funds destination), bi-temporally versioned and chain-signed | Bi-temporal |
| `external_identifier` | Account | External payment scheme identifiers (IBAN, sort code, SWIFT BIC, etc.) associated with an account, bi-temporally versioned | Bi-temporal |
| `standing_order` | Account | Recurring payment instruction from an account to an external payee, bi-temporally versioned | Bi-temporal |
| `direct_debit_mandate` | Account | Direct debit mandate authorising a creditor to pull funds from an account, bi-temporally versioned | Bi-temporal |
| `bucket_rule_set` | Bucket Config | Immutable rule configuration governing transaction limits, balance limits, allowed origins, notice periods, maturity, escrow, and cooling-off for a bucket | Immutable |
| `interest_structure` | Bucket Config | Immutable definition of interest accrual (tiered rates, compounding, accrual basis, payment frequency and destination) | Immutable (effective date range) |
| `fee_schedule` | Bucket Config | Immutable schedule of fees (type, amount, trigger) applicable to a bucket | Immutable (effective date range) |
| `overdraft_config` | Bucket Config | Immutable overdraft facility configuration: authorised limit, buffer, grace period, and linked interest structures | Immutable |
| `bucket_definition` | Bucket | Immutable anchor record for a bucket within an account, specifying its currency and default flag | Immutable |
| `bucket_version` | Bucket | Mutable bucket attributes (name, status, traits, rule set, interest, fees, overdraft), bi-temporally versioned and chain-signed | Bi-temporal |
| `account_usability_state` | Operational | System-time versioned computed access level for an account (FULL, LIMITED, INBOUND_ONLY, READ_ONLY, BLOCKED) | System-time |
| `bucket_balance` | Operational | System-time versioned running balance for a bucket; each transaction closes the current row and inserts a new one atomically | System-time |
| `daily_balance_snapshot` | Operational | Immutable end-of-day summary for a bucket on a business day; re-runs produce a correction row rather than overwriting | Immutable |
| `kyc_trigger_event` | KYC Operational | Record of a KYC trigger rule firing from a source business event; deduplicated on (source_event_id, rule_id) | System-time |
| `kyc_record` | KYC Operational | A single KYC review process for an identity in a jurisdiction, tracking outcome from initiation to completion | System-time |
| `kyc_check` | KYC Operational | Individual verification check (e.g. identity verification, sanctions screening) performed within a KYC review | System-time |
| `kyc_document` | KYC Operational | Document submitted as evidence within a KYC review; stores a storage reference rather than document content | System-time |
| `transaction_record` | Ledger | Atomic financial instruction envelope grouping one or more ledger entries; mutable status (PENDING → SETTLED) | System-time |
| `ledger_entry` | Ledger | Immutable double-entry bookkeeping record (DEBIT or CREDIT); chain-signed per bucket for tamper detection | Immutable |
| `fx_rate_record` | FX | Immutable point-in-time FX rate for a currency pair (mid, buy, sell, spread) from a market data provider | Immutable |
| `fx_conversion_request` | FX | Lifecycle record of an FX currency conversion from rate request through execution, linking source/target buckets and resulting ledger entries | System-time |
| `sweep_policy` | Sweep Config | Named, versioned sweep algorithm with configurable parameters and applicable bucket traits; immutable once published | Immutable (effective date range) |
| `sweep_rule_definition` | Sweep | Bi-temporal configuration of an automated sweep rule on an account (source/target buckets, trigger, amount logic, schedule) | Bi-temporal |
| `sweep_execution` | Sweep | Immutable audit record of a sweep execution attempt with outcome (COMPLETED, SKIPPED, FAILED) and linked ledger entries | Immutable |

---

## 2. Data Elements

One row per distinct data element. Where the same element appears across multiple entities it is listed once. The "Used in" column names every table containing it.

Elements are grouped by domain for navigability.

### 2.1 Temporal Versioning

| Element | Type | Description | Used in |
|---|---|---|---|
| `vt_from` | TEXT | Valid-time start: the real-world date/time from which the fact was true | `address`, `identity_version`, `identity_risk_version`, `tax_identifier`, `identity_address`, `end_of_day_config`, `account_version`, `external_identifier`, `standing_order`, `direct_debit_mandate`, `bucket_version`, `sweep_rule_definition` |
| `vt_to` | TEXT (nullable) | Valid-time end: the real-world date/time after which the fact ceased to be true. NULL = still true today | same as `vt_from` |
| `st_from` | TEXT | System-time start: timestamp when this row was first recorded by the system | all versioned and operational tables |
| `st_to` | TEXT (nullable) | System-time end: timestamp when this row was superseded. NULL = current system view | `address`, `identity_version`, `identity_risk_version`, `tax_identifier`, `identity_address`, `end_of_day_config`, `account_version`, `external_identifier`, `standing_order`, `direct_debit_mandate`, `bucket_version`, `sweep_rule_definition`, `account_usability_state`, `bucket_balance` |

### 2.2 Audit Trail

| Element | Type | Description | Used in |
|---|---|---|---|
| `recorded_by` | TEXT | ID of the principal (user or service) who recorded this version row | `address`, `identity_version`, `identity_risk_version`, `tax_identifier`, `identity_address`, `end_of_day_config`, `account_version`, `external_identifier`, `standing_order`, `direct_debit_mandate`, `bucket_version`, `sweep_rule_definition` |
| `record_reason` | TEXT | Human-readable reason for recording or updating this version row | same as `recorded_by` |
| `created_at` | TEXT | Timestamp when an immutable anchor or config record was first created | `identity`, `bucket_rule_set`, `interest_structure`, `fee_schedule`, `overdraft_config`, `bucket_definition`, `kyc_jurisdiction_rule_set`, `kyc_trigger_rule_set`, `fx_rate_record` |
| `created_by` | TEXT | ID of the principal who created an immutable record | `identity`, `bucket_rule_set`, `interest_structure`, `fee_schedule`, `overdraft_config`, `bucket_definition`, `kyc_jurisdiction_rule_set`, `kyc_trigger_rule_set` |
| `description` | TEXT | Human-readable description of a configuration or rule set | `end_of_day_config`, `bucket_rule_set`, `interest_structure`, `fee_schedule`, `overdraft_config`, `kyc_jurisdiction_rule_set`, `kyc_trigger_rule_set`, `sweep_policy` |

### 2.3 Integrity

| Element | Type | Description | Used in |
|---|---|---|---|
| `chain_token` | TEXT | ECDSA P-256 digital signature over the row's content chained with the prior row's token; enables out-of-band tamper detection | `address`, `identity_version`, `identity_risk_version`, `account_version`, `bucket_version`, `ledger_entry` |

### 2.4 Shared Identifiers

| Element | Type | Description | Used in |
|---|---|---|---|
| `version_id` | TEXT (PK) | UUID uniquely identifying a bi-temporal version row | `identity_version` (PK), `account_version` (PK), `bucket_version` (PK) |
| `rule_set_id` | TEXT (PK/FK) | UUID uniquely identifying a rule set record | `kyc_jurisdiction_rule_set` (PK), `kyc_trigger_rule_set` (PK), `bucket_rule_set` (PK); `kyc_record` (FK), `bucket_version` (FK) |
| `config_id` | TEXT (PK) | UUID uniquely identifying a configuration record | `end_of_day_config` (PK), `overdraft_config` (PK) |
| `rule_id` | TEXT (PK/FK) | UUID uniquely identifying a rule record | `sweep_rule_definition` (PK); `sweep_execution` (FK), `kyc_trigger_event` (FK to KYC trigger rule) |
| `policy_id` | TEXT (PK/FK) | UUID uniquely identifying a sweep policy | `sweep_policy` (PK); `sweep_rule_definition` (opt FK), `sweep_execution` (opt FK) |
| `eod_config_id` | TEXT (nullable FK) | Reference to the end_of_day_config governing the EoD cut-off | `account_version`, `daily_balance_snapshot` |
| `source_bucket_id` | TEXT | Reference to the bucket from which funds are debited in a conversion or sweep | `fx_conversion_request`, `sweep_rule_definition`, `sweep_execution` |
| `target_bucket_id` | TEXT | Reference to the bucket to which funds are credited in a conversion or sweep | `fx_conversion_request`, `sweep_rule_definition`, `sweep_execution` |
| `fx_conversion_id` | TEXT (nullable FK) | Reference to the FX conversion request that generated this entry | `ledger_entry`, `sweep_execution` |
| `debit_entry_id` | TEXT | FK to the ledger entry that debited the source | `fx_conversion_request`, `sweep_execution` |
| `credit_entry_id` | TEXT | FK to the ledger entry that credited the destination | `fx_conversion_request`, `sweep_execution` |
| `is_primary` | INTEGER (bool) | Whether this record is the primary one in its category | `tax_identifier`, `external_identifier` |
| `status` | TEXT | Processing or lifecycle status; valid values depend on the entity | `transaction_record` (PENDING/SETTLED), `fx_conversion_request` (PENDING_RATE_REQUEST/…/EXECUTED), `sweep_execution` (COMPLETED/SKIPPED/FAILED) |
| `currency` | TEXT | ISO 4217 currency code (e.g. GBP, USD, EUR) | `bucket_definition`, `bucket_balance`, `standing_order`, `direct_debit_mandate`, `ledger_entry`, `daily_balance_snapshot`, `fx_rate_record`, `fx_conversion_request` (source_currency, target_currency), `sweep_execution` (source_currency, target_currency) |
| `jurisdiction_code` | TEXT | Regulatory jurisdiction identifier (e.g. GB, US-NY) | `address`, `tax_identifier`, `identity_address`, `kyc_jurisdiction_rule_set`, `kyc_trigger_event`, `kyc_record` |
| `business_day` | TEXT | Calendar date (YYYY-MM-DD) of the business day being assigned or reported | `daily_balance_snapshot`, `ledger_entry`, `sweep_execution` |
| `executed_at` | TEXT | Timestamp when an operation (conversion or sweep) was executed | `fx_conversion_request`, `sweep_execution` |
| `origin_type` | TEXT | Source category of a financial movement (e.g. EXTERNAL_CREDIT, INTERNAL_TRANSFER, FX_CONVERSION) | `transaction_record`, `ledger_entry` |
| `fx_process` | TEXT (nullable) | FX processing strategy or instruction (e.g. SPOT, FORWARD) | `standing_order`, `fx_conversion_request`, `sweep_rule_definition`, `sweep_execution` |
| `version` | TEXT | Semantic version string of a rule set or policy | `kyc_jurisdiction_rule_set`, `kyc_trigger_rule_set`, `sweep_policy` |
| `effective_from` | TEXT | Date from which a configuration or policy becomes effective | `kyc_jurisdiction_rule_set`, `kyc_trigger_rule_set`, `interest_structure`, `fee_schedule`, `sweep_policy` |
| `effective_to` | TEXT (nullable) | Date after which a configuration or policy expires. NULL = indefinitely valid | `kyc_jurisdiction_rule_set`, `kyc_trigger_rule_set`, `interest_structure`, `fee_schedule`, `sweep_policy` |
| `regulatory_basis` | TEXT (nullable) | Citation of the regulatory rule or directive underpinning a rule set | `kyc_jurisdiction_rule_set`, `kyc_trigger_rule_set` |
| `provider_reference` | TEXT (nullable) | Reference or case ID from an external provider | `kyc_check`, `fx_conversion_request` |
| `requirement_id` | TEXT | Reference to the specific requirement within a rule set that this check or document satisfies | `kyc_check`, `kyc_document` |
| `amount_minor` | INTEGER | Amount in minor units of the currency; exact semantics depend on context | `standing_order` (recurring payment), `ledger_entry` (entry amount), `sweep_rule_definition` (fixed_amount_minor, threshold_amount_minor, target_balance_minor, max/min_single_sweep_minor), `sweep_execution` (sweep_amount_minor), `fx_conversion_request` (fixed/source/target/fee amounts), `bucket_balance` (current/available/reserved/accrued), `bucket_rule_set` (limits), `direct_debit_mandate` (max_amount_minor), `overdraft_config` (limits), `daily_balance_snapshot` (opening/closing/totals) |
| `opened_at` | TEXT | Date/time when the account or bucket was opened for business | `account`, `bucket_definition` |

### 2.5 Identity

| Element | Type | Description | Used in |
|---|---|---|---|
| `identity_id` | TEXT (PK/FK) | UUID uniquely identifying a natural person or legal entity | `identity` (PK); `identity_version` (FK), `identity_risk_version` (FK), `tax_identifier` (FK), `identity_address` (FK), `kyc_trigger_event` (FK), `kyc_record` (FK), `account_owner` (FK) |
| `identity_type` | TEXT | Category of the identity: NATURAL_PERSON or LEGAL_ENTITY | `identity`, `kyc_jurisdiction_rule_set` (optional filter) |
| `legal_name` | TEXT | Full legal name of the identity | `identity_version` |
| `display_name` | TEXT (nullable) | Preferred display or trading name | `identity_version` |
| `contact_email` | TEXT (nullable) | Primary contact email address | `identity_version` |
| `contact_phone` | TEXT (nullable) | Primary contact phone number | `identity_version` |
| `risk_classification` | TEXT | AML/KYC risk tier: LOW, MEDIUM, HIGH, or PROHIBITED | `identity_risk_version` |
| `classification_basis` | TEXT | Explanation of the factors that determined the risk classification | `identity_risk_version` |
| `review_source` | TEXT (nullable) | Source system or process that triggered the reclassification | `identity_risk_version` |

### 2.6 Address

| Element | Type | Description | Used in |
|---|---|---|---|
| `address_id` | TEXT (PK/FK) | UUID uniquely identifying an address record | `address` (PK); `identity_address` (FK), `account_version` (optional FK) |
| `address_type` | TEXT | Type of address (e.g. RESIDENTIAL, REGISTERED, CORRESPONDENCE) | `address` |
| `line_1` | TEXT | First line of the street address | `address` |
| `line_2` | TEXT (nullable) | Second line of the street address | `address` |
| `line_3` | TEXT (nullable) | Third line of the street address | `address` |
| `city` | TEXT | City or town | `address` |
| `region` | TEXT (nullable) | State, county, or administrative region | `address` |
| `postal_code` | TEXT (nullable) | Postal or ZIP code | `address` |
| `country` | TEXT | ISO 3166-1 alpha-2 country code | `address` |
| `is_verified` | INTEGER (bool) | Whether the address has been formally verified | `address` |
| `verified_at` | TEXT (nullable) | Timestamp when the record was verified | `address`, `kyc_document` |
| `verified_by` | TEXT (nullable) | ID of the principal or service that performed verification | `address`, `kyc_document` |
| `link_id` | TEXT (PK) | UUID uniquely identifying an identity-to-address link | `identity_address` |
| `role` | TEXT | Role of the address link for this identity: PRIMARY or SECONDARY | `identity_address` |
| `is_jurisdiction_active` | INTEGER (bool) | Whether this address link is active in its regulatory jurisdiction | `identity_address` |

### 2.7 Tax Identifier

| Element | Type | Description | Used in |
|---|---|---|---|
| `tax_id` | TEXT (PK) | UUID uniquely identifying a tax identifier record | `tax_identifier` |
| `identifier_type` | TEXT | Type of tax identifier (e.g. TIN, VAT, UTR, NINO) | `tax_identifier` |
| `identifier_value` | TEXT | The actual tax identifier string | `tax_identifier` |

### 2.8 KYC Config

| Element | Type | Description | Used in |
|---|---|---|---|
| `requirements_json` | TEXT (JSON) | JSON array of KYC check requirement definitions for a jurisdiction rule set | `kyc_jurisdiction_rule_set` |
| `review_period_months` | INTEGER | Mandatory interval in months between periodic KYC reviews | `kyc_jurisdiction_rule_set` |
| `rules_json` | TEXT (JSON) | JSON array of KYC trigger rule conditions evaluated against business events | `kyc_trigger_rule_set` |

### 2.9 EoD Config

| Element | Type | Description | Used in |
|---|---|---|---|
| `config_name` | TEXT | Human-readable name for an EoD configuration | `end_of_day_config` |
| `cut_off_time` | TEXT | Time-of-day for the EoD cut-off in HH:MM:SS format | `end_of_day_config` |
| `cut_off_timezone` | TEXT | IANA timezone in which `cut_off_time` is interpreted | `end_of_day_config` |
| `cut_off_basis` | TEXT | Whether the cut-off is CALENDAR_DAY or BUSINESS_DAY based | `end_of_day_config` |
| `business_day_calendar` | TEXT (nullable) | Reference to a holiday calendar for business-day cut-off calculation | `end_of_day_config` |

### 2.10 Account

| Element | Type | Description | Used in |
|---|---|---|---|
| `account_id` | TEXT (PK/FK) | UUID uniquely identifying a Multi-Bucket Account | `account` (PK); `account_owner`, `account_version`, `external_identifier`, `standing_order`, `direct_debit_mandate`, `account_usability_state`, `bucket_definition`, `bucket_balance`, `daily_balance_snapshot`, `transaction_record`, `ledger_entry`, `fx_conversion_request`, `sweep_rule_definition`, `sweep_execution` (all FK); `kyc_trigger_event` (opt FK) |
| `ownership_type` | TEXT | Ownership model for the account: SOLE (1 owner, immutable), JOINT (2 owners, immutable), or MULTIPLE (N ≥ 1, mutable) | `account` |
| `default_bucket_id` | TEXT | ID of the account's primary (default) bucket; no FK constraint by design | `account` |
| `owner_record_id` | TEXT (PK) | UUID uniquely identifying an account ownership record | `account_owner` |
| `add_initiated_by_owner` | TEXT | Identity ID of the existing owner who requested this owner be added; empty for initial owners added at account opening | `account_owner` |
| `added_by` | TEXT | Principal ID of the actor who executed the add (may be support staff) | `account_owner` |
| `add_reason` | TEXT | Human-readable reason for adding this owner | `account_owner` |
| `remove_initiated_by_owner` | TEXT (nullable) | Identity ID of the owner who requested removal; NULL while the owner is still active | `account_owner` |
| `removed_by` | TEXT (nullable) | Principal ID of the actor who executed the removal | `account_owner` |
| `remove_reason` | TEXT (nullable) | Human-readable reason for removing this owner | `account_owner` |
| `account_name` | TEXT | Human-readable display name for the account | `account_version` |
| `account_status` | TEXT | Account lifecycle status: PENDING, ACTIVE, DORMANT, SUSPENDED, or CLOSED | `account_version` |
| `product_code` | TEXT | Product type code governing account behaviour and eligibility rules | `account_version` |
| `sweep_optimise` | INTEGER (bool) | Whether EoD sweep optimisation is enabled for this account version | `account_version` |
| `closed_at` | TEXT (nullable) | Date/time when the account was formally closed | `account_version` |
| `residual_funds_account_id` | TEXT (nullable) | External account to which any remaining funds should be directed on closure; set only on the CLOSED version | `account_version` |
| `scheme` | TEXT | Payment scheme name (e.g. IBAN, UK_SORT_CODE, SWIFT_BIC) | `external_identifier` |
| `identifiers_json` | TEXT (JSON) | JSON map of scheme-specific identifier fields | `external_identifier` |
| `identifier_id` | TEXT (PK) | UUID uniquely identifying an external identifier record | `external_identifier` |
| `order_id` | TEXT (PK) | UUID uniquely identifying a standing order | `standing_order` |
| `payee_identifier_json` | TEXT (JSON) | JSON object containing the payee's payment details | `standing_order` |
| `frequency` | TEXT | Payment recurrence frequency (e.g. MONTHLY, WEEKLY, ANNUALLY) | `standing_order` |
| `first_payment` | TEXT | Date of the first scheduled payment | `standing_order` |
| `last_payment` | TEXT (nullable) | Date of the last scheduled payment; NULL = no end date | `standing_order` |
| `reference` | TEXT (nullable) | Payment reference to appear on the payee's statement | `standing_order` |
| `mandate_id` | TEXT (PK/FK) | UUID uniquely identifying a direct debit mandate | `direct_debit_mandate` (PK); `ledger_entry` (opt FK) |
| `creditor_name` | TEXT | Name of the creditor organisation | `direct_debit_mandate` |
| `creditor_scheme_id` | TEXT | Creditor's identifier within the direct debit scheme | `direct_debit_mandate` |
| `mandate_reference` | TEXT | Unique reference for this mandate within the scheme | `direct_debit_mandate` |

### 2.11 Bucket Config

| Element | Type | Description | Used in |
|---|---|---|---|
| `min_balance` | INTEGER (nullable) | Minimum allowed balance in minor units; debits that would go below are rejected | `bucket_rule_set` |
| `max_balance` | INTEGER (nullable) | Maximum allowed balance in minor units; credits that would exceed are rejected | `bucket_rule_set` |
| `min_transaction_debit` | INTEGER (nullable) | Minimum single debit amount in minor units | `bucket_rule_set` |
| `max_transaction_debit` | INTEGER (nullable) | Maximum single debit amount in minor units | `bucket_rule_set` |
| `min_transaction_credit` | INTEGER (nullable) | Minimum single credit amount in minor units | `bucket_rule_set` |
| `max_transaction_credit` | INTEGER (nullable) | Maximum single credit amount in minor units | `bucket_rule_set` |
| `daily_debit_limit` | INTEGER (nullable) | Maximum total debits per calendar day in minor units | `bucket_rule_set` |
| `monthly_debit_limit` | INTEGER (nullable) | Maximum total debits per calendar month in minor units | `bucket_rule_set` |
| `daily_credit_limit` | INTEGER (nullable) | Maximum total credits per calendar day in minor units | `bucket_rule_set` |
| `monthly_credit_limit` | INTEGER (nullable) | Maximum total credits per calendar month in minor units | `bucket_rule_set` |
| `allowed_debit_origins_json` | TEXT (JSON) | JSON array of permitted origin types for debit transactions | `bucket_rule_set` |
| `allowed_credit_origins_json` | TEXT (JSON) | JSON array of permitted origin types for credit transactions | `bucket_rule_set` |
| `withdrawal_notice_days` | INTEGER (nullable) | Days' notice required before withdrawals (for notice account products) | `bucket_rule_set` |
| `maturity_date` | TEXT (nullable) | Date on which a fixed-term bucket matures | `bucket_rule_set` |
| `partial_withdrawal_json` | TEXT (nullable, JSON) | JSON configuration governing partial withdrawal rules | `bucket_rule_set` |
| `investment_window_open` | TEXT (nullable) | Start of the window during which new deposits are accepted | `bucket_rule_set` |
| `investment_window_close` | TEXT (nullable) | End of the new-deposit acceptance window | `bucket_rule_set` |
| `escrow_purpose` | TEXT (nullable) | Description of what funds are held in escrow for | `bucket_rule_set` |
| `escrow_release_condition` | TEXT (nullable) | Condition that must be met before escrowed funds can be released | `bucket_rule_set` |
| `requires_owner_auth` | INTEGER (bool) | Whether account-owner authentication is required before withdrawals | `bucket_rule_set` |
| `cooling_off_hours` | INTEGER (nullable) | Hours during which a new deposit or instruction can be cancelled without penalty | `bucket_rule_set` |
| `structure_id` | TEXT (PK/FK) | UUID uniquely identifying an interest structure | `interest_structure` (PK); `bucket_version.interest_structure_id` (opt FK), `overdraft_config.authorised_interest_id` (opt FK), `overdraft_config.unauthorised_interest_id` (opt FK) |
| `structure_type` | TEXT | Category of interest structure (e.g. TIERED, FLAT, BONUS) | `interest_structure` |
| `tiers_json` | TEXT (JSON) | JSON array of interest rate tiers, each with from/to balance and annual rate | `interest_structure` |
| `accrual_basis` | TEXT | Day-count convention for interest calculation (default ACT_365) | `interest_structure` |
| `payment_frequency` | TEXT | How often accrued interest is paid out (default MONTHLY) | `interest_structure` |
| `payment_bucket_id` | TEXT (nullable) | Bucket to which interest payments are credited; NULL = same bucket | `interest_structure` |
| `compounding` | INTEGER (bool) | Whether interest compounds (1) or is simple (0) | `interest_structure` |
| `rate_type` | TEXT | Whether the rate is FIXED or variable (VARIABLE, TRACKER, etc.) | `interest_structure` |
| `base_rate_ref` | TEXT (nullable) | Reference to an external base rate (e.g. BOE_BASE_RATE) for variable rates | `interest_structure` |
| `margin_bps` | REAL (nullable) | Margin in basis points added to the base rate for variable rate structures | `interest_structure` |
| `schedule_id` | TEXT (PK/FK) | UUID uniquely identifying a fee schedule | `fee_schedule` (PK); `bucket_version.fee_schedule_id` (opt FK) |
| `fees_json` | TEXT (JSON) | JSON array of fee definitions (type, amount, trigger condition) | `fee_schedule` |
| `authorised_limit` | INTEGER | Authorised overdraft limit in minor units | `overdraft_config` |
| `buffer_amount` | INTEGER | Informal buffer below zero before overdraft charges trigger | `overdraft_config` |
| `unauthorised_threshold` | INTEGER | Amount beyond which an overdraft is considered unauthorised | `overdraft_config` |
| `grace_period_hours` | INTEGER | Hours of grace before overdraft charges are applied | `overdraft_config` |
| `requires_credit_check` | INTEGER (bool) | Whether a credit check is required before activating the overdraft facility | `overdraft_config` |
| `credit_check_reference` | TEXT (nullable) | Reference to the credit bureau check outcome | `overdraft_config` |
| `annual_review_date` | TEXT (nullable) | Date on which the overdraft facility is next due for review | `overdraft_config` |

### 2.12 Bucket

| Element | Type | Description | Used in |
|---|---|---|---|
| `bucket_id` | TEXT (PK/FK) | UUID uniquely identifying a bucket within an account | `bucket_definition` (PK); `bucket_version` (FK), `bucket_balance` (FK), `daily_balance_snapshot` (FK), `ledger_entry` (FK) |
| `is_default` | INTEGER (bool) | Whether this bucket is the account's default (primary) bucket | `bucket_definition` |
| `bucket_name` | TEXT | Human-readable display name for the bucket | `bucket_version` |
| `bucket_status` | TEXT | Bucket lifecycle status: ACTIVE, PENDING_CLOSURE, CLOSED, or SUSPENDED | `bucket_version` |
| `type_traits_json` | TEXT (JSON) | JSON array of trait tags describing the bucket's behaviour (e.g. SAVINGS, NOTICE, ESCROW, ISA) | `bucket_version` |
| `interest_structure_id` | TEXT (nullable FK) | FK to the interest_structure governing this bucket | `bucket_version` |
| `fee_schedule_id` | TEXT (nullable FK) | FK to the fee_schedule governing this bucket | `bucket_version` |
| `overdraft_config_id` | TEXT (nullable FK) | FK to the overdraft_config for this bucket | `bucket_version` |
| `display_order` | INTEGER | Sort order for displaying this bucket within the account UI | `bucket_version` |

### 2.13 Operational / Balance

| Element | Type | Description | Used in |
|---|---|---|---|
| `state_id` | TEXT (PK) | UUID uniquely identifying an account usability state record | `account_usability_state` |
| `computed_at` | TEXT | Timestamp when the usability state was last computed by the compliance engine | `account_usability_state` |
| `usability_level` | TEXT | Computed account access level: FULL, LIMITED, INBOUND_ONLY, READ_ONLY, or BLOCKED | `account_usability_state` |
| `blocking_reasons_json` | TEXT (JSON) | JSON array of reason codes explaining any access restrictions | `account_usability_state` |
| `balance_id` | TEXT (PK) | UUID uniquely identifying a bucket balance record | `bucket_balance` |
| `current_balance` | INTEGER | Total posted balance in minor units including reserved amounts | `bucket_balance` |
| `available_balance` | INTEGER | Spendable balance in minor units (current minus reserved) | `bucket_balance` |
| `reserved_amount` | INTEGER | Amount withheld from available balance due to pending holds or instructions | `bucket_balance` |
| `accrued_interest` | INTEGER | Interest accrued but not yet paid, in minor units | `bucket_balance`, `daily_balance_snapshot` |
| `accrued_fees` | INTEGER | Fees accrued but not yet collected, in minor units | `bucket_balance` |
| `snapshot_id` | TEXT (PK) | UUID uniquely identifying a daily balance snapshot | `daily_balance_snapshot` |
| `cut_off_datetime` | TEXT | Exact timestamp of the EoD cut-off used to produce this snapshot | `daily_balance_snapshot` |
| `opening_balance` | INTEGER | Prior business day's closing balance in minor units (0 for first day) | `daily_balance_snapshot` |
| `closing_balance` | INTEGER | Balance at the EoD cut-off for this business day in minor units | `daily_balance_snapshot` |
| `credit_count` | INTEGER | Number of credit ledger entries assigned to this business day | `daily_balance_snapshot` |
| `credit_total` | INTEGER | Sum of all credit amounts for this business day in minor units | `daily_balance_snapshot` |
| `debit_count` | INTEGER | Number of debit ledger entries assigned to this business day | `daily_balance_snapshot` |
| `debit_total` | INTEGER | Sum of all debit amounts for this business day in minor units | `daily_balance_snapshot` |
| `accrued_fee` | INTEGER | Fee accrued on this business day in minor units | `daily_balance_snapshot` |
| `produced_at` | TEXT | Timestamp when this snapshot was generated | `daily_balance_snapshot` |
| `produced_by` | TEXT | ID of the service or principal that produced this snapshot | `daily_balance_snapshot` |
| `is_corrected` | INTEGER (bool) | Whether this snapshot corrects a prior snapshot for the same bucket and day | `daily_balance_snapshot` |
| `correction_of` | TEXT (nullable) | FK to the snapshot_id that this record corrects | `daily_balance_snapshot` |

### 2.14 KYC Operational

| Element | Type | Description | Used in |
|---|---|---|---|
| `trigger_event_id` | TEXT (PK/FK) | UUID uniquely identifying a KYC trigger event | `kyc_trigger_event` (PK); `kyc_record` (opt FK) |
| `rule_set_version` | TEXT | Version of the rule set evaluated when this trigger event was created | `kyc_trigger_event` |
| `source_event_id` | TEXT | ID of the business event that caused this trigger to fire | `kyc_trigger_event` |
| `source_event_type` | TEXT | Type of the source business event | `kyc_trigger_event` |
| `review_urgency` | TEXT | Urgency classification for the resulting KYC review (e.g. HIGH, STANDARD) | `kyc_trigger_event` |
| `review_types_json` | TEXT (JSON) | JSON array of review type codes required by this trigger | `kyc_trigger_event` |
| `evaluation_timestamp` | TEXT | Timestamp when the trigger rule was evaluated against the source event | `kyc_trigger_event` |
| `condition_outcomes_json` | TEXT (JSON) | JSON array recording each rule condition's evaluation result | `kyc_trigger_event` |
| `suppressed` | INTEGER (bool) | Whether this trigger event was suppressed rather than acted upon | `kyc_trigger_event` |
| `suppression_reason` | TEXT (nullable) | Reason code explaining why this event was suppressed | `kyc_trigger_event` |
| `kyc_record_id` | TEXT (PK/FK) | UUID uniquely identifying a KYC review record | `kyc_record` (PK); `kyc_check` (FK), `kyc_document` (FK) |
| `review_type` | TEXT | Category of KYC review: INITIAL, PERIODIC, TRIGGERED, or ENHANCED | `kyc_record` |
| `initiated_at` | TEXT | Timestamp when the review was opened | `kyc_record` |
| `completed_at` | TEXT (nullable) | Timestamp when the review was closed with a final outcome | `kyc_record` |
| `outcome` | TEXT | Review or check outcome (e.g. IN_PROGRESS, PASSED, FAILED, REFERRED; PASS, FAIL, REFER, UNABLE_TO_CHECK for checks) | `kyc_record`, `kyc_check` |
| `outcome_reason` | TEXT (nullable) | Human-readable explanation of the review outcome | `kyc_record` |
| `verification_level` | TEXT (nullable) | KYC assurance level achieved (e.g. STANDARD, ENHANCED) | `kyc_record` |
| `review_method` | TEXT | How the review was conducted: MANUAL or AUTOMATED | `kyc_record` |
| `reviewer_id` | TEXT (nullable) | ID of the human reviewer or automated service that completed the review | `kyc_record` |
| `next_review_due` | TEXT (nullable) | Date by which the next periodic review must be completed | `kyc_record` |
| `notes` | TEXT (nullable) | Free-text notes recorded during the review | `kyc_record` |
| `check_id` | TEXT (PK) | UUID uniquely identifying a KYC check | `kyc_check` |
| `check_type` | TEXT | Type of verification check (e.g. ID_VERIFICATION, SANCTIONS_SCREENING, PEP_SCREENING) | `kyc_check` |
| `provider` | TEXT (nullable) | Name of the third-party provider that performed the check | `kyc_check` |
| `outcome_detail` | TEXT (nullable) | Detailed outcome or failure reason from the check provider | `kyc_check` |
| `performed_at` | TEXT (nullable) | Timestamp when the check was performed | `kyc_check` |
| `document_id` | TEXT (PK) | UUID uniquely identifying a KYC document record | `kyc_document` |
| `document_type` | TEXT | Type of document (e.g. PASSPORT, DRIVING_LICENCE, UTILITY_BILL) | `kyc_document` |
| `issuing_country` | TEXT | ISO 3166-1 alpha-2 code of the country that issued the document | `kyc_document` |
| `issue_date` | TEXT (nullable) | Date the document was issued | `kyc_document` |
| `expiry_date` | TEXT (nullable) | Date the document expires | `kyc_document` |
| `is_certified` | INTEGER (bool) | Whether a certified copy of the document was submitted | `kyc_document` |
| `storage_reference` | TEXT | Reference to where the document image or data is stored (e.g. object store key) | `kyc_document` |
| `submitted_at` | TEXT | Timestamp when the document was submitted for review | `kyc_document` |

### 2.15 Ledger

| Element | Type | Description | Used in |
|---|---|---|---|
| `transaction_id` | TEXT (PK/FK) | UUID uniquely identifying a transaction record | `transaction_record` (PK); `ledger_entry` (FK) |
| `instruction_id` | TEXT (nullable) | Reference to the originating payment instruction (e.g. FPS message ID) | `transaction_record` |
| `initiated_by` | TEXT | ID of the principal or service that initiated the transaction | `transaction_record` |
| `initiated_at` | TEXT | Timestamp when the transaction was initiated | `transaction_record` |
| `settled_at` | TEXT (nullable) | Timestamp when the transaction settled | `transaction_record` |
| `entry_id` | TEXT (PK) | UUID uniquely identifying a ledger entry | `ledger_entry` (PK); `ledger_entry.related_entry_id`, `ledger_entry.reversal_entry_id` (self-refs); `fx_conversion_request.debit_entry_id`, `.credit_entry_id`, `.fee_entry_id`; `sweep_execution.debit_entry_id`, `.credit_entry_id` |
| `entry_type` | TEXT | Whether this entry is a DEBIT or CREDIT | `ledger_entry` |
| `principal_id` | TEXT | ID of the user or service that authorised this ledger posting | `ledger_entry` |
| `balance_before` | INTEGER | Bucket balance in minor units immediately before this entry was posted | `ledger_entry` |
| `balance_after` | INTEGER | Bucket balance in minor units immediately after this entry was posted | `ledger_entry` |
| `value_date` | TEXT | Accounting value date for this ledger entry | `ledger_entry` |
| `booking_datetime` | TEXT | Timestamp when this entry was booked (posted) to the ledger | `ledger_entry` |
| `narrative` | TEXT | Human-readable description of this ledger entry | `ledger_entry` |
| `payment_reference` | TEXT (nullable) | Payment reference from the originating instruction | `ledger_entry` |
| `related_entry_id` | TEXT (nullable) | FK to the symmetric entry in a transfer (e.g. the CREDIT paired with this DEBIT) | `ledger_entry` |
| `sweep_execution_id` | TEXT (nullable) | FK to the sweep execution that generated this entry | `ledger_entry` |
| `is_reversed` | INTEGER (bool) | Whether this entry has been reversed by a subsequent reversal entry | `ledger_entry` |
| `reversal_entry_id` | TEXT (nullable) | FK to the reversal ledger entry, if this entry was reversed | `ledger_entry` |

### 2.16 FX

| Element | Type | Description | Used in |
|---|---|---|---|
| `rate_id` | TEXT (PK/FK) | UUID uniquely identifying an FX rate record | `fx_rate_record` (PK); `fx_conversion_request.rate_record_id` (opt FK) |
| `base_currency` | TEXT | ISO 4217 code of the base currency in the exchange rate pair | `fx_rate_record` |
| `quote_currency` | TEXT | ISO 4217 code of the quote currency in the exchange rate pair | `fx_rate_record` |
| `mid_rate` | REAL | Mid-market exchange rate (base/quote) | `fx_rate_record`, `fx_conversion_request` (quoted_mid_rate) |
| `buy_rate` | REAL | Rate at which the institution buys the base currency | `fx_rate_record` |
| `sell_rate` | REAL | Rate at which the institution sells the base currency | `fx_rate_record` |
| `spread_bps` | REAL | Spread between buy and sell rates in basis points | `fx_rate_record`, `fx_conversion_request` (quoted_spread_bps) |
| `source` | TEXT | Name of the market data provider that published this rate | `fx_rate_record` |
| `source_reference` | TEXT (nullable) | Provider-assigned reference for this rate record | `fx_rate_record` |
| `valid_from` | TEXT | Start of the validity window for this rate | `fx_rate_record`, `fx_conversion_request` (rate_valid_from) |
| `valid_to` | TEXT | End of the validity window for this rate | `fx_rate_record`, `fx_conversion_request` (rate_valid_to) |
| `request_id` | TEXT (PK) | UUID uniquely identifying an FX conversion request | `fx_conversion_request` |
| `triggering_instruction` | TEXT | ID of the instruction that initiated this conversion request | `fx_conversion_request` |
| `instruction_type` | TEXT | Type of instruction that triggered this conversion (e.g. STANDING_ORDER, SWEEP) | `fx_conversion_request` |
| `source_currency` | TEXT | ISO 4217 code of the source bucket's currency | `fx_conversion_request`, `sweep_execution` |
| `target_currency` | TEXT | ISO 4217 code of the target bucket's currency | `fx_conversion_request`, `sweep_execution` |
| `fixed_side` | TEXT | Which side of the conversion has its amount fixed: SOURCE or TARGET | `fx_conversion_request` |
| `applied_rate` | REAL (nullable) | The exchange rate actually applied to execute the conversion | `fx_conversion_request` |
| `fee_currency` | TEXT (nullable) | Currency of the FX conversion fee | `fx_conversion_request` |
| `fee_entry_id` | TEXT (nullable) | FK to the ledger entry representing the FX conversion fee | `fx_conversion_request` |
| `quote_presented_at` | TEXT (nullable) | Timestamp when the rate quote was presented | `fx_conversion_request` |
| `quote_accepted_at` | TEXT (nullable) | Timestamp when the rate quote was accepted | `fx_conversion_request` |
| `quote_rejected_at` | TEXT (nullable) | Timestamp when the rate quote was rejected | `fx_conversion_request` |
| `quote_expired_at` | TEXT (nullable) | Timestamp when the rate quote expired without acceptance | `fx_conversion_request` |

### 2.17 Sweep

| Element | Type | Description | Used in |
|---|---|---|---|
| `policy_name` | TEXT | Human-readable name of the sweep policy | `sweep_policy` |
| `algorithm_reference` | TEXT | Identifier of the algorithm that implements this sweep policy | `sweep_policy` |
| `configurable_parameters_json` | TEXT (JSON) | JSON array of parameter definitions that can be set per sweep rule | `sweep_policy` |
| `applicable_traits_json` | TEXT (JSON) | JSON array of bucket trait tags that this sweep policy applies to | `sweep_policy` |
| `rule_name` | TEXT | Human-readable display name for the sweep rule | `sweep_rule_definition` |
| `rule_type` | TEXT | Category of sweep rule: EXPLICIT (manually configured) or POLICY_DRIVEN | `sweep_rule_definition` |
| `is_active` | INTEGER (bool) | Whether this sweep rule is currently enabled | `sweep_rule_definition` |
| `priority` | INTEGER | Execution order among rules; lower number = higher priority | `sweep_rule_definition` |
| `trigger` | TEXT (nullable) | Event that activates the sweep: EOD, BALANCE_THRESHOLD, SCHEDULE, or MANUAL | `sweep_rule_definition` |
| `amount_type` | TEXT (nullable) | How the sweep amount is calculated: FIXED, FULL_BALANCE, EXCESS_ABOVE, or TO_TARGET_BALANCE | `sweep_rule_definition` |
| `fixed_amount_minor` | INTEGER (nullable) | Fixed amount in minor units for FIXED sweep type or the fixed side of an FX conversion | `sweep_rule_definition`, `fx_conversion_request` |
| `threshold_amount_minor` | INTEGER (nullable) | Balance threshold in minor units above which excess is swept (EXCESS_ABOVE type) | `sweep_rule_definition` |
| `target_balance_minor` | INTEGER (nullable) | Target balance in minor units to maintain after the sweep (TO_TARGET_BALANCE type) | `sweep_rule_definition` |
| `schedule` | TEXT (nullable) | Cron expression or schedule definition for SCHEDULE-triggered sweeps | `sweep_rule_definition` |
| `policy_parameters_json` | TEXT (nullable, JSON) | JSON parameters passed to the sweep policy algorithm | `sweep_rule_definition` |
| `max_single_sweep_minor` | INTEGER (nullable) | Upper clamp: maximum amount swept in a single execution | `sweep_rule_definition` |
| `min_single_sweep_minor` | INTEGER (nullable) | Lower threshold: if calculated amount is below this, the sweep is skipped | `sweep_rule_definition` |
| `execution_id` | TEXT (PK) | UUID uniquely identifying a sweep execution attempt | `sweep_execution` |
| `rule_vt_from` | TEXT | The `vt_from` of the sweep rule at time of execution; enables historical rule traceability | `sweep_execution` |
| `trigger_type` | TEXT | How the sweep was triggered: EOD, BALANCE_THRESHOLD, SCHEDULE, or MANUAL | `sweep_execution` |
| `trigger_context_json` | TEXT (nullable, JSON) | Contextual data about the trigger (e.g. `{"business_day":"2026-03-07"}` for EOD sweeps) | `sweep_execution` |
| `policy_rationale` | TEXT (nullable) | Explanation from the policy algorithm of why this sweep was executed | `sweep_execution` |
| `sweep_amount_minor` | INTEGER | Amount actually swept in minor units (0 for SKIPPED executions) | `sweep_execution` |
| `skip_reason` | TEXT (nullable) | Reason code explaining why the sweep was skipped | `sweep_execution` |
| `failure_reason` | TEXT (nullable) | Reason code explaining why the sweep failed | `sweep_execution` |
