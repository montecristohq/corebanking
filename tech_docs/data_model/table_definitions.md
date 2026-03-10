# Table Definitions

This document lists every table in the corebanking SQLite schema, grouped by domain. All monetary amounts are stored as `INTEGER` in the currency's minor units. All timestamps are stored as `TEXT` in RFC3339Nano UTC format. All UUIDs are stored as `TEXT`. JSON arrays/objects are stored as `TEXT`. Booleans are stored as `INTEGER` (0/1).

SQLite pragmas applied at startup:

```sql
PRAGMA journal_mode = WAL;
PRAGMA foreign_keys = ON;
PRAGMA synchronous   = NORMAL;
```

---

## Reference Data

### `address`

**Purpose**: Stores physical and postal addresses, bi-temporally versioned.

**Design notes**: Bi-temporal (vt_from/vt_to + st_from/st_to). Each row is a distinct temporal slice of an address fact. Chain-hashed for tamper detection.

```sql
CREATE TABLE IF NOT EXISTS address (
    address_id        TEXT PRIMARY KEY,
    vt_from           TEXT NOT NULL,
    vt_to             TEXT,
    st_from           TEXT NOT NULL,
    st_to             TEXT,
    recorded_by       TEXT NOT NULL,
    record_reason     TEXT NOT NULL,
    address_type      TEXT NOT NULL,
    line_1            TEXT NOT NULL,
    line_2            TEXT,
    line_3            TEXT,
    city              TEXT NOT NULL,
    region            TEXT,
    postal_code       TEXT,
    country           TEXT NOT NULL,
    jurisdiction_code TEXT NOT NULL,
    is_verified       INTEGER NOT NULL DEFAULT 0,
    verified_at       TEXT,
    verified_by       TEXT,
    chain_token       TEXT NOT NULL DEFAULT ''
);
```

---

### `identity`

**Purpose**: Immutable anchor record for a person or legal entity. Created once; all mutable facts live in versioned child tables.

**Design notes**: Immutable once written. Identity type (NATURAL_PERSON / LEGAL_ENTITY) is fixed at creation.

```sql
CREATE TABLE IF NOT EXISTS identity (
    identity_id   TEXT PRIMARY KEY,
    identity_type TEXT NOT NULL,
    created_at    TEXT NOT NULL,
    created_by    TEXT NOT NULL
);
```

---

### `identity_version`

**Purpose**: Bi-temporal versioning of mutable identity attributes (name, contact details).

**Design notes**: Bi-temporal. The current version has `vt_to IS NULL AND st_to IS NULL`. Chain-hashed.

```sql
CREATE TABLE IF NOT EXISTS identity_version (
    version_id    TEXT PRIMARY KEY,
    identity_id   TEXT NOT NULL REFERENCES identity(identity_id),
    vt_from       TEXT NOT NULL,
    vt_to         TEXT,
    st_from       TEXT NOT NULL,
    st_to         TEXT,
    recorded_by   TEXT NOT NULL,
    record_reason TEXT NOT NULL,
    legal_name    TEXT NOT NULL,
    display_name  TEXT,
    contact_email TEXT,
    contact_phone TEXT,
    chain_token   TEXT NOT NULL
);
```

---

### `identity_risk_version`

**Purpose**: Bi-temporal versioning of an identity's AML/KYC risk classification.

**Design notes**: Bi-temporal. Separate from identity_version to allow independent update cadence. Chain-hashed.

```sql
CREATE TABLE IF NOT EXISTS identity_risk_version (
    risk_version_id      TEXT PRIMARY KEY,
    identity_id          TEXT NOT NULL REFERENCES identity(identity_id),
    vt_from              TEXT NOT NULL,
    vt_to                TEXT,
    st_from              TEXT NOT NULL,
    st_to                TEXT,
    recorded_by          TEXT NOT NULL,
    record_reason        TEXT NOT NULL,
    risk_classification  TEXT NOT NULL,
    classification_basis TEXT NOT NULL,
    review_source        TEXT,
    chain_token          TEXT NOT NULL
);
```

---

### `tax_identifier`

**Purpose**: Bi-temporal record of tax identifiers (e.g. TIN, VAT number) per identity and jurisdiction.

**Design notes**: Bi-temporal. Multiple identifiers per identity are allowed across different jurisdictions or types.

```sql
CREATE TABLE IF NOT EXISTS tax_identifier (
    tax_id            TEXT PRIMARY KEY,
    identity_id       TEXT NOT NULL REFERENCES identity(identity_id),
    vt_from           TEXT NOT NULL,
    vt_to             TEXT,
    st_from           TEXT NOT NULL,
    st_to             TEXT,
    recorded_by       TEXT NOT NULL,
    record_reason     TEXT NOT NULL,
    jurisdiction_code TEXT NOT NULL,
    identifier_type   TEXT NOT NULL,
    identifier_value  TEXT NOT NULL,
    is_primary        INTEGER NOT NULL DEFAULT 0
);
```

---

### `identity_address`

**Purpose**: Bi-temporal link table associating identities with addresses and assigning each link a role (PRIMARY, SECONDARY, etc.).

**Design notes**: Bi-temporal. Decouples address records from identity records, allowing an address to be shared or reused.

```sql
CREATE TABLE IF NOT EXISTS identity_address (
    link_id                TEXT PRIMARY KEY,
    identity_id            TEXT NOT NULL REFERENCES identity(identity_id),
    address_id             TEXT NOT NULL REFERENCES address(address_id),
    vt_from                TEXT NOT NULL,
    vt_to                  TEXT,
    st_from                TEXT NOT NULL,
    st_to                  TEXT,
    recorded_by            TEXT NOT NULL,
    record_reason          TEXT NOT NULL,
    role                   TEXT NOT NULL,
    is_jurisdiction_active INTEGER NOT NULL DEFAULT 1
);
```

---

## KYC Rule Sets

### `kyc_jurisdiction_rule_set`

**Purpose**: Defines the KYC requirements applicable in a given jurisdiction, optionally filtered by identity type, with an effective date range.

**Design notes**: System-time only (effective_from/effective_to are business validity, not bi-temporal columns). Immutable once published.

```sql
CREATE TABLE IF NOT EXISTS kyc_jurisdiction_rule_set (
    rule_set_id          TEXT PRIMARY KEY,
    jurisdiction_code    TEXT NOT NULL,
    identity_type        TEXT,
    version              TEXT NOT NULL,
    effective_from       TEXT NOT NULL,
    effective_to         TEXT,
    requirements_json    TEXT NOT NULL DEFAULT '[]',
    review_period_months INTEGER NOT NULL DEFAULT 12,
    description          TEXT NOT NULL,
    regulatory_basis     TEXT NOT NULL,
    created_by           TEXT NOT NULL,
    created_at           TEXT NOT NULL
);
```

---

### `kyc_trigger_rule_set`

**Purpose**: Defines the rules that cause KYC reviews to be triggered from business events.

**Design notes**: System-time only (effective_from/effective_to). Immutable once published. Rules encoded as JSON.

```sql
CREATE TABLE IF NOT EXISTS kyc_trigger_rule_set (
    rule_set_id      TEXT PRIMARY KEY,
    version          TEXT NOT NULL,
    effective_from   TEXT NOT NULL,
    effective_to     TEXT,
    rules_json       TEXT NOT NULL DEFAULT '[]',
    description      TEXT NOT NULL,
    regulatory_basis TEXT,
    created_by       TEXT NOT NULL,
    created_at       TEXT NOT NULL
);
```

---

## Account Reference

### `end_of_day_config`

**Purpose**: Bi-temporal configuration for end-of-day cut-off times and business day calendars.

**Design notes**: Bi-temporal. Governs when the business day rolls over for each account or product.

```sql
CREATE TABLE IF NOT EXISTS end_of_day_config (
    config_id              TEXT PRIMARY KEY,
    vt_from                TEXT NOT NULL,
    vt_to                  TEXT,
    st_from                TEXT NOT NULL,
    st_to                  TEXT,
    recorded_by            TEXT NOT NULL,
    record_reason          TEXT NOT NULL,
    config_name            TEXT NOT NULL,
    cut_off_time           TEXT NOT NULL,
    cut_off_timezone       TEXT NOT NULL,
    cut_off_basis          TEXT NOT NULL DEFAULT 'CALENDAR_DAY',
    business_day_calendar  TEXT,
    description            TEXT NOT NULL
);
```

---

### `account`

**Purpose**: Immutable anchor record for a Multi-Bucket Account. Stores the ownership type (SOLE, JOINT, MULTIPLE); the actual owner identities are recorded in `account_owner`.

**Design notes**: Immutable once written (except `default_bucket_id`, which is set once after bucket creation). No FK constraint on `default_bucket_id` by design to avoid a circular dependency with `bucket_definition`. Owner identity links are managed through `account_owner`, not stored directly on this table.

```sql
CREATE TABLE IF NOT EXISTS account (
    account_id        TEXT PRIMARY KEY,
    ownership_type    TEXT NOT NULL DEFAULT 'SOLE',  -- SOLE | JOINT | MULTIPLE
    default_bucket_id TEXT NOT NULL DEFAULT '',
    opened_at         TEXT NOT NULL,
    created_at        TEXT NOT NULL,
    created_by        TEXT NOT NULL
);
```

---

### `account_version`

**Purpose**: Bi-temporal versioning of mutable account attributes (name, status, product code, address). Also records the residual funds destination on closure.

**Design notes**: Bi-temporal. The current version has `vt_to IS NULL AND st_to IS NULL`. Chain-hashed. `sweep_optimise` is set during EoD sweep optimisation. `residual_funds_account_id` is set (non-null) only on the CLOSED version to record where any remaining funds should be directed.

```sql
CREATE TABLE IF NOT EXISTS account_version (
    version_id                TEXT PRIMARY KEY,
    account_id                TEXT NOT NULL REFERENCES account(account_id),
    vt_from                   TEXT NOT NULL,
    vt_to                     TEXT,
    st_from                   TEXT NOT NULL,
    st_to                     TEXT,
    recorded_by               TEXT NOT NULL,
    record_reason             TEXT NOT NULL,
    account_name              TEXT NOT NULL,
    account_status            TEXT NOT NULL,
    address_id                TEXT REFERENCES address(address_id),
    product_code              TEXT NOT NULL,
    eod_config_id             TEXT,
    sweep_optimise            INTEGER NOT NULL DEFAULT 0,
    closed_at                 TEXT,
    residual_funds_account_id TEXT,
    chain_token               TEXT NOT NULL
);
```

---

### `account_owner`

**Purpose**: System-time versioned record of each owner of an account. One row per owner per active ownership period. Supports SOLE (1 owner), JOINT (2 owners), and MULTIPLE (N ≥ 1, mutable) ownership models.

**Design notes**: System-time only (st_from/st_to). The current (active) owner records have `st_to IS NULL`. When an owner is removed, `st_to` is set on their record and the removal metadata is written in place. Stores both the requesting owner (`remove_initiated_by_owner`) and the executing principal (`removed_by`) for full audit trail. `add_initiated_by_owner` is empty for the initial owners at account opening (system-initiated).

```sql
CREATE TABLE IF NOT EXISTS account_owner (
    owner_record_id           TEXT PRIMARY KEY,
    account_id                TEXT NOT NULL REFERENCES account(account_id),
    identity_id               TEXT NOT NULL REFERENCES identity(identity_id),
    st_from                   TEXT NOT NULL,
    st_to                     TEXT,
    add_initiated_by_owner    TEXT NOT NULL,
    added_by                  TEXT NOT NULL,
    add_reason                TEXT NOT NULL DEFAULT '',
    remove_initiated_by_owner TEXT,
    removed_by                TEXT,
    remove_reason             TEXT
);
```

---

### `external_identifier`

**Purpose**: Bi-temporal record of external payment identifiers (e.g. IBAN, sort code + account number) associated with an account.

**Design notes**: Bi-temporal. Supports multiple schemes and a primary flag.

```sql
CREATE TABLE IF NOT EXISTS external_identifier (
    identifier_id    TEXT PRIMARY KEY,
    account_id       TEXT NOT NULL REFERENCES account(account_id),
    vt_from          TEXT NOT NULL,
    vt_to            TEXT,
    st_from          TEXT NOT NULL,
    st_to            TEXT,
    recorded_by      TEXT NOT NULL,
    record_reason    TEXT NOT NULL,
    scheme           TEXT NOT NULL,
    identifiers_json TEXT NOT NULL DEFAULT '{}',
    is_primary       INTEGER NOT NULL DEFAULT 0
);
```

---

### `standing_order`

**Purpose**: Bi-temporal record of a standing payment instruction from an account to an external payee.

**Design notes**: Bi-temporal. Amount is stored in minor units. Supports FX processing flag.

```sql
CREATE TABLE IF NOT EXISTS standing_order (
    order_id               TEXT PRIMARY KEY,
    account_id             TEXT NOT NULL REFERENCES account(account_id),
    vt_from                TEXT NOT NULL,
    vt_to                  TEXT,
    st_from                TEXT NOT NULL,
    st_to                  TEXT,
    recorded_by            TEXT NOT NULL,
    record_reason          TEXT NOT NULL,
    payee_identifier_json  TEXT NOT NULL DEFAULT '{}',
    amount_minor           INTEGER NOT NULL,
    currency               TEXT NOT NULL,
    frequency              TEXT NOT NULL,
    first_payment          TEXT NOT NULL,
    last_payment           TEXT,
    reference              TEXT,
    fx_process             TEXT
);
```

---

### `direct_debit_mandate`

**Purpose**: Bi-temporal record of a direct debit mandate authorising a creditor to pull funds from an account.

**Design notes**: Bi-temporal. Optional cap on the maximum amount per collection.

```sql
CREATE TABLE IF NOT EXISTS direct_debit_mandate (
    mandate_id         TEXT PRIMARY KEY,
    account_id         TEXT NOT NULL REFERENCES account(account_id),
    vt_from            TEXT NOT NULL,
    vt_to              TEXT,
    st_from            TEXT NOT NULL,
    st_to              TEXT,
    recorded_by        TEXT NOT NULL,
    record_reason      TEXT NOT NULL,
    creditor_name      TEXT NOT NULL,
    creditor_scheme_id TEXT NOT NULL,
    mandate_reference  TEXT NOT NULL,
    max_amount_minor   INTEGER,
    currency           TEXT NOT NULL
);
```

---

## Bucket Reference

### `bucket_rule_set`

**Purpose**: Immutable rule configuration governing balance limits, transaction limits, allowed origins, withdrawal notice, maturity, escrow, and cooling-off periods for a bucket.

**Design notes**: Immutable once written. Referenced by `bucket_version`. All monetary limits in minor units.

```sql
CREATE TABLE IF NOT EXISTS bucket_rule_set (
    rule_set_id                  TEXT PRIMARY KEY,
    created_at                   TEXT NOT NULL,
    created_by                   TEXT NOT NULL,
    description                  TEXT NOT NULL,
    min_balance                  INTEGER,
    max_balance                  INTEGER,
    min_transaction_debit        INTEGER,
    max_transaction_debit        INTEGER,
    min_transaction_credit       INTEGER,
    max_transaction_credit       INTEGER,
    daily_debit_limit            INTEGER,
    monthly_debit_limit          INTEGER,
    daily_credit_limit           INTEGER,
    monthly_credit_limit         INTEGER,
    allowed_debit_origins_json   TEXT NOT NULL DEFAULT '[]',
    allowed_credit_origins_json  TEXT NOT NULL DEFAULT '[]',
    withdrawal_notice_days       INTEGER,
    maturity_date                TEXT,
    partial_withdrawal_json      TEXT,
    investment_window_open       TEXT,
    investment_window_close      TEXT,
    escrow_purpose               TEXT,
    escrow_release_condition     TEXT,
    requires_owner_auth          INTEGER NOT NULL DEFAULT 0,
    cooling_off_hours            INTEGER
);
```

---

### `interest_structure`

**Purpose**: Immutable definition of how interest accrues and is paid on a bucket (tiered rates, compounding, payment bucket target).

**Design notes**: Immutable once written. Tiers stored as JSON. Effective date range (not bi-temporal).

```sql
CREATE TABLE IF NOT EXISTS interest_structure (
    structure_id      TEXT PRIMARY KEY,
    created_at        TEXT NOT NULL,
    created_by        TEXT NOT NULL,
    description       TEXT NOT NULL,
    structure_type    TEXT NOT NULL,
    tiers_json        TEXT NOT NULL DEFAULT '[]',
    accrual_basis     TEXT NOT NULL DEFAULT 'ACT_365',
    payment_frequency TEXT NOT NULL DEFAULT 'MONTHLY',
    payment_bucket_id TEXT,
    compounding       INTEGER NOT NULL DEFAULT 0,
    rate_type         TEXT NOT NULL DEFAULT 'FIXED',
    base_rate_ref     TEXT,
    margin_bps        REAL,
    effective_from    TEXT NOT NULL,
    effective_to      TEXT
);
```

---

### `fee_schedule`

**Purpose**: Immutable schedule of fees applicable to a bucket (e.g. monthly maintenance fee, transaction fee).

**Design notes**: Immutable once written. Fees stored as JSON array. Effective date range.

```sql
CREATE TABLE IF NOT EXISTS fee_schedule (
    schedule_id    TEXT PRIMARY KEY,
    created_at     TEXT NOT NULL,
    created_by     TEXT NOT NULL,
    description    TEXT NOT NULL,
    fees_json      TEXT NOT NULL DEFAULT '[]',
    effective_from TEXT NOT NULL,
    effective_to   TEXT
);
```

---

### `overdraft_config`

**Purpose**: Immutable overdraft facility configuration for a bucket, including authorised limit, buffer, grace period, and linked interest structures.

**Design notes**: Immutable once written. Monetary fields in minor units.

```sql
CREATE TABLE IF NOT EXISTS overdraft_config (
    config_id               TEXT PRIMARY KEY,
    created_at              TEXT NOT NULL,
    created_by              TEXT NOT NULL,
    description             TEXT NOT NULL,
    authorised_limit        INTEGER NOT NULL DEFAULT 0,
    buffer_amount           INTEGER NOT NULL DEFAULT 0,
    unauthorised_threshold  INTEGER NOT NULL DEFAULT 0,
    grace_period_hours      INTEGER NOT NULL DEFAULT 0,
    authorised_interest_id  TEXT,
    unauthorised_interest_id TEXT,
    requires_credit_check   INTEGER NOT NULL DEFAULT 0,
    credit_check_reference  TEXT,
    annual_review_date      TEXT
);
```

---

### `bucket_definition`

**Purpose**: Immutable anchor record for a bucket within an account, specifying currency and whether it is the default bucket.

**Design notes**: Immutable once written. One row per bucket. FK to `account`.

```sql
CREATE TABLE IF NOT EXISTS bucket_definition (
    bucket_id  TEXT PRIMARY KEY,
    account_id TEXT NOT NULL REFERENCES account(account_id),
    currency   TEXT NOT NULL,
    is_default INTEGER NOT NULL DEFAULT 0,
    opened_at  TEXT NOT NULL,
    created_at TEXT NOT NULL,
    created_by TEXT NOT NULL
);
```

---

### `bucket_version`

**Purpose**: Bi-temporal versioning of mutable bucket attributes (name, status, rule set, interest structure, fee schedule, overdraft config).

**Design notes**: Bi-temporal. The current version has `vt_to IS NULL AND st_to IS NULL`. Chain-hashed.

```sql
CREATE TABLE IF NOT EXISTS bucket_version (
    version_id            TEXT PRIMARY KEY,
    bucket_id             TEXT NOT NULL REFERENCES bucket_definition(bucket_id),
    vt_from               TEXT NOT NULL,
    vt_to                 TEXT,
    st_from               TEXT NOT NULL,
    st_to                 TEXT,
    recorded_by           TEXT NOT NULL,
    record_reason         TEXT NOT NULL,
    bucket_name           TEXT NOT NULL,
    bucket_status         TEXT NOT NULL,
    type_traits_json      TEXT NOT NULL DEFAULT '[]',
    rule_set_id           TEXT NOT NULL REFERENCES bucket_rule_set(rule_set_id),
    interest_structure_id TEXT,
    fee_schedule_id       TEXT,
    overdraft_config_id   TEXT,
    display_order         INTEGER NOT NULL DEFAULT 0,
    chain_token           TEXT NOT NULL
);
```

---

## Operational

### `account_usability_state`

**Purpose**: System-time versioned record of the computed usability level for an account (e.g. FULL, BLOCKED), updated by the compliance engine.

**Design notes**: System-time only (st_from/st_to). The current record has `st_to IS NULL`. Updated atomically by closing the previous row and inserting a new one.

```sql
CREATE TABLE IF NOT EXISTS account_usability_state (
    state_id              TEXT PRIMARY KEY,
    account_id            TEXT NOT NULL REFERENCES account(account_id),
    computed_at           TEXT NOT NULL,
    usability_level       TEXT NOT NULL,
    blocking_reasons_json TEXT NOT NULL DEFAULT '[]',
    st_from               TEXT NOT NULL,
    st_to                 TEXT
);
```

---

### `bucket_balance`

**Purpose**: System-time versioned running balance for a bucket. The current balance has `st_to IS NULL`.

**Design notes**: System-time only. Each transaction closes the current row and inserts a new one atomically. All amounts in minor units.

```sql
CREATE TABLE IF NOT EXISTS bucket_balance (
    balance_id        TEXT PRIMARY KEY,
    bucket_id         TEXT NOT NULL REFERENCES bucket_definition(bucket_id),
    account_id        TEXT NOT NULL REFERENCES account(account_id),
    st_from           TEXT NOT NULL,
    st_to             TEXT,
    current_balance   INTEGER NOT NULL DEFAULT 0,
    available_balance INTEGER NOT NULL DEFAULT 0,
    reserved_amount   INTEGER NOT NULL DEFAULT 0,
    accrued_interest  INTEGER NOT NULL DEFAULT 0,
    accrued_fees      INTEGER NOT NULL DEFAULT 0,
    currency          TEXT NOT NULL
);
```

---

### `daily_balance_snapshot`

**Purpose**: Immutable end-of-day summary for a bucket on a business day, including opening/closing balances and credit/debit totals.

**Design notes**: Immutable once written (corrections produce a new row with `is_corrected=1`). Unique constraint on `(bucket_id, business_day, is_corrected)`.

```sql
CREATE TABLE IF NOT EXISTS daily_balance_snapshot (
    snapshot_id      TEXT PRIMARY KEY,
    bucket_id        TEXT NOT NULL REFERENCES bucket_definition(bucket_id),
    account_id       TEXT NOT NULL REFERENCES account(account_id),
    business_day     TEXT NOT NULL,
    eod_config_id    TEXT NOT NULL,
    cut_off_datetime TEXT NOT NULL,
    opening_balance  INTEGER NOT NULL DEFAULT 0,
    closing_balance  INTEGER NOT NULL DEFAULT 0,
    credit_count     INTEGER NOT NULL DEFAULT 0,
    credit_total     INTEGER NOT NULL DEFAULT 0,
    debit_count      INTEGER NOT NULL DEFAULT 0,
    debit_total      INTEGER NOT NULL DEFAULT 0,
    accrued_interest INTEGER NOT NULL DEFAULT 0,
    accrued_fee      INTEGER NOT NULL DEFAULT 0,
    currency         TEXT NOT NULL,
    produced_at      TEXT NOT NULL,
    produced_by      TEXT NOT NULL,
    is_corrected     INTEGER NOT NULL DEFAULT 0,
    correction_of    TEXT,
    st_from          TEXT NOT NULL,
    UNIQUE(bucket_id, business_day, is_corrected)
);
```

---

## KYC Operational

### `kyc_trigger_event`

**Purpose**: Records a single evaluated KYC trigger rule firing from a source business event.

**Design notes**: System-time only (st_from). Unique on `(source_event_id, rule_id)` to prevent duplicate processing.

```sql
CREATE TABLE IF NOT EXISTS kyc_trigger_event (
    trigger_event_id        TEXT PRIMARY KEY,
    rule_id                 TEXT NOT NULL,
    rule_set_version        TEXT NOT NULL,
    source_event_id         TEXT NOT NULL,
    source_event_type       TEXT NOT NULL,
    identity_id             TEXT NOT NULL REFERENCES identity(identity_id),
    account_id              TEXT,
    jurisdiction_code       TEXT NOT NULL,
    review_urgency          TEXT NOT NULL,
    review_types_json       TEXT NOT NULL DEFAULT '[]',
    evaluation_timestamp    TEXT NOT NULL,
    condition_outcomes_json TEXT NOT NULL DEFAULT '[]',
    suppressed              INTEGER NOT NULL DEFAULT 0,
    suppression_reason      TEXT,
    st_from                 TEXT NOT NULL,
    UNIQUE(source_event_id, rule_id)
);
```

---

### `kyc_record`

**Purpose**: Represents a single KYC review process for an identity in a jurisdiction, tracking outcome from initiation to completion.

**Design notes**: System-time only (st_from). Outcome field is updated in place as the review progresses.

```sql
CREATE TABLE IF NOT EXISTS kyc_record (
    kyc_record_id      TEXT PRIMARY KEY,
    identity_id        TEXT NOT NULL REFERENCES identity(identity_id),
    jurisdiction_code  TEXT NOT NULL,
    rule_set_id        TEXT NOT NULL,
    review_type        TEXT NOT NULL,
    trigger_event_id   TEXT,
    initiated_at       TEXT NOT NULL,
    completed_at       TEXT,
    outcome            TEXT NOT NULL DEFAULT 'IN_PROGRESS',
    outcome_reason     TEXT,
    verification_level TEXT,
    review_method      TEXT NOT NULL DEFAULT 'MANUAL',
    reviewer_id        TEXT,
    next_review_due    TEXT,
    notes              TEXT,
    st_from            TEXT NOT NULL
);
```

---

### `kyc_check`

**Purpose**: Records the outcome of an individual check performed as part of a KYC review (e.g. identity verification, sanctions screening).

**Design notes**: System-time only (st_from). Immutable once written. Child of `kyc_record`.

```sql
CREATE TABLE IF NOT EXISTS kyc_check (
    check_id           TEXT PRIMARY KEY,
    kyc_record_id      TEXT NOT NULL REFERENCES kyc_record(kyc_record_id),
    requirement_id     TEXT NOT NULL,
    check_type         TEXT NOT NULL,
    provider           TEXT,
    provider_reference TEXT,
    outcome            TEXT NOT NULL,
    outcome_detail     TEXT,
    performed_at       TEXT,
    st_from            TEXT NOT NULL
);
```

---

### `kyc_document`

**Purpose**: Records a document submitted as evidence within a KYC review.

**Design notes**: System-time only (st_from). Stores a storage reference rather than document content. Immutable once written.

```sql
CREATE TABLE IF NOT EXISTS kyc_document (
    document_id       TEXT PRIMARY KEY,
    kyc_record_id     TEXT NOT NULL REFERENCES kyc_record(kyc_record_id),
    requirement_id    TEXT NOT NULL,
    document_type     TEXT NOT NULL,
    issuing_country   TEXT NOT NULL,
    issue_date        TEXT,
    expiry_date       TEXT,
    is_certified      INTEGER NOT NULL DEFAULT 0,
    storage_reference TEXT NOT NULL,
    submitted_at      TEXT NOT NULL,
    verified_at       TEXT,
    verified_by       TEXT,
    st_from           TEXT NOT NULL
);
```

---

## Ledger

### `transaction_record`

**Purpose**: Represents a single atomic financial instruction (the envelope grouping one or more ledger entries).

**Design notes**: System-time only (st_from). Status is mutable (PENDING -> SETTLED). Parent of `ledger_entry`.

```sql
CREATE TABLE IF NOT EXISTS transaction_record (
    transaction_id TEXT PRIMARY KEY,
    account_id     TEXT NOT NULL REFERENCES account(account_id),
    instruction_id TEXT,
    origin_type    TEXT NOT NULL,
    initiated_by   TEXT NOT NULL,
    initiated_at   TEXT NOT NULL,
    status         TEXT NOT NULL DEFAULT 'PENDING',
    settled_at     TEXT,
    st_from        TEXT NOT NULL
);
```

---

### `ledger_entry`

**Purpose**: Immutable double-entry bookkeeping record: each financial movement produces one DEBIT and one CREDIT entry.

**Design notes**: Immutable once written (except `is_reversed` and `reversal_entry_id` set by reversal processing). Chain-hashed per bucket. Records balance before and after for auditability.

```sql
CREATE TABLE IF NOT EXISTS ledger_entry (
    entry_id           TEXT PRIMARY KEY,
    bucket_id          TEXT NOT NULL REFERENCES bucket_definition(bucket_id),
    account_id         TEXT NOT NULL REFERENCES account(account_id),
    transaction_id     TEXT NOT NULL REFERENCES transaction_record(transaction_id),
    entry_type         TEXT NOT NULL,
    amount_minor       INTEGER NOT NULL,
    currency           TEXT NOT NULL,
    origin_type        TEXT NOT NULL,
    principal_id       TEXT NOT NULL,
    balance_before     INTEGER NOT NULL,
    balance_after      INTEGER NOT NULL,
    value_date         TEXT NOT NULL,
    booking_datetime   TEXT NOT NULL,
    business_day       TEXT,
    narrative          TEXT NOT NULL,
    payment_reference  TEXT,
    fx_conversion_id   TEXT,
    related_entry_id   TEXT,
    mandate_id         TEXT,
    sweep_execution_id TEXT,
    is_reversed        INTEGER NOT NULL DEFAULT 0,
    reversal_entry_id  TEXT,
    st_from            TEXT NOT NULL,
    chain_token        TEXT NOT NULL
);
```

---

## FX

### `fx_rate_record`

**Purpose**: Immutable point-in-time FX rate for a currency pair, including mid, buy, and sell rates.

**Design notes**: Immutable once written. Multiple overlapping validity windows may exist; the best rate is selected by `valid_from` / `valid_to` and recency of `created_at`.

```sql
CREATE TABLE IF NOT EXISTS fx_rate_record (
    rate_id          TEXT PRIMARY KEY,
    base_currency    TEXT NOT NULL,
    quote_currency   TEXT NOT NULL,
    mid_rate         REAL NOT NULL,
    buy_rate         REAL NOT NULL,
    sell_rate        REAL NOT NULL,
    spread_bps       REAL NOT NULL,
    source           TEXT NOT NULL,
    source_reference TEXT,
    valid_from       TEXT NOT NULL,
    valid_to         TEXT NOT NULL,
    created_at       TEXT NOT NULL
);
```

---

### `fx_conversion_request`

**Purpose**: Tracks an FX conversion lifecycle from rate request through execution, linking source and target buckets and the resulting ledger entries.

**Design notes**: System-time only (st_from). Status is mutable through the conversion lifecycle. Monetary amounts in minor units.

```sql
CREATE TABLE IF NOT EXISTS fx_conversion_request (
    request_id             TEXT PRIMARY KEY,
    account_id             TEXT NOT NULL REFERENCES account(account_id),
    triggering_instruction TEXT NOT NULL,
    instruction_type       TEXT NOT NULL,
    source_bucket_id       TEXT NOT NULL,
    target_bucket_id       TEXT NOT NULL,
    source_currency        TEXT NOT NULL,
    target_currency        TEXT NOT NULL,
    fixed_side             TEXT NOT NULL,
    fixed_amount_minor     INTEGER NOT NULL,
    fx_process             TEXT NOT NULL,
    status                 TEXT NOT NULL DEFAULT 'PENDING_RATE_REQUEST',
    rate_record_id         TEXT,
    quoted_mid_rate        REAL,
    quoted_spread_bps      REAL,
    applied_rate           REAL,
    rate_valid_from        TEXT,
    rate_valid_to          TEXT,
    source_amount_minor    INTEGER,
    target_amount_minor    INTEGER,
    fee_amount_minor       INTEGER,
    fee_currency           TEXT,
    quote_presented_at     TEXT,
    quote_accepted_at      TEXT,
    quote_rejected_at      TEXT,
    quote_expired_at       TEXT,
    executed_at            TEXT,
    provider_reference     TEXT,
    debit_entry_id         TEXT,
    credit_entry_id        TEXT,
    fee_entry_id           TEXT,
    st_from                TEXT NOT NULL
);
```

---

## Sweep

### `sweep_policy`

**Purpose**: Defines a named, versioned sweep algorithm with configurable parameters and the bucket traits it applies to.

**Design notes**: Immutable once published. Effective date range (not bi-temporal).

```sql
CREATE TABLE IF NOT EXISTS sweep_policy (
    policy_id                    TEXT PRIMARY KEY,
    policy_name                  TEXT NOT NULL,
    version                      TEXT NOT NULL,
    effective_from               TEXT NOT NULL,
    effective_to                 TEXT,
    description                  TEXT NOT NULL,
    algorithm_reference          TEXT NOT NULL,
    configurable_parameters_json TEXT NOT NULL DEFAULT '[]',
    applicable_traits_json       TEXT NOT NULL DEFAULT '[]'
);
```

---

### `sweep_rule_definition`

**Purpose**: Bi-temporal record of a sweep rule configured on an account, specifying source/target buckets, trigger conditions, amount logic, and scheduling.

**Design notes**: Bi-temporal. Active rules have `vt_to IS NULL AND st_to IS NULL AND is_active=1`.

```sql
CREATE TABLE IF NOT EXISTS sweep_rule_definition (
    rule_id                  TEXT PRIMARY KEY,
    account_id               TEXT NOT NULL REFERENCES account(account_id),
    vt_from                  TEXT NOT NULL,
    vt_to                    TEXT,
    st_from                  TEXT NOT NULL,
    st_to                    TEXT,
    recorded_by              TEXT NOT NULL,
    record_reason            TEXT NOT NULL,
    rule_name                TEXT NOT NULL,
    rule_type                TEXT NOT NULL,
    is_active                INTEGER NOT NULL DEFAULT 1,
    priority                 INTEGER NOT NULL DEFAULT 100,
    source_bucket_id         TEXT,
    target_bucket_id         TEXT,
    trigger                  TEXT,
    amount_type              TEXT,
    fixed_amount_minor       INTEGER,
    threshold_amount_minor   INTEGER,
    target_balance_minor     INTEGER,
    schedule                 TEXT,
    fx_process               TEXT,
    policy_id                TEXT,
    policy_parameters_json   TEXT,
    max_single_sweep_minor   INTEGER,
    min_single_sweep_minor   INTEGER
);
```

---

### `sweep_execution`

**Purpose**: Immutable audit record of a sweep execution attempt, recording the amount moved, buckets involved, linked ledger entries, and outcome.

**Design notes**: Immutable once written. System-time only (st_from). Captures the rule's `vt_from` at time of execution so historical rule versions are traceable.

```sql
CREATE TABLE IF NOT EXISTS sweep_execution (
    execution_id         TEXT PRIMARY KEY,
    rule_id              TEXT NOT NULL REFERENCES sweep_rule_definition(rule_id),
    rule_vt_from         TEXT NOT NULL,
    account_id           TEXT NOT NULL REFERENCES account(account_id),
    source_bucket_id     TEXT NOT NULL,
    target_bucket_id     TEXT NOT NULL,
    trigger_type         TEXT NOT NULL,
    trigger_context_json TEXT,
    policy_id            TEXT,
    policy_rationale     TEXT,
    sweep_amount_minor   INTEGER NOT NULL,
    source_currency      TEXT NOT NULL,
    target_currency      TEXT NOT NULL,
    fx_conversion_id     TEXT,
    debit_entry_id       TEXT NOT NULL,
    credit_entry_id      TEXT NOT NULL,
    executed_at          TEXT NOT NULL,
    business_day         TEXT NOT NULL,
    status               TEXT NOT NULL,
    skip_reason          TEXT,
    failure_reason       TEXT,
    st_from              TEXT NOT NULL
);
```

---

## Indexes

| Index name | Table | Columns | Purpose |
|---|---|---|---|
| `idx_identity_version_id` | `identity_version` | `(identity_id)` | Fast lookup of all versions for an identity |
| `idx_identity_version_cur` | `identity_version` | `(identity_id, st_to) WHERE st_to IS NULL` | Partial index for current version queries |
| `idx_identity_risk_id` | `identity_risk_version` | `(identity_id)` | Fast lookup of all risk versions for an identity |
| `idx_identity_risk_cur` | `identity_risk_version` | `(identity_id, st_to) WHERE st_to IS NULL` | Partial index for current risk version queries |
| `idx_identity_addr_id` | `identity_address` | `(identity_id)` | Fast lookup of all address links for an identity |
| `idx_identity_addr_cur` | `identity_address` | `(identity_id, st_to) WHERE st_to IS NULL` | Partial index for current address links |
| `idx_tax_id_identity` | `tax_identifier` | `(identity_id)` | Fast lookup of all tax identifiers for an identity |
| `idx_account_version_id` | `account_version` | `(account_id)` | Fast lookup of all versions for an account |
| `idx_account_version_cur` | `account_version` | `(account_id, st_to) WHERE st_to IS NULL` | Partial index for current account version |
| `idx_account_owner_account` | `account_owner` | `(account_id, st_to) WHERE st_to IS NULL` | Current active owners for an account |
| `idx_account_owner_identity` | `account_owner` | `(identity_id, st_to) WHERE st_to IS NULL` | Accounts currently owned by an identity |
| `idx_account_owner_history` | `account_owner` | `(account_id)` | Full ownership history for an account |
| `idx_bucket_def_account` | `bucket_definition` | `(account_id)` | Lookup of all buckets on an account |
| `idx_bucket_version_id` | `bucket_version` | `(bucket_id)` | Fast lookup of all versions for a bucket |
| `idx_bucket_version_cur` | `bucket_version` | `(bucket_id, st_to) WHERE st_to IS NULL` | Partial index for current bucket version |
| `idx_bucket_balance_cur` | `bucket_balance` | `(bucket_id, st_to) WHERE st_to IS NULL` | Partial index for current bucket balance |
| `idx_bucket_balance_account` | `bucket_balance` | `(account_id)` | Lookup of all bucket balances for an account |
| `idx_ledger_bucket` | `ledger_entry` | `(bucket_id, booking_datetime)` | Chronological ledger queries per bucket |
| `idx_ledger_account` | `ledger_entry` | `(account_id, booking_datetime)` | Chronological ledger queries per account |
| `idx_ledger_tx` | `ledger_entry` | `(transaction_id)` | Lookup of entries belonging to a transaction |
| `idx_ledger_bday` | `ledger_entry` | `(bucket_id, business_day) WHERE business_day IS NOT NULL` | Business-day ledger aggregation per bucket |
| `idx_snapshot_lookup` | `daily_balance_snapshot` | `(bucket_id, business_day)` | Snapshot lookup by bucket and day |
| `idx_snapshot_account` | `daily_balance_snapshot` | `(account_id, business_day)` | Snapshot lookup across all buckets of an account |
| `idx_kyc_record_identity` | `kyc_record` | `(identity_id, jurisdiction_code)` | KYC record lookup per identity and jurisdiction |
| `idx_kyc_check_record` | `kyc_check` | `(kyc_record_id)` | Lookup of checks belonging to a KYC record |
| `idx_fx_rate_pair` | `fx_rate_record` | `(base_currency, quote_currency, valid_from)` | Rate lookup for a currency pair at a point in time |
| `idx_fx_req_account` | `fx_conversion_request` | `(account_id)` | FX request history per account |
| `idx_sweep_rule_account` | `sweep_rule_definition` | `(account_id)` | Sweep rule lookup per account |
| `idx_sweep_exec_account` | `sweep_execution` | `(account_id, executed_at)` | Chronological sweep history per account |
| `idx_usability_account` | `account_usability_state` | `(account_id, st_to) WHERE st_to IS NULL` | Current usability state lookup per account |
