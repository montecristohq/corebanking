-- CoreBanking SQLite Schema
-- Database: SQLite ≥ 3.38
--
-- All monetary amounts: INTEGER in the currency's minor units (e.g. pence, cents).
-- All timestamps:       TEXT in RFC3339Nano UTC format (e.g. 2026-03-07T12:00:00.000000000Z).
-- All UUIDs:            TEXT.
-- JSON arrays/objects:  TEXT.
-- Booleans:             INTEGER (0 = false, 1 = true).
--
-- Apply this script once against an empty database before starting the application.
-- Run it again after schema upgrades (all statements use IF NOT EXISTS).
--
-- Usage:
--   sqlite3 /path/to/corebanking.db < schema.sql

PRAGMA journal_mode = WAL;
PRAGMA foreign_keys = ON;
PRAGMA synchronous   = NORMAL;

-- ─── Reference data ───────────────────────────────────────────────────────────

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

CREATE TABLE IF NOT EXISTS identity (
    identity_id   TEXT PRIMARY KEY,
    identity_type TEXT NOT NULL,   -- NATURAL_PERSON | LEGAL_ENTITY
    created_at    TEXT NOT NULL,
    created_by    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS identity_version (
    version_id    TEXT PRIMARY KEY,
    identity_id   TEXT NOT NULL REFERENCES identity(identity_id),
    vt_from       TEXT NOT NULL,
    vt_to         TEXT,            -- NULL = current in real-world time
    st_from       TEXT NOT NULL,
    st_to         TEXT,            -- NULL = current system record
    recorded_by   TEXT NOT NULL,
    record_reason TEXT NOT NULL,
    legal_name    TEXT NOT NULL,
    display_name  TEXT,
    contact_email TEXT,
    contact_phone TEXT,
    chain_token   TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS identity_risk_version (
    risk_version_id      TEXT PRIMARY KEY,
    identity_id          TEXT NOT NULL REFERENCES identity(identity_id),
    vt_from              TEXT NOT NULL,
    vt_to                TEXT,
    st_from              TEXT NOT NULL,
    st_to                TEXT,
    recorded_by          TEXT NOT NULL,
    record_reason        TEXT NOT NULL,
    risk_classification  TEXT NOT NULL,  -- LOW | MEDIUM | HIGH | PROHIBITED
    classification_basis TEXT NOT NULL,
    review_source        TEXT,
    chain_token          TEXT NOT NULL
);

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
    role                   TEXT NOT NULL,   -- PRIMARY | SECONDARY
    is_jurisdiction_active INTEGER NOT NULL DEFAULT 1
);

-- ─── KYC rule sets ────────────────────────────────────────────────────────────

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

-- ─── Account reference data ───────────────────────────────────────────────────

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

CREATE TABLE IF NOT EXISTS account (
    account_id        TEXT PRIMARY KEY,
    ownership_type    TEXT NOT NULL DEFAULT 'SOLE',  -- SOLE | JOINT | MULTIPLE
    -- default_bucket_id has no FK constraint by design: account and its default
    -- bucket are inserted atomically; the bucket FK references account, so the
    -- account must be inserted first. The default_bucket_id is populated at the
    -- same time (known before insert) and enforced at the application layer.
    default_bucket_id TEXT NOT NULL DEFAULT '',
    opened_at         TEXT NOT NULL,
    created_at        TEXT NOT NULL,
    created_by        TEXT NOT NULL
);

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
    account_status            TEXT NOT NULL,  -- PENDING | ACTIVE | DORMANT | SUSPENDED | CLOSED
    address_id                TEXT REFERENCES address(address_id),
    product_code              TEXT NOT NULL,
    eod_config_id             TEXT,
    sweep_optimise            INTEGER NOT NULL DEFAULT 0,
    closed_at                 TEXT,
    residual_funds_account_id TEXT,
    chain_token               TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS account_owner (
    owner_record_id           TEXT PRIMARY KEY,
    account_id                TEXT NOT NULL REFERENCES account(account_id),
    identity_id               TEXT NOT NULL REFERENCES identity(identity_id),
    st_from                   TEXT NOT NULL,
    st_to                     TEXT,
    add_initiated_by_owner    TEXT NOT NULL,   -- identity_id of owner who requested the add
    added_by                  TEXT NOT NULL,   -- principal who executed (may be support staff)
    add_reason                TEXT NOT NULL DEFAULT '',
    remove_initiated_by_owner TEXT,            -- identity_id of owner who requested removal (NULL if still active)
    removed_by                TEXT,            -- principal who executed removal
    remove_reason             TEXT
);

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

CREATE TABLE IF NOT EXISTS direct_debit_mandate (
    mandate_id        TEXT PRIMARY KEY,
    account_id        TEXT NOT NULL REFERENCES account(account_id),
    vt_from           TEXT NOT NULL,
    vt_to             TEXT,
    st_from           TEXT NOT NULL,
    st_to             TEXT,
    recorded_by       TEXT NOT NULL,
    record_reason     TEXT NOT NULL,
    creditor_name     TEXT NOT NULL,
    creditor_scheme_id TEXT NOT NULL,
    mandate_reference TEXT NOT NULL,
    max_amount_minor  INTEGER,
    currency          TEXT NOT NULL
);

-- ─── Bucket reference data ────────────────────────────────────────────────────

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

CREATE TABLE IF NOT EXISTS fee_schedule (
    schedule_id    TEXT PRIMARY KEY,
    created_at     TEXT NOT NULL,
    created_by     TEXT NOT NULL,
    description    TEXT NOT NULL,
    fees_json      TEXT NOT NULL DEFAULT '[]',
    effective_from TEXT NOT NULL,
    effective_to   TEXT
);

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

CREATE TABLE IF NOT EXISTS bucket_definition (
    bucket_id  TEXT PRIMARY KEY,
    account_id TEXT NOT NULL REFERENCES account(account_id),
    currency   TEXT NOT NULL,
    is_default INTEGER NOT NULL DEFAULT 0,
    opened_at  TEXT NOT NULL,
    created_at TEXT NOT NULL,
    created_by TEXT NOT NULL
);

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
    bucket_status         TEXT NOT NULL,  -- ACTIVE | PENDING_CLOSURE | CLOSED | SUSPENDED
    type_traits_json      TEXT NOT NULL DEFAULT '[]',
    rule_set_id           TEXT NOT NULL REFERENCES bucket_rule_set(rule_set_id),
    interest_structure_id TEXT,
    fee_schedule_id       TEXT,
    overdraft_config_id   TEXT,
    display_order         INTEGER NOT NULL DEFAULT 0,
    chain_token           TEXT NOT NULL
);

-- ─── Operational data ─────────────────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS account_usability_state (
    state_id              TEXT PRIMARY KEY,
    account_id            TEXT NOT NULL REFERENCES account(account_id),
    computed_at           TEXT NOT NULL,
    usability_level       TEXT NOT NULL,  -- FULL | LIMITED | INBOUND_ONLY | READ_ONLY | BLOCKED
    blocking_reasons_json TEXT NOT NULL DEFAULT '[]',
    st_from               TEXT NOT NULL,
    st_to                 TEXT
);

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

-- ─── KYC operational data ─────────────────────────────────────────────────────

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

CREATE TABLE IF NOT EXISTS kyc_record (
    kyc_record_id      TEXT PRIMARY KEY,
    identity_id        TEXT NOT NULL REFERENCES identity(identity_id),
    jurisdiction_code  TEXT NOT NULL,
    rule_set_id        TEXT NOT NULL,
    review_type        TEXT NOT NULL,    -- INITIAL | PERIODIC | TRIGGERED | ENHANCED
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

CREATE TABLE IF NOT EXISTS kyc_check (
    check_id           TEXT PRIMARY KEY,
    kyc_record_id      TEXT NOT NULL REFERENCES kyc_record(kyc_record_id),
    requirement_id     TEXT NOT NULL,
    check_type         TEXT NOT NULL,
    provider           TEXT,
    provider_reference TEXT,
    outcome            TEXT NOT NULL,  -- PASS | FAIL | REFER | UNABLE_TO_CHECK
    outcome_detail     TEXT,
    performed_at       TEXT,
    st_from            TEXT NOT NULL
);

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

-- ─── Transaction / Ledger ─────────────────────────────────────────────────────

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

CREATE TABLE IF NOT EXISTS ledger_entry (
    entry_id           TEXT PRIMARY KEY,
    bucket_id          TEXT NOT NULL REFERENCES bucket_definition(bucket_id),
    account_id         TEXT NOT NULL REFERENCES account(account_id),
    transaction_id     TEXT NOT NULL REFERENCES transaction_record(transaction_id),
    entry_type         TEXT NOT NULL,     -- DEBIT | CREDIT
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

-- ─── FX ───────────────────────────────────────────────────────────────────────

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

CREATE TABLE IF NOT EXISTS fx_conversion_request (
    request_id             TEXT PRIMARY KEY,
    account_id             TEXT NOT NULL REFERENCES account(account_id),
    triggering_instruction TEXT NOT NULL,
    instruction_type       TEXT NOT NULL,
    source_bucket_id       TEXT NOT NULL,
    target_bucket_id       TEXT NOT NULL,
    source_currency        TEXT NOT NULL,
    target_currency        TEXT NOT NULL,
    fixed_side             TEXT NOT NULL,    -- SOURCE | TARGET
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

-- ─── Sweep ────────────────────────────────────────────────────────────────────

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
    rule_type                TEXT NOT NULL,   -- EXPLICIT | POLICY_DRIVEN
    is_active                INTEGER NOT NULL DEFAULT 1,
    priority                 INTEGER NOT NULL DEFAULT 100,
    source_bucket_id         TEXT,
    target_bucket_id         TEXT,
    trigger                  TEXT,            -- EOD | BALANCE_THRESHOLD | SCHEDULE | MANUAL
    amount_type              TEXT,            -- FIXED | FULL_BALANCE | EXCESS_ABOVE | TO_TARGET_BALANCE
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
    status               TEXT NOT NULL,   -- COMPLETED | SKIPPED | FAILED
    skip_reason          TEXT,
    failure_reason       TEXT,
    st_from              TEXT NOT NULL
);

-- ─── Indexes ──────────────────────────────────────────────────────────────────

CREATE INDEX IF NOT EXISTS idx_identity_version_id     ON identity_version(identity_id);
CREATE INDEX IF NOT EXISTS idx_identity_version_cur    ON identity_version(identity_id, st_to) WHERE st_to IS NULL;
CREATE INDEX IF NOT EXISTS idx_identity_risk_id        ON identity_risk_version(identity_id);
CREATE INDEX IF NOT EXISTS idx_identity_risk_cur       ON identity_risk_version(identity_id, st_to) WHERE st_to IS NULL;
CREATE INDEX IF NOT EXISTS idx_identity_addr_id        ON identity_address(identity_id);
CREATE INDEX IF NOT EXISTS idx_identity_addr_cur       ON identity_address(identity_id, st_to) WHERE st_to IS NULL;
CREATE INDEX IF NOT EXISTS idx_tax_id_identity         ON tax_identifier(identity_id);
CREATE INDEX IF NOT EXISTS idx_account_version_id      ON account_version(account_id);
CREATE INDEX IF NOT EXISTS idx_account_version_cur     ON account_version(account_id, st_to) WHERE st_to IS NULL;
CREATE INDEX IF NOT EXISTS idx_account_owner_account   ON account_owner(account_id, st_to) WHERE st_to IS NULL;
CREATE INDEX IF NOT EXISTS idx_account_owner_identity  ON account_owner(identity_id, st_to) WHERE st_to IS NULL;
CREATE INDEX IF NOT EXISTS idx_account_owner_history   ON account_owner(account_id);
CREATE INDEX IF NOT EXISTS idx_bucket_def_account      ON bucket_definition(account_id);
CREATE INDEX IF NOT EXISTS idx_bucket_version_id       ON bucket_version(bucket_id);
CREATE INDEX IF NOT EXISTS idx_bucket_version_cur      ON bucket_version(bucket_id, st_to) WHERE st_to IS NULL;
CREATE INDEX IF NOT EXISTS idx_bucket_balance_cur      ON bucket_balance(bucket_id, st_to) WHERE st_to IS NULL;
CREATE INDEX IF NOT EXISTS idx_bucket_balance_account  ON bucket_balance(account_id);
CREATE INDEX IF NOT EXISTS idx_ledger_bucket           ON ledger_entry(bucket_id, booking_datetime);
CREATE INDEX IF NOT EXISTS idx_ledger_account          ON ledger_entry(account_id, booking_datetime);
CREATE INDEX IF NOT EXISTS idx_ledger_tx               ON ledger_entry(transaction_id);
CREATE INDEX IF NOT EXISTS idx_ledger_bday             ON ledger_entry(bucket_id, business_day) WHERE business_day IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_snapshot_lookup         ON daily_balance_snapshot(bucket_id, business_day);
CREATE INDEX IF NOT EXISTS idx_snapshot_account        ON daily_balance_snapshot(account_id, business_day);
CREATE INDEX IF NOT EXISTS idx_kyc_record_identity     ON kyc_record(identity_id, jurisdiction_code);
CREATE INDEX IF NOT EXISTS idx_kyc_check_record        ON kyc_check(kyc_record_id);
CREATE INDEX IF NOT EXISTS idx_fx_rate_pair            ON fx_rate_record(base_currency, quote_currency, valid_from);
CREATE INDEX IF NOT EXISTS idx_fx_req_account          ON fx_conversion_request(account_id);
CREATE INDEX IF NOT EXISTS idx_sweep_rule_account      ON sweep_rule_definition(account_id);
CREATE INDEX IF NOT EXISTS idx_sweep_exec_account      ON sweep_execution(account_id, executed_at);
CREATE INDEX IF NOT EXISTS idx_usability_account       ON account_usability_state(account_id, st_to) WHERE st_to IS NULL;
