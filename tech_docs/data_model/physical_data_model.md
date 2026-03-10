# Physical Data Model

This document describes the physical structure of the corebanking database: entity relationships, domain clusters, foreign key constraints, bi-temporal design, insertion ordering, and chain hash tokens.

---

## 1. Entity Relationship Overview

Diagrams are grouped by domain cluster. Relationship notation follows Mermaid ER diagram conventions: `||--o{` (one to zero-or-more), `||--||` (one to one), `o|--o{` (zero-or-one to zero-or-more). Dashed/optional FKs are noted in the text below each diagram.

### 1.1 Reference Data

```mermaid
erDiagram
    identity {
        TEXT identity_id PK
        TEXT identity_type
        TEXT created_at
        TEXT created_by
    }
    identity_version {
        TEXT version_id PK
        TEXT identity_id FK
        TEXT vt_from
        TEXT vt_to
        TEXT st_from
        TEXT st_to
        TEXT legal_name
        TEXT chain_token
    }
    identity_risk_version {
        TEXT risk_version_id PK
        TEXT identity_id FK
        TEXT vt_from
        TEXT vt_to
        TEXT risk_classification
        TEXT chain_token
    }
    tax_identifier {
        TEXT tax_id PK
        TEXT identity_id FK
        TEXT vt_from
        TEXT vt_to
        TEXT jurisdiction_code
        TEXT identifier_type
        TEXT identifier_value
    }
    address {
        TEXT address_id PK
        TEXT vt_from
        TEXT vt_to
        TEXT st_from
        TEXT st_to
        TEXT address_type
        TEXT country
        TEXT jurisdiction_code
        TEXT chain_token
    }
    identity_address {
        TEXT link_id PK
        TEXT identity_id FK
        TEXT address_id FK
        TEXT vt_from
        TEXT vt_to
        TEXT role
    }

    identity ||--o{ identity_version : "versioned by"
    identity ||--o{ identity_risk_version : "risk-versioned by"
    identity ||--o{ tax_identifier : "has"
    identity ||--o{ identity_address : "linked via"
    address ||--o{ identity_address : "used in"
```

### 1.2 KYC

`kyc_jurisdiction_rule_set` and `kyc_trigger_rule_set` have no FK to `identity`; they are seeded configuration tables referenced by `kyc_record.rule_set_id` (logical, not enforced by FK constraint).

```mermaid
erDiagram
    kyc_jurisdiction_rule_set {
        TEXT rule_set_id PK
        TEXT jurisdiction_code
        TEXT version
        TEXT effective_from
        TEXT effective_to
        TEXT requirements_json
    }
    kyc_trigger_rule_set {
        TEXT rule_set_id PK
        TEXT version
        TEXT effective_from
        TEXT effective_to
        TEXT rules_json
    }
    identity {
        TEXT identity_id PK
        TEXT identity_type
    }
    kyc_trigger_event {
        TEXT trigger_event_id PK
        TEXT rule_id
        TEXT identity_id FK
        TEXT jurisdiction_code
        TEXT review_urgency
        TEXT st_from
    }
    kyc_record {
        TEXT kyc_record_id PK
        TEXT identity_id FK
        TEXT jurisdiction_code
        TEXT rule_set_id
        TEXT review_type
        TEXT outcome
        TEXT st_from
    }
    kyc_check {
        TEXT check_id PK
        TEXT kyc_record_id FK
        TEXT check_type
        TEXT outcome
        TEXT st_from
    }
    kyc_document {
        TEXT document_id PK
        TEXT kyc_record_id FK
        TEXT document_type
        TEXT storage_reference
        TEXT st_from
    }

    identity ||--o{ kyc_trigger_event : "triggers"
    identity ||--o{ kyc_record : "reviewed by"
    kyc_record ||--o{ kyc_check : "contains"
    kyc_record ||--o{ kyc_document : "evidenced by"
```

### 1.3 Account and Bucket Hierarchy

`account.default_bucket_id` is a logical reference with **no FK constraint** (to avoid circular insert dependency with `bucket_definition`). `bucket_version.interest_structure_id`, `fee_schedule_id`, and `overdraft_config_id` are also logical references without enforced FK constraints. Account ownership is recorded in `account_owner` (not a direct FK on `account`).

```mermaid
erDiagram
    identity {
        TEXT identity_id PK
    }
    account {
        TEXT account_id PK
        TEXT ownership_type
        TEXT default_bucket_id
        TEXT opened_at
    }
    account_owner {
        TEXT owner_record_id PK
        TEXT account_id FK
        TEXT identity_id FK
        TEXT st_from
        TEXT st_to
        TEXT add_initiated_by_owner
        TEXT added_by
        TEXT remove_initiated_by_owner
        TEXT removed_by
    }
    account_version {
        TEXT version_id PK
        TEXT account_id FK
        TEXT vt_from
        TEXT vt_to
        TEXT account_name
        TEXT account_status
        TEXT product_code
        INTEGER sweep_optimise
        TEXT residual_funds_account_id
        TEXT chain_token
    }
    account_usability_state {
        TEXT state_id PK
        TEXT account_id FK
        TEXT usability_level
        TEXT st_from
        TEXT st_to
    }
    external_identifier {
        TEXT identifier_id PK
        TEXT account_id FK
        TEXT scheme
        TEXT vt_from
        TEXT vt_to
    }
    standing_order {
        TEXT order_id PK
        TEXT account_id FK
        TEXT vt_from
        TEXT vt_to
        INTEGER amount_minor
    }
    direct_debit_mandate {
        TEXT mandate_id PK
        TEXT account_id FK
        TEXT vt_from
        TEXT vt_to
    }
    bucket_definition {
        TEXT bucket_id PK
        TEXT account_id FK
        TEXT currency
        INTEGER is_default
        TEXT opened_at
    }
    bucket_rule_set {
        TEXT rule_set_id PK
        TEXT description
    }
    interest_structure {
        TEXT structure_id PK
        TEXT structure_type
        TEXT tiers_json
    }
    fee_schedule {
        TEXT schedule_id PK
        TEXT fees_json
    }
    overdraft_config {
        TEXT config_id PK
        INTEGER authorised_limit
    }
    end_of_day_config {
        TEXT config_id PK
        TEXT config_name
        TEXT cut_off_time
        TEXT vt_from
        TEXT vt_to
    }
    bucket_version {
        TEXT version_id PK
        TEXT bucket_id FK
        TEXT rule_set_id FK
        TEXT vt_from
        TEXT vt_to
        TEXT bucket_name
        TEXT bucket_status
        TEXT type_traits_json
        TEXT chain_token
    }
    bucket_balance {
        TEXT balance_id PK
        TEXT bucket_id FK
        TEXT account_id FK
        INTEGER current_balance
        INTEGER available_balance
        TEXT st_from
        TEXT st_to
    }
    daily_balance_snapshot {
        TEXT snapshot_id PK
        TEXT bucket_id FK
        TEXT account_id FK
        TEXT business_day
        INTEGER opening_balance
        INTEGER closing_balance
        INTEGER is_corrected
    }

    identity ||--o{ account_owner : "owns (via)"
    account ||--o{ account_owner : "has owners"
    account ||--o{ account_version : "versioned by"
    account ||--o{ account_usability_state : "state tracked by"
    account ||--o{ external_identifier : "identified by"
    account ||--o{ standing_order : "has"
    account ||--o{ direct_debit_mandate : "has"
    account ||--o{ bucket_definition : "contains"
    bucket_definition ||--o{ bucket_version : "versioned by"
    bucket_definition ||--o{ bucket_balance : "balanced by"
    bucket_definition ||--o{ daily_balance_snapshot : "snapshotted by"
    bucket_rule_set ||--o{ bucket_version : "governs"
```

### 1.4 Ledger

```mermaid
erDiagram
    account {
        TEXT account_id PK
    }
    bucket_definition {
        TEXT bucket_id PK
    }
    transaction_record {
        TEXT transaction_id PK
        TEXT account_id FK
        TEXT origin_type
        TEXT status
        TEXT st_from
    }
    ledger_entry {
        TEXT entry_id PK
        TEXT bucket_id FK
        TEXT account_id FK
        TEXT transaction_id FK
        TEXT entry_type
        INTEGER amount_minor
        TEXT currency
        INTEGER balance_before
        INTEGER balance_after
        TEXT booking_datetime
        TEXT chain_token
    }

    account ||--o{ transaction_record : "initiated on"
    account ||--o{ ledger_entry : "posted to"
    bucket_definition ||--o{ ledger_entry : "posted to"
    transaction_record ||--o{ ledger_entry : "contains"
```

### 1.5 FX

`fx_rate_record` has no FK to any other table. `fx_conversion_request.rate_record_id` is a logical reference.

```mermaid
erDiagram
    fx_rate_record {
        TEXT rate_id PK
        TEXT base_currency
        TEXT quote_currency
        REAL mid_rate
        REAL buy_rate
        REAL sell_rate
        TEXT valid_from
        TEXT valid_to
    }
    account {
        TEXT account_id PK
    }
    fx_conversion_request {
        TEXT request_id PK
        TEXT account_id FK
        TEXT source_bucket_id
        TEXT target_bucket_id
        TEXT source_currency
        TEXT target_currency
        TEXT status
        TEXT rate_record_id
        REAL applied_rate
        TEXT st_from
    }

    account ||--o{ fx_conversion_request : "requests"
```

### 1.6 Sweep

`sweep_policy` has no FK to account. `sweep_execution.source_bucket_id` and `target_bucket_id` are logical references (no enforced FK).

```mermaid
erDiagram
    sweep_policy {
        TEXT policy_id PK
        TEXT policy_name
        TEXT version
        TEXT effective_from
        TEXT effective_to
    }
    account {
        TEXT account_id PK
    }
    sweep_rule_definition {
        TEXT rule_id PK
        TEXT account_id FK
        TEXT vt_from
        TEXT vt_to
        TEXT rule_name
        TEXT rule_type
        TEXT trigger
        TEXT amount_type
        INTEGER is_active
    }
    sweep_execution {
        TEXT execution_id PK
        TEXT rule_id FK
        TEXT account_id FK
        TEXT source_bucket_id
        TEXT target_bucket_id
        INTEGER sweep_amount_minor
        TEXT status
        TEXT executed_at
        TEXT st_from
    }

    account ||--o{ sweep_rule_definition : "configured on"
    sweep_rule_definition ||--o{ sweep_execution : "executed as"
    account ||--o{ sweep_execution : "recorded on"
```

---

## 2. Domain Clusters

### Reference Data cluster

Tables: `address`, `identity`, `identity_version`, `identity_risk_version`, `tax_identifier`, `identity_address`

This cluster holds the permanent record of who every customer or counterparty is. `identity` is the anchor; all mutable attributes are versioned in child tables. `address` is a standalone entity linked to identities via `identity_address`. This cluster is read by all other clusters that need to know who owns an account or who is being reviewed.

### KYC Rule Sets cluster

Tables: `kyc_jurisdiction_rule_set`, `kyc_trigger_rule_set`

These are product/compliance configuration tables maintained by compliance operations. They are read by the KYC operational cluster and do not have FK links into live customer data.

### Account Reference cluster

Tables: `end_of_day_config`, `account`, `account_owner`, `account_version`, `external_identifier`, `standing_order`, `direct_debit_mandate`

The core account entity and all first-class attributes attached to it. `account_owner` records the identity-to-account ownership relationship (replacing the former direct `owner_identity_id` FK). The Bucket cluster is a child of this cluster. The Ledger cluster is a child of both this cluster and the Bucket cluster.

### Bucket Reference cluster

Tables: `bucket_rule_set`, `interest_structure`, `fee_schedule`, `overdraft_config`, `bucket_definition`, `bucket_version`

The configuration hierarchy for buckets within an account. `bucket_definition` is the structural anchor. `bucket_version` references immutable config objects (`bucket_rule_set`, `interest_structure`, `fee_schedule`, `overdraft_config`) that define the bucket's behavioural rules at any point in time.

### Operational cluster

Tables: `account_usability_state`, `bucket_balance`, `daily_balance_snapshot`

Live running state: current balances, access restrictions, and historical EoD snapshots. These tables change frequently and use system-time-only versioning.

### KYC Operational cluster

Tables: `kyc_trigger_event`, `kyc_record`, `kyc_check`, `kyc_document`

The lifecycle of KYC reviews: triggers evaluated from business events, the review record itself, individual checks performed within a review, and documents submitted as evidence.

### Ledger cluster

Tables: `transaction_record`, `ledger_entry`

The immutable double-entry bookkeeping layer. Every financial movement produces a `transaction_record` and one or more pairs of `ledger_entry` rows. This cluster consumes data from the Account, Bucket, Sweep, and FX clusters (via cross-reference IDs on `ledger_entry`).

### FX cluster

Tables: `fx_rate_record`, `fx_conversion_request`

Management of FX rates and the lifecycle of currency conversion requests. `fx_conversion_request` links back to accounts and to ledger entries once executed.

### Sweep cluster

Tables: `sweep_policy`, `sweep_rule_definition`, `sweep_execution`

Automated fund movement between buckets. `sweep_rule_definition` is bi-temporal (rules can change). `sweep_execution` records every attempt with full audit detail.

---

## 3. Key Relationships

All relationships use TEXT UUID columns. Constraints are enforced by SQLite (`PRAGMA foreign_keys = ON`).

| FK Column | On Table | References | Cardinality | Notes |
|---|---|---|---|---|
| `identity_id` | `identity_version` | `identity(identity_id)` | Many-to-one | One identity has many versions over time |
| `identity_id` | `identity_risk_version` | `identity(identity_id)` | Many-to-one | Independent versioning of risk classification |
| `identity_id` | `tax_identifier` | `identity(identity_id)` | Many-to-one | Multiple tax IDs across jurisdictions |
| `identity_id` | `identity_address` | `identity(identity_id)` | Many-to-one | One identity may have several address links |
| `address_id` | `identity_address` | `address(address_id)` | Many-to-one | One address record may be shared across links |
| `address_id` | `account_version` | `address(address_id)` | Many-to-one | Optional postal address on an account version |
| `account_id` | `account_owner` | `account(account_id)` | Many-to-one | An account has one or more owner records over time |
| `identity_id` | `account_owner` | `identity(identity_id)` | Many-to-one | One identity may be an owner on multiple accounts |
| `default_bucket_id` | `account` | _(no FK constraint)_ | One-to-one (logical) | No FK by design — avoids circular insert dependency between `account` and `bucket_definition`. Set once after bucket creation via `SetDefaultBucket`. |
| `account_id` | `account_version` | `account(account_id)` | Many-to-one | Many bi-temporal versions per account |
| `account_id` | `external_identifier` | `account(account_id)` | Many-to-one | Multiple external ID schemes per account |
| `account_id` | `standing_order` | `account(account_id)` | Many-to-one | Multiple standing orders per account |
| `account_id` | `direct_debit_mandate` | `account(account_id)` | Many-to-one | Multiple mandates per account |
| `account_id` | `account_usability_state` | `account(account_id)` | Many-to-one | System-time versioned state; one current row per account |
| `account_id` | `bucket_definition` | `account(account_id)` | Many-to-one | One account has one or more buckets |
| `bucket_id` | `bucket_version` | `bucket_definition(bucket_id)` | Many-to-one | Many bi-temporal versions per bucket |
| `rule_set_id` | `bucket_version` | `bucket_rule_set(rule_set_id)` | Many-to-one | Many bucket versions may reference the same rule set |
| `bucket_id` | `bucket_balance` | `bucket_definition(bucket_id)` | Many-to-one | System-time versioned balance; one current row per bucket |
| `account_id` | `bucket_balance` | `account(account_id)` | Many-to-one | Denormalised for account-level balance queries |
| `bucket_id` | `daily_balance_snapshot` | `bucket_definition(bucket_id)` | Many-to-one | One snapshot per bucket per business day (plus corrections) |
| `account_id` | `daily_balance_snapshot` | `account(account_id)` | Many-to-one | Denormalised |
| `identity_id` | `kyc_trigger_event` | `identity(identity_id)` | Many-to-one | Many trigger events per identity |
| `identity_id` | `kyc_record` | `identity(identity_id)` | Many-to-one | Many reviews per identity |
| `kyc_record_id` | `kyc_check` | `kyc_record(kyc_record_id)` | Many-to-one | Many checks per review |
| `kyc_record_id` | `kyc_document` | `kyc_record(kyc_record_id)` | Many-to-one | Many documents per review |
| `account_id` | `transaction_record` | `account(account_id)` | Many-to-one | Many transactions per account |
| `bucket_id` | `ledger_entry` | `bucket_definition(bucket_id)` | Many-to-one | Many entries per bucket |
| `account_id` | `ledger_entry` | `account(account_id)` | Many-to-one | Denormalised |
| `transaction_id` | `ledger_entry` | `transaction_record(transaction_id)` | Many-to-one | One transaction has 2+ entries |
| `account_id` | `fx_conversion_request` | `account(account_id)` | Many-to-one | Many FX requests per account |
| `account_id` | `sweep_rule_definition` | `account(account_id)` | Many-to-one | Many sweep rules per account |
| `rule_id` | `sweep_execution` | `sweep_rule_definition(rule_id)` | Many-to-one | Many executions per rule |
| `account_id` | `sweep_execution` | `account(account_id)` | Many-to-one | Denormalised |

---

## 4. Bi-temporal Design

### Concept

The system uses **bi-temporal versioning** on all entities where both historical accuracy and the ability to correct past mistakes are required. Every bi-temporal table has four temporal columns:

| Column | Axis | Meaning |
|---|---|---|
| `vt_from` | Valid-time | The real-world start of the period during which this fact was true |
| `vt_to` | Valid-time | The real-world end of the period. NULL = still true today |
| `st_from` | System-time | When the system first recorded this row |
| `st_to` | System-time | When the system superseded this row. NULL = this is the current system view |

The combination of both axes means:

- **Current fact**: `vt_to IS NULL AND st_to IS NULL`
- **Historical fact (as-was)**: `vt_to IS NULL AND st_from <= T AND (st_to IS NULL OR st_to > T)` for some past system time T
- **Correction**: The old row gets `st_to` set; a new row is inserted with the same `vt_from`/`vt_to` but a corrected value and a new `st_from`
- **Backdating**: A new row is inserted with `vt_from` in the past and `vt_to` set to the date of the change; simultaneously the previous current row has its `vt_from` updated

### Example: identity_version

Suppose customer Jane Doe changes her name from "Jane Smith" after marriage on 1 March 2026. The system records this on 5 March 2026.

**Before the name change (original record):**

```
version_id: v1
identity_id: identity-001
vt_from:  2020-01-15   -- when Jane opened her account
vt_to:    NULL         -- still her legal name (at the time)
st_from:  2020-01-15   -- when we first recorded it
st_to:    NULL         -- current system view
legal_name: "Jane Smith"
```

**After recording the name change on 5 March 2026:**

The system closes the old version (sets `vt_to` and `st_to`) and inserts a new version:

```
-- Old row updated:
version_id: v1
vt_from:  2020-01-15
vt_to:    2026-03-01   -- valid until the marriage date
st_from:  2020-01-15
st_to:    2026-03-05   -- superseded when we recorded the change
legal_name: "Jane Smith"

-- New current row:
version_id: v2
identity_id: identity-001
vt_from:  2026-03-01   -- her new name was true from the marriage date
vt_to:    NULL         -- still current
st_from:  2026-03-05   -- when we recorded it
st_to:    NULL         -- current system view
legal_name: "Jane Doe"
```

This allows the system to answer:

- "What is Jane's name today?" → query `vt_to IS NULL AND st_to IS NULL`
- "What was Jane's name on 2025-01-01?" → query `vt_from <= 2025-01-01 AND (vt_to IS NULL OR vt_to > 2025-01-01) AND st_to IS NULL`
- "What did we think Jane's name was on 4 March 2026?" → query `st_from <= 2026-03-04 AND (st_to IS NULL OR st_to > 2026-03-04)` for the most recent `st_from`

Tables using bi-temporal versioning:

- `address`, `identity_version`, `identity_risk_version`, `tax_identifier`, `identity_address`
- `end_of_day_config`
- `account_version`, `external_identifier`, `standing_order`, `direct_debit_mandate`
- `bucket_version`
- `sweep_rule_definition`

Tables using system-time-only versioning (st_from/st_to, no vt columns):

- `account_owner`, `account_usability_state`, `bucket_balance`
- `kyc_trigger_event`, `kyc_record`, `kyc_check`, `kyc_document`
- `transaction_record`, `ledger_entry`
- `fx_conversion_request`
- `sweep_execution`

Tables that are immutable once written (no versioning beyond the initial insert):

- `identity`, `account`, `bucket_definition`
- `bucket_rule_set`, `interest_structure`, `fee_schedule`, `overdraft_config`
- `kyc_jurisdiction_rule_set`, `kyc_trigger_rule_set`, `sweep_policy`
- `fx_rate_record`, `daily_balance_snapshot`, `sweep_execution`, `ledger_entry`

---

## 5. Insertion Ordering

Because `account.default_bucket_id` has no FK constraint, the correct FK-safe insertion order for creating an account with its default bucket is:

**Step 1: identity** (no dependencies)

```
INSERT INTO identity (identity_id, identity_type, created_at, created_by)
```

**Step 2: identity_version** (depends on identity)

```
INSERT INTO identity_version (version_id, identity_id, ...)
```

**Step 3: bucket_rule_set** (no dependencies — immutable config, created ahead of time or as part of product setup)

```
INSERT INTO bucket_rule_set (rule_set_id, ...)
```

**Step 4: account + account_owner** (account depends on nothing except pre-generated IDs; account_owner depends on account and identity)

```
INSERT INTO account (account_id, ownership_type, default_bucket_id='', ...)
INSERT INTO account_owner (owner_record_id, account_id, identity_id, ...)  -- one row per owner
```

**Step 5: bucket_definition** (depends on account)

```
INSERT INTO bucket_definition (bucket_id, account_id, ...)
```

**Step 6: bucket_version** (depends on bucket_definition and bucket_rule_set)

```
INSERT INTO bucket_version (version_id, bucket_id, rule_set_id, ...)
```

**Step 7: bucket_balance** (depends on bucket_definition and account)

```
INSERT INTO bucket_balance (balance_id, bucket_id, account_id, ...)
```

**Step 8: account_version** (depends on account; optionally references address)

```
INSERT INTO account_version (version_id, account_id, ...)
```

**Step 9: UPDATE account.default_bucket_id** (set to the bucket_id created in step 5)

```
UPDATE account SET default_bucket_id=? WHERE account_id=?
```

This entire sequence is executed atomically by `Store.InsertAccountWithDefaultBucket(...)`, which wraps steps 4–8 in a single transaction. The `SetDefaultBucket(...)` call (step 9) is separate, or the UUID can be pre-assigned at step 4 if the caller generates it before the transaction begins.

---

## 6. Chain Hash Tokens

### Purpose

Several tables include a `chain_token TEXT NOT NULL` column. This column contains an ECDSA P-256 digital signature over a canonical hash of the row's content concatenated with the `chain_token` of the immediately preceding row for that entity. This creates a cryptographic chain that detects any silent modification to historical records.

### Tables with chain tokens

| Table | Chain scope |
|---|---|
| `address` | Per address record |
| `identity_version` | Per identity (chained in `st_from` order) |
| `identity_risk_version` | Per identity |
| `account_version` | Per account |
| `bucket_version` | Per bucket |
| `ledger_entry` | Per bucket (chained in `booking_datetime` / `st_from` order) |

### How a token is computed

For a new row being inserted:

1. Retrieve the `chain_token` from the most recent prior row for the same entity (the "prior token"). For the very first row (genesis), use an empty string or a well-known sentinel.
2. Compute a canonical byte representation of the new row's content (all significant columns in a defined order).
3. Hash: `digest = SHA-256(row_bytes || prior_token_bytes)`
4. Sign: `chain_token = ECDSA-P256-Sign(private_key, digest)` encoded as base64.

### Verification

To verify the chain for a bucket's ledger entries:

1. Retrieve all entries for the bucket ordered by `booking_datetime ASC, st_from ASC`.
2. For each entry, recompute the digest from the row content and the previous token.
3. Verify the stored `chain_token` signature against the institution's ECDSA P-256 public key.
4. If any signature fails, a row has been tampered with. The position of the first failure identifies the affected row.

### Design intent

Chain tokens are not a substitute for database access controls. They provide an independent, out-of-band audit trail: even if a database administrator alters a historical row directly, the broken chain is detectable by any party holding the public key. This is particularly important for the `ledger_entry` table, where the chain provides cryptographic proof that the posted financial history has not been retroactively altered.
