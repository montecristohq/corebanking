# FXService

`FXService` is an **interface** defined in `service/service.go`. The default implementation is the unexported `fxService` struct in `service/fx.go`.

Accessed via `bank.FX()`. To inject a custom implementation pass `service.WithFXService(impl)` to `corebanking.Open` or `corebanking.OpenWithKey`.

Manages FX rate publication and the full lifecycle of FX conversion requests: creation, rate resolution, atomic execution, and status tracking.

---

## Overview

FX conversions move funds between two buckets with different currencies. The lifecycle is:

```
CreateConversion → PENDING_RATE_REQUEST
ExecuteConversion → (rate lookup) → (PostFXTransfer) → EXECUTED
```

Cancellation and failure states (`CANCELLED`, `FAILED`) are terminal.

`ExecuteConversion` is **idempotent**: calling it again on an already-`EXECUTED` conversion returns the existing record without re-posting entries.

---

## Configuration

| Option | Default | Description |
|---|---|---|
| `TxTimeout` | 10 s | Per-operation timeout |
| `WithFXService(impl)` | default impl | Replaces the default implementation |

---

## Public Methods

### `PublishRate(ctx, PublishRateRequest) (*model.FXRateRecord, error)`

Records a new FX rate for a currency pair with a validity window.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `BaseCurrency` | finance.Currency | Yes | Base currency; obtain via `finance.Get("GBP")` |
| `QuoteCurrency` | finance.Currency | Yes | Quote currency; obtain via `finance.Get("USD")` |
| `MidRate` | float64 | Yes | Mid-market rate |
| `BuyRate` | float64 | Yes | Rate applied when buying base |
| `SellRate` | float64 | Yes | Rate applied when selling base |
| `SpreadBps` | float64 | Yes | Spread in basis points |
| `Source` | `model.FXProcess` | Yes | `INTERNAL`, `EXTERNAL` |
| `SourceReference` | string | No | Provider reference |
| `ValidFrom` | time.Time | Yes | Start of validity window |
| `ValidTo` | time.Time | Yes | End of validity window (must be after ValidFrom) |

**Writes**: `fx_rate_record`

**Validates**: base ≠ quote; `ValidFrom < ValidTo`.

---

### `GetRate(ctx, base, quote string, at time.Time) (*model.FXRateRecord, error)`

Returns the best available rate for a pair at the given time. `base` and `quote` are ISO-4217 code strings (e.g. `"GBP"`, `"USD"`). Delegates to `store.BestFXRate` which selects the rate with the latest `valid_from ≤ at` and `valid_to > at`.

---

### `CreateConversion(ctx, CreateConversionRequest) (*model.FXConversionRequest, error)`

Creates a pending FX conversion request. Does **not** post ledger entries or look up a rate.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `AccountID` | model.ID | Yes | Owning account |
| `TriggeringInstruction` | model.ID | Yes | ID of the instruction that triggered this |
| `InstructionType` | `model.FXInstructionType` | Yes | `INTER_BUCKET`, `SWEEP`, `PAYMENT` |
| `SourceBucketID` | model.ID | Yes | Debit bucket |
| `TargetBucketID` | model.ID | Yes | Credit bucket |
| `SourceCurrency` | finance.Currency | Yes | Debit bucket currency; obtain via `finance.Get("GBP")` |
| `TargetCurrency` | finance.Currency | Yes | Credit bucket currency; obtain via `finance.Get("USD")` |
| `FixedSide` | `model.FixedSide` | Yes | `SOURCE` or `TARGET` |
| `FixedAmount` | finance.Money | Yes | Amount on the fixed side with embedded currency |
| `FXProcess` | `model.FXProcess` | Yes | `INTERNAL` or `EXTERNAL` |

**Writes**: `fx_conversion_request` (status: `PENDING_RATE_REQUEST`)

---

### `ExecuteConversion(ctx, ExecuteConversionRequest) (*model.FXConversionRequest, error)`

Executes a pending FX conversion:

1. Fetches the conversion request.
2. Looks up the best current rate (`store.BestFXRate`).
3. Computes source and target amounts from the fixed side:
   - `FixedSide = SOURCE`: `sourceMinor = fixed`, `targetMinor = round(fixed × sellRate)`
   - `FixedSide = TARGET`: `targetMinor = fixed`, `sourceMinor = round(fixed / sellRate)`
4. Calls `LedgerService.PostFXTransfer` — atomically posts DEBIT + CREDIT entries and updates both balances.
5. Updates the conversion request to `EXECUTED` with rate, amounts, and entry IDs.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `RequestID` | model.ID | Yes | The conversion to execute |
| `PrincipalID` | model.ID | Yes | Operator |
| `CorrelationID` | model.ID | Yes | Trace ID |

**Writes**: `fx_conversion_request` (status → `EXECUTED`); ledger entries + balance updates via `PostFXTransfer`

**Idempotent**: returns existing record if already `EXECUTED`.

**Events emitted**: `FX_CONVERSION_EXECUTED`

**Applied rate**: always uses `SellRate` (cost to sell base currency).

---

### `GetConversion(ctx, requestID) (*model.FXConversionRequest, error)`

Returns an FX conversion request by ID.

---

## FX Conversion Status Lifecycle

```
PENDING_RATE_REQUEST ──ExecuteConversion──> EXECUTED
                    └──(cancel)──────────> CANCELLED
                    └──(failure)─────────> FAILED
```

`EXECUTED`, `CANCELLED`, and `FAILED` are terminal states.

---

## Amount Calculation

| Fixed side | Source amount | Target amount |
|---|---|---|
| `SOURCE` | `fixed` | `round(fixed × sellRate)` |
| `TARGET` | `round(fixed / sellRate)` | `fixed` |

Rounding uses `math.Round` (banker's rounding is not applied).

---

## Domain Events

| Event type | Trigger |
|---|---|
| `FX_CONVERSION_EXECUTED` | `ExecuteConversion` |

---

## Error Conditions

| Error | Condition |
|---|---|
| `base and quote currencies must differ` | Same currency pair |
| `valid_from must be before valid_to` | Invalid rate window |
| `no fx rate for X/Y` | No rate in validity window at execution time |
| `conversion is in terminal status X` | Attempt to execute `CANCELLED` or `FAILED` conversion |
| `operation timed out` | `TxTimeout` exceeded |
