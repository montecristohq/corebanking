# LedgerService

`LedgerService` is an **interface** defined in `service/service.go`. The default implementation is the unexported `ledgerService` struct in `service/ledger.go`.

Accessed via `bank.Ledger()`. To inject a custom implementation pass `service.WithLedgerService(impl)` to `corebanking.Open` or `corebanking.OpenWithKey`.

Implements double-entry bookkeeping: every balance-affecting operation posts a symmetric debit/credit pair. All ledger entries are immutable once written; corrections are separate reversal entries.

---

## Overview

The ledger enforces:
- **Double-entry invariant**: every operation produces exactly one DEBIT and one CREDIT entry.
- **Balance atomicity**: entries and balance updates are written in the same database transaction.
- **Chain integrity**: each entry has a chain token linking it to the previous entry for the same bucket.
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
| `AmountMinor` | int64 | Yes | Positive amount in minor units |
| `Currency` | string | Yes | ISO-4217 |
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
| `AmountMinor` | int64 | Yes | Positive amount |
| `Currency` | string | Yes | Must match both buckets |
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
| `SourceAmountMinor` | int64 | Yes | Amount debited in source currency |
| `TargetAmountMinor` | int64 | Yes | Amount credited in target currency |
| `SourceCurrency` | string | Yes | Source currency |
| `TargetCurrency` | string | Yes | Target currency |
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

Each `bucket_balance` row contains:

| Field | Description |
|---|---|
| `current_balance` | Booked balance (all settled entries) |
| `available_balance` | `current_balance - reserved_amount` |
| `reserved_amount` | Amount held for pending operations |
| `accrued_interest` | Interest accumulated since last payment |
| `accrued_fees` | Fees accumulated since last payment |

`PostTransfer` checks `available_balance ≥ amount`, not just `current_balance`, ensuring reserved amounts are protected.

---

## Chain Token Design

Each `ledger_entry.chain_token` is sealed over:

```json
{
  "entry_id":    "<entry_id>",
  "bucket_id":   "<bucket_id>",
  "amount":      <amount_minor>,
  "entry_type":  "DEBIT|CREDIT",
  "balance_after": <balance_after>
}
```

The prior token is fetched from `LastLedgerEntryForBucket` within the same database transaction.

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
