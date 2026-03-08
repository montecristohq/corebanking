# AccountService

`AccountService` is an **interface** defined in `service/service.go`. The default implementation is the unexported `accountService` struct in `service/account.go`.

Accessed via `bank.Account()`. To inject a custom implementation pass `service.WithAccountService(impl)` to `corebanking.Open` or `corebanking.OpenWithKey`.

Manages account lifecycle: opening, status transitions (PENDING → ACTIVE), and usability state tracking.

---

## Overview

An **Account** is the top-level financial container. It is always opened in `PENDING` status and contains exactly one **Default Bucket** created atomically at opening. Accounts transition to `ACTIVE` via `ActivateAccount`.

Every mutable attribute is stored in a bi-temporal `account_version` record. The account's usability state (whether it can be used for transactions) is maintained separately in `account_usability_state` and is recomputed by the KYC service.

---

## Configuration

| Option | Default | Description |
|---|---|---|
| `TxTimeout` | 10 s | Per-operation timeout |
| `MaxBucketsPerAccount` | 20 | Enforced by `BucketService.CreateBucket` |
| `WithAccountService(impl)` | default impl | Replaces the default implementation |

---

## Public Methods

### `Open(ctx, OpenAccountRequest) (*OpenAccountResult, error)`

Opens a new account with a Default Bucket and initial `PENDING` status. The entire operation is **atomic**: account, bucket definition, bucket version, bucket balance, and account version are all inserted in a single database transaction (FK-safe order: account first, then bucket).

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `OwnerIdentityID` | model.ID | Yes | FK → `identity.identity_id` |
| `AccountName` | string | Yes | Display name |
| `ProductCode` | string | No | Product classification (e.g. `RETAIL_CURRENT`) |
| `AddressID` | model.ID | No | Jurisdiction address (FK → `address.address_id`) |
| `EoDConfigID` | model.ID | No | End-of-day configuration |
| `Currency` | string | Yes | ISO-4217; becomes the Default Bucket currency |
| `PrincipalID` | model.ID | Yes | Operator |
| `CorrelationID` | model.ID | Yes | Trace ID |

**Atomically writes** (single transaction):
1. `account` (with `default_bucket_id` pre-known; no FK constraint on this column by design)
2. `bucket_definition` → `bucket_version` → `bucket_balance`
3. `account_version`

Then, in separate transactions:
4. `account_usability_state` (initial state: `BLOCKED`, reason: `KYC_IDENTITY_JURISDICTION_FAILED`)

**Result fields**

| Field | Description |
|---|---|
| `Account` | Core account record |
| `Version` | First `account_version` with status `PENDING` |
| `DefaultBucket` | The created `bucket_definition` |
| `Balance` | Initial `bucket_balance` (all zeros) |

**Events emitted**: `ACCOUNT_CREATED`

---

### `ActivateAccount(ctx, accountID, principalID, correlationID) error`

Transitions a `PENDING` account to `ACTIVE`. Validates that the account is currently `PENDING`. Closes the existing version and inserts a new `ACTIVE` version. Updates `account_usability_state` to `FULL`.

**Writes**: closes `account_version`, inserts new `account_version`, upserts `account_usability_state`

**Events emitted**: `ACCOUNT_STATUS_CHANGED`

**Error**: Returns error if account is not `PENDING`.

---

### `GetAccount(ctx, id) (*model.Account, error)`

Returns the account core record.

### `CurrentVersion(ctx, id) (*model.AccountVersion, error)`

Returns the current bi-temporal account version (`vt_to IS NULL AND st_to IS NULL`).

### `CurrentUsability(ctx, accountID) (*model.AccountUsabilityState, error)`

Returns the current usability state for an account.

---

## Account Status Lifecycle

```
PENDING ──ActivateAccount──> ACTIVE ──> DORMANT
                                  └──> SUSPENDED
                                  └──> CLOSED
```

Only `PENDING → ACTIVE` is implemented in `AccountService`. Further transitions require direct version management.

---

## Usability Levels

| Level | Meaning |
|---|---|
| `FULL` | All operations permitted |
| `LIMITED` | Restricted operations |
| `INBOUND_ONLY` | Credits only |
| `READ_ONLY` | No transactions |
| `BLOCKED` | No operations |

Initial state at account opening is `BLOCKED`. Transitions to `FULL` on `ActivateAccount`. KYC outcomes can further restrict usability (managed by `KYCService`).

---

## FK Insertion Ordering

The `Open` method calls `store.InsertAccountWithDefaultBucket` which inserts in this order within one transaction:

```
identity (must pre-exist)
  └─ account (default_bucket_id known but no FK constraint)
       └─ bucket_definition (FK → account)
            ├─ bucket_version (FK → bucket_definition)
            ├─ bucket_balance (FK → account, bucket_definition)
            └─ account_version (FK → account)
```

`bucket_rule_set` is inserted before the transaction in a separate call.

---

## Error Conditions

| Error | Condition |
|---|---|
| `owner_identity_id, account_name, and currency are required` | Validation failure |
| `account is not PENDING (status: X)` | `ActivateAccount` on non-PENDING account |
| `operation timed out` | `TxTimeout` exceeded |
