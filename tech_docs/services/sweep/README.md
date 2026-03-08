# SweepService

`SweepService` is an **interface** defined in `service/service.go`. The default implementation is the unexported `sweepService` struct in `service/sweep.go`.

Accessed via `bank.Sweep()`. To inject a custom implementation pass `service.WithSweepService(impl)` to `corebanking.Open` or `corebanking.OpenWithKey`.

Manages sweep rule definitions and executes automated fund movements between buckets. Sweeps are triggered either manually or by EoD processing.

---

## Overview

A **Sweep Rule** defines automated fund movements between a source and target bucket. Rules are bi-temporal (`vt_from/vt_to`, `st_from/st_to`) and ordered by `priority`.

Each execution produces an immutable `sweep_execution` record with one of three statuses: `COMPLETED`, `SKIPPED`, or `FAILED`.

Same-currency sweeps use `LedgerService.PostTransfer`. Cross-currency sweeps use `FXService.CreateConversion` + `FXService.ExecuteConversion`.

---

## Configuration

| Option | Default | Description |
|---|---|---|
| `TxTimeout` | 10 s | Per-operation timeout |
| `WithSweepService(impl)` | default impl | Replaces the default implementation |

---

## Public Methods

### `CreateSweepRule(ctx, CreateSweepRuleRequest) (*model.SweepRuleDefinition, error)`

Creates a new sweep rule definition. Rules are versioned bi-temporally.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `AccountID` | model.ID | Yes | Owning account |
| `RuleName` | string | Yes | Display name |
| `RuleType` | `model.SweepRuleType` | Yes | `EXPLICIT` or `POLICY_DRIVEN` |
| `Priority` | int | No | Lower number = higher priority (default 100) |
| `IsActive` | bool | No | Whether the rule is active |
| `SourceBucketID` | model.ID | No | Source bucket (required for `EXPLICIT` rules) |
| `TargetBucketID` | model.ID | No | Destination bucket |
| `Trigger` | *model.SweepTrigger | No | `EOD`, `BALANCE_THRESHOLD`, `SCHEDULE`, `MANUAL` |
| `AmountType` | *model.SweepAmountType | No | See Amount Types below |
| `FixedAmountMinor` | *int64 | No | Required for `FIXED` amount type |
| `ThresholdAmountMinor` | *int64 | No | Required for `EXCESS_ABOVE` amount type |
| `TargetBalanceMinor` | *int64 | No | Required for `TO_TARGET_BALANCE` amount type |
| `MaxSingleSweepMinor` | *int64 | No | Upper clamp on sweep amount |
| `MinSingleSweepMinor` | *int64 | No | If calculated amount < min, sweep is skipped |
| `FXProcess` | *model.FXProcess | No | FX process for cross-currency sweeps |
| `PrincipalID` | model.ID | Yes | Operator |
| `CorrelationID` | model.ID | Yes | Trace ID |
| `RecordReason` | string | No | Audit note |

**Writes**: `sweep_rule_definition`

---

### `ListActiveRules(ctx, accountID) ([]*model.SweepRuleDefinition, error)`

Returns all active sweep rules for an account, ordered by `priority` ascending.

---

### `ExecuteSweep(ctx, ExecuteSweepRequest) (*model.SweepExecution, error)`

Executes a single sweep rule. Always produces a `sweep_execution` record regardless of outcome.

**Execution steps**:
1. Fetch source and target bucket definitions.
2. Calculate sweep amount (see Amount Calculation below).
3. If amount ≤ 0: insert `SKIPPED` execution with reason; return.
4. Same-currency: call `LedgerService.PostTransfer`.
5. Cross-currency: call `FXService.CreateConversion` + `FXService.ExecuteConversion`.
6. If transfer fails: insert `FAILED` execution; return error.
7. Insert `COMPLETED` execution with entry IDs.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `Rule` | *model.SweepRuleDefinition | Yes | The rule to execute |
| `BusinessDay` | time.Time | Yes | Business day for the execution |
| `TriggerType` | model.SweepTrigger | Yes | How the sweep was triggered |
| `TriggerCtx` | map[string]any | No | Contextual data (e.g. `{"business_day": "2026-03-07"}`) |
| `PrincipalID` | model.ID | Yes | Operator |
| `CorrelationID` | model.ID | Yes | Trace ID |

**Writes**: `sweep_execution`; ledger entries via `LedgerService` or `FXService`

**Events emitted**: `SWEEP_EXECUTED` (only on `COMPLETED`)

---

### `ListExecutions(ctx, accountID) ([]*model.SweepExecution, error)`

Returns sweep execution history for an account, ordered by `executed_at DESC`.

---

## Amount Calculation

The sweep amount is determined by `AmountType` (nil defaults to full balance):

| AmountType | Formula | Skip condition |
|---|---|---|
| nil (default) | `available_balance` | balance ≤ 0 |
| `FIXED` | `min(fixed_amount_minor, available_balance)` | balance ≤ 0 |
| `FULL_BALANCE` | `available_balance` | balance ≤ 0 |
| `EXCESS_ABOVE` | `available_balance - threshold_amount_minor` | excess ≤ 0 |
| `TO_TARGET_BALANCE` | `available_balance - target_balance_minor` | balance ≤ target |

After calculation, limits are applied:
- If `amount < min_single_sweep_minor`: **SKIP** (below minimum)
- If `amount > max_single_sweep_minor`: **CLAMP** to max

---

## Sweep Execution Statuses

| Status | Description |
|---|---|
| `COMPLETED` | Ledger entries posted successfully |
| `SKIPPED` | Amount was zero or below minimum; no ledger entries |
| `FAILED` | Transfer attempted but failed; no balance change |

---

## Sweep Triggers

| Trigger | Description |
|---|---|
| `EOD` | Triggered by `EoDService.RunEoD` |
| `BALANCE_THRESHOLD` | Triggered when balance crosses a threshold (external call) |
| `SCHEDULE` | Time-based (external scheduler calls `ExecuteSweep`) |
| `MANUAL` | Operator-initiated |

---

## Domain Events

| Event type | Trigger |
|---|---|
| `SWEEP_EXECUTED` | `ExecuteSweep` on `COMPLETED` outcome |

---

## Error Conditions

| Error | Condition |
|---|---|
| `get source balance: ...` | Source bucket not found |
| `fixed_amount_minor not set` | `FIXED` type without `FixedAmountMinor` |
| `threshold_amount_minor not set` | `EXCESS_ABOVE` type without threshold |
| `target_balance_minor not set` | `TO_TARGET_BALANCE` type without target |
| `sweep transfer: ...` | `PostTransfer` or FX execution failed |
| `operation timed out` | `TxTimeout` exceeded |
