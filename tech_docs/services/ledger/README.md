# LedgerService

`LedgerService` is an **interface** defined in `service/service.go`. The default implementation is the unexported `ledgerService` struct in `service/ledger.go`.

Accessed via `bank.Ledger()`. To inject a custom implementation pass `service.WithLedgerService(impl)` to `corebanking.Open` or `corebanking.OpenWithKey`.

Implements double-entry bookkeeping: every balance-affecting operation posts a symmetric debit/credit pair. All ledger entries are immutable once written; corrections are separate reversal entries.

---

## Overview

The ledger enforces:
- **Double-entry invariant**: every operation produces exactly one DEBIT and one CREDIT entry.
- **Balance atomicity**: entries and balance updates are written in the same database transaction.
- **TOCTOU safety**: all reads, validations, and writes for a single operation share one database transaction, so no concurrent operation can alter the state between a validation read and the corresponding write.
- **Chain integrity**: each entry has a chain token linking it to the previous entry for the same bucket, computed within the same transaction.
- **Rule set enforcement**: debit limits, balance minimums, allowed origins.
- **Same-currency enforcement** for `PostTransfer` (use `PostFXTransfer` for cross-currency).

---

## Configuration

| Option | Default | Description |
|---|---|---|
| `TxTimeout` | 10 s | Per-operation timeout |
| `WithLedgerService(impl)` | default impl | Replaces the default implementation |

---

## Public Methods

### `PostExternalCredit(ctx, PostExternalCreditRequest) (*PostExternalCreditResult, error)`

Records an inbound payment from outside the system. Posts a DEBIT to a system contra-account and a CREDIT to the specified bucket.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `AccountID` | model.ID | Yes | Owning account |
| `BucketID` | model.ID | Yes | Destination bucket |
| `Amount` | finance.Money | Yes | Inbound amount with embedded currency; obtain via `finance.New(amountMinor, currency)` |
| `PaymentReference` | string | No | External payment reference |
| `Narrative` | string | No | Human-readable description |
| `PrincipalID` | model.ID | Yes | Operator |
| `CorrelationID` | model.ID | Yes | Trace ID |

**Validates**: account is `ACTIVE`; bucket matches account; currency matches bucket.

**Atomically writes** (single transaction): `transaction_record`, `ledger_entry` (DEBIT + CREDIT), updated `bucket_balance`.

**Events emitted**: `TRANSACTION_POSTED`

---

### `PostTransfer(ctx, PostTransferRequest) (*PostTransferResult, error)`

Posts an inter-bucket transfer within the same account and same currency. Enforces BucketRuleSet constraints on the source bucket.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `AccountID` | model.ID | Yes | Owning account |
| `FromBucketID` | model.ID | Yes | Source bucket |
| `ToBucketID` | model.ID | Yes | Destination bucket |
| `Amount` | finance.Money | Yes | Transfer amount with embedded currency; currency must match both buckets |
| `OriginType` | model.OriginType | Yes | e.g. `OWNER_TRANSFER`, `SWEEP_EXECUTION` |
| `PrincipalID` | model.ID | Yes | Operator |
| `CorrelationID` | model.ID | Yes | Trace ID |
| `Narrative` | string | No | Description |
| `FXConvID` | model.ID | No | Set when this is an FX conversion leg |
| `SweepExecID` | model.ID | No | Set when this is a sweep leg |
| `ValueDate` | time.Time | No | Defaults to now |

**Validates**:
- Account is `ACTIVE`
- Currencies match
- Available balance ≥ amount (checks `available_balance`, not just `current_balance`)
- RuleSet: `min_balance`, daily debit limit, monthly debit limit, `allowed_debit_origins`

**Atomically writes**: `transaction_record`, 2× `ledger_entry`, 2× updated `bucket_balance`.

**Events emitted**: `TRANSACTION_POSTED`

**Result fields**

| Field | Description |
|---|---|
| `Transaction` | The `transaction_record` |
| `DebitEntry` | DEBIT entry on `FromBucketID` |
| `CreditEntry` | CREDIT entry on `ToBucketID` |
| `FromBalance` | Updated balance for source bucket |
| `ToBalance` | Updated balance for destination bucket |

---

### `PostFXTransfer(ctx, PostFXTransferRequest) (*PostFXTransferResult, error)`

Posts a cross-currency double-entry. Used exclusively by `FXService.ExecuteConversion`. Source and target amounts are pre-calculated by FXService.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `AccountID` | model.ID | Yes | Owning account |
| `FromBucketID` | model.ID | Yes | Source (debit) bucket |
| `ToBucketID` | model.ID | Yes | Target (credit) bucket |
| `SourceAmount` | finance.Money | Yes | Amount debited from source bucket (currency embedded) |
| `TargetAmount` | finance.Money | Yes | Amount credited to target bucket (currency embedded) |
| `FXConvID` | model.ID | Yes | FX conversion request ID |
| `PrincipalID` | model.ID | Yes | Operator |
| `CorrelationID` | model.ID | Yes | Trace ID |
| `Narrative` | string | No | Description |

**Atomically writes**: `transaction_record`, 2× `ledger_entry` (different currencies), 2× updated `bucket_balance`.

---

### `GetBalance(ctx, bucketID) (*model.BucketBalance, error)`

Returns the current balance (`st_to IS NULL`).

### `GetLedgerEntry(ctx, entryID) (*model.LedgerEntry, error)`

Returns a single ledger entry by ID.

### `BucketHistory(ctx, bucketID, from, to) ([]*model.LedgerEntry, error)`

Returns all ledger entries for a bucket in the given time range, ordered by `booking_datetime`.

### `ReverseEntry(ctx, entryID, principalID, correlationID, reason) (*PostTransferResult, error)`

Reverses an existing ledger entry by posting an offsetting entry. Marks the original entry `is_reversed = true` and links both entries via `reversal_entry_id` / `related_entry_id`.

---

## Balance Model

Each `model.BucketBalance` struct returned by `GetBalance` contains:

| Field | Go type | Description |
|---|---|---|
| `CurrentBalance` | `finance.Money` | Booked balance (all settled entries); use `.Amount()` for the integer minor-unit value and `.String()` for display |
| `AvailableBalance` | `finance.Money` | `current_balance - reserved_amount` |
| `ReservedAmount` | `finance.Money` | Amount held for pending operations |
| `AccruedInterest` | `finance.Money` | Interest accumulated since last payment |

All monetary fields carry the bucket's currency within the `finance.Money` value. The persistence layer stores these as separate `amount_minor INTEGER` + `currency TEXT` columns; `scanBucketBalance` reconstructs them via `finance.New(amountMinor, currency)`.
| `accrued_fees` | Fees accumulated since last payment |

`PostTransfer` checks `available_balance ≥ amount`, not just `current_balance`, ensuring reserved amounts are protected.

---

## Chain Token Design

Each `ledger_entry.chain_token` is sealed over:

```json
{
  "entry_id":    "<entry_id>",
  "bucket_id":   "<bucket_id>",
  "amount":      "<amount_minor>",
  "entry_type":  "DEBIT|CREDIT",
  "balance_after": "<balance_after>"
}
```

The prior token is fetched from `LastLedgerEntryForBucket` within the same database transaction as the write, so the chain is always built over a consistent view of the ledger.

---

## Atomicity and Concurrency Safety

### The problem: TOCTOU races

Prior to the current implementation, each ledger-mutating method followed a two-phase pattern:

1. **Read phase** — load balances, bucket/account versions, and rule sets using ordinary pool connections.
2. **Write phase** — open a separate transaction and commit the entries and balance updates.

Because these phases ran in different database transactions, a concurrent operation executing between them could:

- **Double-spend**: reduce an account's balance between the balance read that passed the `INSUFFICIENT_FUNDS` check and the write that applied the debit.
- **Bypass rule-set limits**: a second debit could be posted to a bucket after the daily-limit check passed but before the first debit was committed, causing both to slip through.
- **Use stale state**: a bucket could be closed or its version changed between validation and write.
- **Corrupt the chain**: a second entry could be committed between `LastLedgerEntryForBucket` and the insert of the new entry, producing a broken prior-token link.

`computeLedgerChain` and `validateDebit` compounded this by each opening their own throw-away transactions (`BeginTx` / immediate `Rollback`) purely to issue reads — wasteful and still racing.

Additionally, `ReverseEntry` called `PostTransaction` and then `MarkEntryReversed` as two **separate** transactions. If the process died or the second call failed after the first committed, the reversal entry would exist in the ledger without the original being marked reversed, leaving the data in an inconsistent state.

### Current approach: one transaction per operation

Every ledger-mutating method now wraps its entire body — reads, validations, chain computation, and writes — inside a single `store.WithTx` call. The flow for each method is:

```text
WithTx {
    read account/bucket versions (Tx-aware)
    read current balances (Tx-aware)
    validate rule sets (Tx-aware)
    compute new balances
    fetch prior chain token (Tx-aware, same tx)
    seal chain token
    write transaction_record + ledger_entry rows + bucket_balance rows
    [ReverseEntry only] update is_reversed on original entry
}
```

All reads use dedicated `*Tx` store methods (`CurrentAccountVersionTx`, `CurrentBucketBalanceTx`, `GetBucketRuleSetTx`, `LastLedgerEntryForBucket`, etc.) that execute against the open `*sql.Tx` rather than acquiring a new connection from the pool. This is required for correctness on single-connection backends like SQLite: calling a non-Tx store method inside a `WithTx` callback would attempt to acquire a second connection while the transaction already holds the only one, causing a deadlock.

### Tx-aware store methods

The following methods were added to support in-transaction reads:

| Package | Method | Reads from |
|---|---|---|
| `sqlstore` | `CurrentAccountVersionTx` | `account_version` |
| `sqlstore` | `GetBucketDefinitionTx` | `bucket_definition` |
| `sqlstore` | `CurrentBucketVersionTx` | `bucket_version` |
| `sqlstore` | `CurrentBucketBalanceTx` | `bucket_balance` |
| `sqlstore` | `GetBucketRuleSetTx` | `bucket_rule_set` |
| `sqlstore` | `GetOverdraftConfigTx` | `overdraft_config` |
| `sqlstore` | `GetLedgerEntryTx` | `ledger_entry` |
| `sqlstore` | `PostTransactionInTx` | writes `transaction_record`, `ledger_entry`, `bucket_balance` |
| `sqlstore` | `MarkEntryReversedInTx` | updates `ledger_entry.is_reversed` |

The pre-existing `LastLedgerEntryForBucket` and `DailyDebitTotal` already accepted a `*sql.Tx` and are used unchanged.

### `computeLedgerChain` and `validateDebit`

Both internal helpers now accept a `*sql.Tx` parameter and forward it to their store calls:

- `computeLedgerChain(ctx, tx, ...)` — passes `tx` to `LastLedgerEntryForBucket`; no longer opens its own transaction.
- `validateDebit(ctx, tx, ...)` — passes `tx` to `GetBucketRuleSetTx` and `DailyDebitTotal`; no longer opens its own transaction for the daily-limit query.

### What is not changed

The public `PostTransaction` and `MarkEntryReversed` methods are retained unchanged; they are used by the sweep and EoD paths that manage their own transaction lifecycles. All read-only methods (`GetBalance`, `GetEntry`, `ListEntries`) are unaffected.

---

## Rule Set Enforcement

`PostTransfer` enforces the following `bucket_rule_set` fields on the **source** bucket:

| Rule field | Enforced as |
|---|---|
| `min_balance` | Error if `available_balance - amount < min_balance` |
| `daily_debit_limit` | Error if `DailyDebitTotal + amount > daily_debit_limit` |
| `monthly_debit_limit` | Error if monthly total would exceed limit |
| `allowed_debit_origins` | Error if `OriginType` not in allowed list |

---

## Error Conditions

| Error | Condition |
|---|---|
| `transfer amount must be positive` | `AmountMinor ≤ 0` |
| `ACCOUNT_NOT_ACTIVE` | Account not in ACTIVE status |
| `INSUFFICIENT_FUNDS` | `available_balance < amount` |
| `DAILY_DEBIT_LIMIT_EXCEEDED` | Daily limit would be exceeded |
| `MONTHLY_DEBIT_LIMIT_EXCEEDED` | Monthly limit would be exceeded |
| `DEBIT_ORIGIN_NOT_ALLOWED` | Origin type not in rule set's allowed list |
| `MIN_BALANCE_BREACH` | Transfer would drop below minimum balance |
| `operation timed out` | `TxTimeout` exceeded |
