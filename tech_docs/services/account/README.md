# AccountService

`AccountService` is an **interface** defined in `service/service.go`. The default implementation is the unexported `accountService` struct in `service/account.go`.

Accessed via `bank.Account()`. To inject a custom implementation pass `service.WithAccountService(impl)` to `corebanking.Open` or `corebanking.OpenWithKey`.

Manages account lifecycle: opening, status transitions (PENDING → ACTIVE), and usability state tracking.

---

## Overview

An **Account** is the top-level financial container. It is always opened in `PENDING` status and contains exactly one **Default Bucket** created atomically at opening. Accounts transition to `ACTIVE` via `ActivateAccount`.

Every mutable attribute is stored in a bi-temporal `account_version` record. The account's usability state (whether it can be used for transactions) is maintained separately in `account_usability_state` and is recomputed by the KYC service.

Accounts support three ownership models:

| Type | Owners | Mutability | Close rule |
|---|---|---|---|
| `SOLE` | Exactly 1 | Immutable | Only owner can close |
| `JOINT` | Exactly 2 | Immutable | Either owner can close |
| `MULTIPLE` | ≥ 1 | Mutable via `ChangeOwners` | Any owner can close |

For `JOINT` and `MULTIPLE` accounts the usability level is the **worst-case** across all current owners' KYC states (`RecomputeUsability` re-evaluates on every `ActivateAccount`, owner change, and KYC completion).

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
| `OwnerIdentityIDs` | []model.ID | Yes | Owner identity IDs — 1 for SOLE, exactly 2 for JOINT, ≥1 for MULTIPLE |
| `OwnershipType` | model.OwnershipType | Yes | `SOLE`, `JOINT`, or `MULTIPLE` |
| `AccountName` | string | Yes | Display name |
| `ProductCode` | string | No | Product classification (e.g. `RETAIL_CURRENT`) |
| `Currency` | finance.Currency | Yes | Becomes the Default Bucket currency; obtain via `finance.Get("GBP")` |
| `PrincipalID` | model.ID | Yes | Operator |
| `CorrelationID` | model.ID | Yes | Trace ID |

**Atomically writes** (single transaction):
1. `account` (with `default_bucket_id` pre-known; no FK constraint on this column by design)
2. `account_owner` row per `OwnerIdentityIDs` entry
3. `bucket_definition` → `bucket_version` → `bucket_balance`
4. `account_version`

Then, in a separate transaction:
5. `account_usability_state` (initial state: `BLOCKED`, reason: `KYC_IDENTITY_JURISDICTION_FAILED`)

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

Transitions a `PENDING` account to `ACTIVE`. Validates that the account is currently `PENDING`. Closes the existing version and inserts a new `ACTIVE` version.

- **SOLE accounts**: usability is forced to `FULL` directly (preserving existing behaviour).
- **JOINT / MULTIPLE accounts**: calls `KYCService.RecomputeUsability` to derive usability from the worst-case KYC state across all current owners. Usability will be `FULL` only once every owner has passed KYC in their active jurisdictions.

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

### `CloseAccount(ctx, CloseAccountRequest) error`

Closes an active account. Atomically closes all current owner records and inserts a `CLOSED` account version.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `AccountID` | model.ID | Yes | Account to close |
| `InitiatedByOwnerID` | model.ID | Yes | Must be a current owner |
| `ResidualFundsAccountID` | model.ID | Yes | External account to receive residual funds (recorded for audit; actual transfer is caller's responsibility) |
| `PrincipalID` | model.ID | Yes | Executing actor |
| `CorrelationID` | model.ID | Yes | Trace ID |
| `CloseReason` | string | No | Audit reason |

**Writes**: closes all `account_owner` records, closes `account_version`, inserts `CLOSED` version with `residual_funds_account_id`

**Events emitted**: `AccountClosed`

---

### `ChangeOwners(ctx, ChangeOwnersRequest) error`

Atomically adds and removes owners on a `MULTIPLE` account. Removes first, then adds, in a single transaction. Calls `RecomputeUsability` after committing.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `AccountID` | model.ID | Yes | Must be a `MULTIPLE` account |
| `AddIdentityIDs` | []model.ID | No | Identities to add; must not already be current owners |
| `RemoveIdentityIDs` | []model.ID | No | Identities to remove; must be current owners |
| `InitiatedByOwnerID` | model.ID | Yes | Requesting owner; must be current; must not appear in either list |
| `PrincipalID` | model.ID | Yes | Executing actor |
| `CorrelationID` | model.ID | Yes | Trace ID |
| `ChangeReason` | string | No | Audit reason |

**Constraints**: at least one of `AddIdentityIDs` / `RemoveIdentityIDs` must be non-empty; result must leave ≥ 1 owner.

**Events emitted**: `AccountOwnerRemoved` per removed identity, `AccountOwnerAdded` per added identity

---

### `CurrentOwners(ctx, accountID) ([]*model.AccountOwner, error)`

Returns all current (active) owners of an account (`st_to IS NULL`), ordered by `st_from` ascending.

---

### `CreateStandingOrder(ctx, CreateStandingOrderRequest) (*model.StandingOrder, error)`

Creates a recurring payment instruction on an account.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `AccountID` | model.ID | Yes | Owning account |
| `AmountMinor` | int64 | Yes | Payment amount in currency minor units |
| `Currency` | finance.Currency | Yes | Payment currency; obtain via `finance.Get("GBP")` |
| `Frequency` | model.PaymentFrequency | Yes | e.g. `MONTHLY`, `WEEKLY` |
| `FirstPayment` | time.Time | Yes | Date of first payment |
| `PrincipalID` | model.ID | Yes | Operator |
| `RecordReason` | string | No | Audit note |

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

Initial state at account opening is `BLOCKED`. For SOLE accounts, transitions to `FULL` on `ActivateAccount`. For JOINT/MULTIPLE accounts, `ActivateAccount` calls `RecomputeUsability` — the result depends on owners' KYC states. KYC outcomes can further restrict usability at any time (managed by `KYCService`).

---

## FK Insertion Ordering

The `Open` method calls `store.InsertAccountWithDefaultBucket` which inserts in this order within one transaction:

```
identity (must pre-exist)
  └─ account (default_bucket_id known but no FK constraint)
       ├─ account_owner (one row per OwnerIdentityIDs entry)
       ├─ bucket_definition (FK → account)
       │    ├─ bucket_version (FK → bucket_definition)
       │    └─ bucket_balance (FK → account, bucket_definition)
       └─ account_version (FK → account)
```

`bucket_rule_set` is inserted before the transaction in a separate call.

---

## Error Conditions

| Error | Condition |
|---|---|
| `account_name and currency are required` | `AccountName` empty or `Currency` invalid |
| `SOLE accounts require exactly 1 owner` | Wrong owner count for `SOLE` |
| `JOINT accounts require exactly 2 owners` | Wrong owner count for `JOINT` |
| `MULTIPLE accounts require at least 1 owner` | No owners supplied for `MULTIPLE` |
| `duplicate owner identity IDs` | Same ID appears more than once in `OwnerIdentityIDs` |
| `account is not PENDING (status: X)` | `ActivateAccount` on non-PENDING account |
| `not a MULTIPLE account` | `ChangeOwners` on SOLE or JOINT account |
| `initiating owner is not a current owner` | `InitiatedByOwnerID` not in active owner set |
| `initiating owner must not appear in add or remove list` | Initiator in add/remove list |
| `would remove all owners` | Result of removes+adds leaves zero owners |
| `identity X is already a current owner` | Add of existing owner |
| `identity X is not a current owner` | Remove of non-owner |
| `operation timed out` | `TxTimeout` exceeded |
