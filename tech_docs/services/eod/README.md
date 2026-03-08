# EoDService

`EoDService` is an **interface** defined in `service/service.go`. The default implementation is the unexported `eodService` struct in `service/eod.go`.

Accessed via `bank.EoD()`. To inject a custom implementation pass `service.WithEoDService(impl)` to `corebanking.Open` or `corebanking.OpenWithKey`.

Implements End-of-Day (EoD) processing for the core banking system. Processes one account per call, producing balance snapshots for every active bucket and executing EOD-triggered sweeps.

---

## Overview

EoD processing is:
- **Per-account**: called once per account per business day.
- **Idempotent**: running twice for the same account and day produces a **correction snapshot** (`is_corrected = true`, `correction_of = <prior_snapshot_id>`) rather than a duplicate.
- **Non-fatal per bucket**: errors on individual buckets are emitted as events and the run continues.
- **Bounded**: protected by `EoDTimeout` (default 30 s).

---

## Configuration

| Option | Default | Description |
|---|---|---|
| `EoDTimeout` | 30 s | Maximum time for a full EoD run |
| `TxTimeout` | 10 s | Per-bucket transaction timeout |
| `WithEoDService(impl)` | default impl | Replaces the default implementation |

---

## Public Methods

### `RunEoD(ctx, RunEoDRequest) (*RunEoDResult, error)`

Runs EoD processing for a single account.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `AccountID` | model.ID | Yes | Account to process |
| `BusinessDay` | time.Time | Yes | Calendar date (UTC midnight) |
| `CutOffUTC` | time.Time | Yes | Exact cut-off moment (entries after this are next-day) |
| `EoDConfigID` | model.ID | No | FK → `end_of_day_config` |
| `PrincipalID` | model.ID | Yes | Operator |
| `CorrelationID` | model.ID | Yes | Trace ID |

**Processing steps per bucket** (see `processBucket`):

1. **Transaction 1** — atomically: assign `business_day` to unassigned entries up to `CutOffUTC`, then aggregate credit/debit counts and totals.
2. **Read** current balance and prior-day snapshot (for opening balance).
3. **Compute interest** if bucket has an `interest_structure_id`.
4. **Insert snapshot** (`daily_balance_snapshot`).
5. **Transaction 2** — if interest > 0: update `bucket_balance` with new accrued interest.

**After all buckets**: execute all active `EOD`-triggered sweep rules via `SweepService.ExecuteSweep`.

**Result fields**

| Field | Description |
|---|---|
| `AccountID` | The processed account |
| `BusinessDay` | The business day processed |
| `Snapshots` | Slice of produced snapshots (one per active bucket) |
| `SweepCount` | Number of sweep rules executed (COMPLETED or SKIPPED) |

**Writes**: `daily_balance_snapshot`, optionally `bucket_balance` (interest), `ledger_entry` business_day assignments, `sweep_execution` records

**Events emitted**: `EOD_COMPLETED` once per bucket (on error) + once for the account at end

---

### `GetSnapshot(ctx, bucketID, businessDay) (*model.DailyBalanceSnapshot, error)`

Returns the latest snapshot for a bucket on a given business day. If a correction exists, returns the correction.

---

## Snapshot Record

Each `daily_balance_snapshot` contains:

| Field | Description |
|---|---|
| `snapshot_id` | Unique ID |
| `bucket_id` | The bucket |
| `account_id` | The account |
| `business_day` | Calendar date (UTC) |
| `eod_config_id` | EoD configuration used |
| `cut_off_datetime` | Exact cut-off used |
| `opening_balance` | Prior day's closing balance (0 if first day) |
| `closing_balance` | Current balance at cut-off |
| `credit_count` / `credit_total` | Aggregated credits for the day |
| `debit_count` / `debit_total` | Aggregated debits for the day |
| `accrued_interest` | Interest accrued for the day |
| `currency` | Bucket currency |
| `produced_at` | When this snapshot was produced |
| `is_corrected` | `true` if this replaces a prior snapshot |
| `correction_of` | Prior snapshot ID (when `is_corrected = true`) |

**Uniqueness constraint**: `(bucket_id, business_day, is_corrected)` — there can be one normal and one correction snapshot per bucket per day.

---

## Interest Computation

If `bucket_version.interest_structure_id` is set, `computeInterest` is called:

1. Fetch `interest_structure` (tiered rates with `FromBalance`, `ToBalance`, `AnnualRate`).
2. Find the applicable tier: the last tier where `balance ≥ FromBalance` and (`ToBalance` is nil or `balance ≤ ToBalance`).
3. Compute: `accrued = floor(balance × annualRate / divisorDays)` where `divisorDays` comes from the accrual basis (default 365 for `ACT_365`).
4. Returns the accrued amount in minor units.

Interest is added to `bucket_balance.accrued_interest` but does **not** affect `current_balance` until payment.

---

## Idempotency

If a snapshot already exists for `(bucket_id, business_day)`:
- A new snapshot is inserted with `is_corrected = true` and `correction_of = existing.SnapshotID`.
- The original snapshot is **not** deleted or modified.

---

## Transactionality

EoD uses **two separate transactions** per bucket:

| Transaction | Operations |
|---|---|
| TX 1 | `AssignBusinessDay` (UPDATE ledger_entry) + `DayLedgerSummary` (SELECT aggregate) |
| TX 2 | `UpdateBucketBalance` (close old + insert new bucket_balance) |

This is because `AssignBusinessDay` and `DayLedgerSummary` require a `*sql.Tx` argument (they must be consistent). The balance update is a separate atomic operation immediately after.

---

## Domain Events

| Event type | Source | Data |
|---|---|---|
| `EOD_COMPLETED` | Per bucket (on error) | `error`, `bucket_id` |
| `EOD_COMPLETED` | Per account (at end) | `account_id`, `business_day`, `snapshot_count`, `sweep_count` |

---

## Error Conditions

| Error | Condition |
|---|---|
| `list buckets: ...` | Cannot fetch account's buckets |
| `EoD timeout after processing N buckets` | `EoDTimeout` exceeded mid-run |
| `RunEoD: operation timed out` | `EoDTimeout` exceeded at start |
| Per-bucket errors | Non-fatal; emitted as events, run continues |
