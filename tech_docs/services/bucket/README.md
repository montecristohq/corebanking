# BucketService

`BucketService` is an **interface** defined in `service/service.go`. The default implementation is the unexported `bucketService` struct in `service/bucket.go`.

Accessed via `bank.Bucket()`. To inject a custom implementation pass `service.WithBucketService(impl)` to `corebanking.Open` or `corebanking.OpenWithKey`.

Manages bucket lifecycle: creation, configuration versioning, closure with residual-balance sweeps.

---

## Overview

A **Bucket** is a sub-account within an Account. Each account has exactly one immutable Default Bucket (created by `AccountService.Open`) plus up to `MaxBucketsPerAccount` additional buckets.

Buckets are typed via **TypeTraits** (e.g., `SAVINGS`, `NOTICE_PERIOD`, `FIXED_TERM`, `FOREIGN_CURRENCY`). Trait combinations are validated for compatibility. Each bucket has a **BucketRuleSet** governing balance limits, transaction limits, withdrawal rules, and maturity constraints.

---

## Configuration

| Option | Default | Description |
|---|---|---|
| `MaxBucketsPerAccount` | 20 | Maximum buckets including Default Bucket |
| `TxTimeout` | 10 s | Per-operation timeout |
| `WithBucketService(impl)` | default impl | Replaces the default implementation |

---

## Public Methods

### `CreateBucket(ctx, CreateBucketRequest) (*model.BucketDefinition, *model.BucketVersion, error)`

Creates a new non-default bucket on an active account.

**Validations**:
1. Trait compatibility (e.g. `TRANSACTIONAL` + `FIXED_TERM` are incompatible).
2. Trait-specific rule set requirements (see table below).
3. Account must be `ACTIVE`.
4. Bucket count < `MaxBucketsPerAccount`.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `AccountID` | model.ID | Yes | Owning account |
| `Currency` | finance.Currency | Yes | Immutable after creation; obtain via `finance.Get("GBP")` |
| `BucketName` | string | Yes | Display name |
| `TypeTraits` | []BucketTypeTrait | Yes | Type characteristics |
| `RuleSet` | *model.BucketRuleSet | No | If nil, a minimal rule set is created |
| `DisplayOrder` | int | No | UI ordering hint |
| `PrincipalID` | model.ID | Yes | Operator |
| `CorrelationID` | model.ID | Yes | Trace ID |
| `RecordReason` | string | No | Audit note |

**Writes**: `bucket_rule_set`, `bucket_definition`, `bucket_version`, `bucket_balance` (all three bucket rows in one atomic transaction)

**Events emitted**: `BUCKET_CREATED`

#### Trait-Specific Rule Set Requirements

| Trait | Required rule set fields |
|---|---|
| `NOTICE_PERIOD` | `withdrawal_notice_days` (non-nil) |
| `FIXED_TERM` | `maturity_date` (non-nil, future) |
| `INVESTMENT_WINDOW` | `investment_window_open` and `investment_window_close` |
| `ESCROW` | `escrow_purpose` and `escrow_release_condition` |

---

### `CloseBucket(ctx, CloseBucketRequest) error`

Closes a non-default bucket. Steps:

1. Validates bucket is not the Default Bucket.
2. Validates bucket status is `ACTIVE`.
3. Transitions bucket to `PENDING_CLOSURE` (new version, chained).
4. If residual balance > 0: sweeps to `TargetBucketID` (or Default Bucket if not specified) using `LedgerService.PostTransfer` (same-currency only; cross-currency returns an error).
5. Transitions bucket to `CLOSED` (new version, chained).

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `BucketID` | model.ID | Yes | Bucket to close |
| `TargetBucketID` | model.ID | No | Residual balance destination; defaults to Default Bucket |
| `PrincipalID` | model.ID | Yes | Operator |
| `CorrelationID` | model.ID | Yes | Trace ID |
| `RecordReason` | string | No | Audit note |

**Writes**: closes `bucket_version`, inserts `PENDING_CLOSURE` version, optionally posts transfer, closes version again, inserts `CLOSED` version

**Events emitted**: `BUCKET_CLOSED`

---

### `GetBalance(ctx, bucketID) (*model.BucketBalance, error)`

Returns the current balance record (`st_to IS NULL`).

### `GetDefinition(ctx, bucketID) (*model.BucketDefinition, error)`

Returns the bucket definition (immutable metadata).

### `CurrentVersion(ctx, bucketID) (*model.BucketVersion, error)`

Returns the current bi-temporal bucket version.

### `ListBuckets(ctx, accountID) ([]*model.BucketDefinition, error)`

Returns all bucket definitions for an account.

---

## Bucket Type Traits

| Trait | Description |
|---|---|
| `TRANSACTIONAL` | Standard current account bucket; Default Bucket always has this |
| `SAVINGS` | Savings product; may combine with below |
| `NOTICE_PERIOD` | Requires notice before withdrawal |
| `FIXED_TERM` | Locked until maturity date |
| `FOREIGN_CURRENCY` | Currency differs from account primary |
| `INVESTMENT_WINDOW` | Accepts deposits only in specified window |
| `ESCROW` | Held pending a defined release condition |
| `RESERVE` | Internal reserve; no customer-facing transactions |

---

## Bucket Status Lifecycle

```
ACTIVE ──CloseBucket──> PENDING_CLOSURE ──> CLOSED
```

`SUSPENDED` is possible via direct version management (not exposed in `BucketService`).

---

## Error Conditions

| Error | Condition |
|---|---|
| `INCOMPATIBLE_BUCKET_TRAITS` | Invalid trait combination |
| `MAX_BUCKETS_REACHED: limit is N` | Bucket count limit hit |
| `ACCOUNT_NOT_ACTIVE` | Account is not in ACTIVE status |
| `DEFAULT_BUCKET_CHANGE_NOT_PERMITTED` | Attempted to close Default Bucket |
| `BUCKET_NOT_ACTIVE` | Bucket already closed or suspended |
| `cross-currency bucket closure requires FX conversion` | TargetBucket has different currency |
| `operation timed out` | `TxTimeout` exceeded |
