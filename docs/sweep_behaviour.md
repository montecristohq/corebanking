# Sweep Behaviour

This document describes the functional behaviour of the sweep system: how rules are defined, how amounts are calculated, and how End-of-Day processing orchestrates sweeps with optional cost optimisation.

---

## Contents

1. [What is a sweep?](#1-what-is-a-sweep)
2. [Sweep rule definition](#2-sweep-rule-definition)
3. [Amount calculation](#3-amount-calculation)
4. [Min/max limits](#4-minmax-limits)
5. [Execution flow](#5-execution-flow)
6. [Execution outcomes](#6-execution-outcomes)
7. [End-of-Day sweep orchestration](#7-end-of-day-sweep-orchestration)
8. [Sweep optimisation mode](#8-sweep-optimisation-mode)
9. [Next-day obligation calculation](#9-next-day-obligation-calculation)
10. [Cross-currency sweeps](#10-cross-currency-sweeps)
11. [Worked examples](#11-worked-examples)

---

## 1. What is a sweep?

A **sweep** is an automated transfer of funds between two buckets on the same account. Sweeps are defined as rules and executed either:

- **At End-of-Day (EoD)** — automatically as part of daily account processing, or
- **On demand** — triggered externally (e.g. balance threshold breach, operator action, schedule).

Every execution produces an immutable `sweep_execution` record regardless of whether money moved. This gives a complete, auditable history of what was attempted, why it was skipped, and what was transferred.

---

## 2. Sweep rule definition

A `SweepRuleDefinition` is a **bi-temporal** reference record. When a rule is modified a new version is created (the old version's `vt_to`/`st_to` are set); the rule's history is fully preserved.

### Key fields

| Field | Description |
|---|---|
| `rule_name` | Human-readable label |
| `rule_type` | `EXPLICIT` — direct bucket-to-bucket; `POLICY_DRIVEN` — delegated to a named policy algorithm |
| `priority` | Unsigned integer; lower number = evaluated first during EoD (ties broken by insertion order) |
| `is_active` | Only active rules are evaluated |
| `source_bucket_id` | The bucket funds are drawn from |
| `target_bucket_id` | The bucket funds are credited to |
| `trigger` | When the rule fires: `EOD`, `BALANCE_THRESHOLD`, `SCHEDULE`, `MANUAL` |
| `amount_type` | How the sweep amount is calculated (see §3) |
| `fixed_amount_minor` | Required when `amount_type = FIXED` |
| `threshold_amount_minor` | Required when `amount_type = EXCESS_ABOVE` |
| `target_balance_minor` | Required when `amount_type = TO_TARGET_BALANCE` |
| `max_single_sweep_minor` | Hard upper clamp (optional) |
| `min_single_sweep_minor` | If calculated amount is below this, the sweep is skipped (optional) |
| `fx_process` | FX process to use for cross-currency sweeps (optional; defaults to `INTERNAL_RATE`) |

---

## 3. Amount calculation

The sweep amount is derived from the **available balance** of the source bucket at the moment of execution. Available balance is defined as:

```
available_balance = current_balance − reserved_amount
```

The `amount_type` field selects the calculation formula:

### `nil` / `FULL_BALANCE` — sweep everything

```
sweep_amount = available_balance
skip if available_balance ≤ 0
```

Moves the entire available balance. Useful for end-of-day clearing of a transactional bucket into savings.

### `FIXED` — sweep a fixed amount

```
sweep_amount = min(fixed_amount_minor, available_balance)
skip if available_balance ≤ 0
```

Transfers a predetermined amount. If the available balance is less than the fixed amount, sweeps what is available rather than failing.

### `EXCESS_ABOVE` — sweep the surplus above a threshold

```
excess = available_balance − threshold_amount_minor
sweep_amount = excess
skip if excess ≤ 0
```

Keeps a minimum balance in the source bucket and sweeps only what exceeds it. Typical use: keep £1,000 in the current account; sweep the rest to savings daily.

### `TO_TARGET_BALANCE` — sweep down to a target

```
sweep_amount = available_balance − target_balance_minor
skip if available_balance ≤ target_balance_minor
```

Reduces the source bucket to a specific target level. Useful when the source bucket should not hold more than a defined working-capital amount.

---

## 4. Min/max limits

After the base amount is calculated, two optional limits are applied in order:

1. **Minimum check** — if `min_single_sweep_minor` is set and the calculated amount is strictly below it, the sweep is **skipped** (status `SKIPPED`, no ledger entries).

2. **Maximum clamp** — if `max_single_sweep_minor` is set and the calculated amount exceeds it, the amount is **clamped** to the maximum. The sweep proceeds at the capped amount.

These limits provide a safety envelope around each execution, independently of the amount type.

---

## 5. Execution flow

```
ExecuteSweep(rule, businessDay, trigger)
│
├─ Fetch source balance (available_balance)
├─ Calculate sweep_amount via amount_type formula
│
├─ amount ≤ 0?
│   └─ Insert SKIPPED execution record → return
│
├─ Same currency?
│   ├─ YES → PostTransfer (OriginType = SWEEP_EXECUTION)
│   └─ NO  → CreateConversion + ExecuteConversion (FX leg)
│
├─ Transfer failed?
│   └─ Insert FAILED execution record → return error
│
└─ Insert COMPLETED execution record
   └─ Emit SWEEP_EXECUTED event
```

Each execution record captures: the rule version in force (`rule_vt_from`), the exact amount swept, the source and target currencies, the ledger entry IDs, the trigger type, and the business day. This makes every sweep fully explainable after the fact.

---

## 6. Execution outcomes

| Status | Meaning | Ledger entries written |
|---|---|---|
| `COMPLETED` | Funds transferred successfully | Yes — one debit, one credit |
| `SKIPPED` | Calculated amount was zero or below minimum | No |
| `FAILED` | Transfer was attempted but rejected (e.g. insufficient funds, rule set violation) | No |

A `SKIPPED` outcome is not an error; it is normal behaviour when a bucket balance is already at or below the configured threshold.

---

## 7. End-of-Day sweep orchestration

When `EoDService.RunEoD` is called for an account it:

1. Processes every active bucket (snapshot, interest accrual).
2. Retrieves all active sweep rules with `trigger = EOD`.
3. Sorts them by `priority` ascending (lowest number first).
4. Checks whether the account has **sweep optimisation** enabled.
5. Executes each rule in order.

Only rules with `is_active = true` and `trigger = EOD` are included. Rules with other triggers (`MANUAL`, `BALANCE_THRESHOLD`, `SCHEDULE`) are not executed by EoD — they must be called explicitly.

---

## 8. Sweep optimisation mode

When `AccountVersion.sweep_optimise = true` the EoD engine switches from simple priority execution to a **cost-optimised** mode. The goal is to maximise the balance transferred to higher-yielding buckets while guaranteeing that all next-day payment obligations can still be met from the default bucket.

### How the reservation works

Before executing any sweep whose **source is the default bucket**, the engine:

1. Calculates the **next-day obligation reserve** (see §9).
2. Computes the **headroom** available above the reserve:
   ```
   headroom = available_balance(default_bucket) − next_day_obligations
   ```
3. If `headroom ≤ 0`: the sweep from the default bucket is **skipped entirely**.
4. If `headroom > 0`: the sweep proceeds, but its amount is **capped at headroom** by temporarily overriding `max_single_sweep_minor` on a copy of the rule for this execution.

This means, for example:

- Default bucket balance: £5,000
- Standing order due tomorrow: £3,000
- Headroom: £2,000
- Sweep rule: FULL_BALANCE → only £2,000 is swept (not £5,000)

Rules sourcing from non-default buckets are unaffected by the reservation.

### Without optimisation

In standard mode (optimise = false) rules execute in priority order with no floor imposed on the default bucket. A rule is only skipped if its own amount-type logic produces zero (e.g. balance already at or below threshold).

---

## 9. Next-day obligation calculation

The reservation amount is the sum of:

### Standing orders

Each active standing order is evaluated against the **next calendar day** (businessDay + 1). A standing order is considered due on a given date if:

| Frequency | Due condition |
|---|---|
| `MONTHLY` | `date.Day() == firstPayment.Day()` |
| `QUARTERLY` | Month difference from firstPayment is a multiple of 3, and `date.Day() == firstPayment.Day()` |
| `ANNUALLY` | `date.Month() == firstPayment.Month()` and `date.Day() == firstPayment.Day()` |
| `AT_MATURITY` | Never treated as a recurring daily obligation |

A standing order is excluded from the calculation if:
- The next day is before `first_payment`, or
- `last_payment` is set and the next day is after it.

When due, the standing order's full `amount_minor` is added to the reserve.

### Direct debit mandates

For each active direct debit mandate where `max_amount_minor` is set, that value is added to the reserve as a **conservative estimate**. Direct debits do not have a predictable exact date, so the maximum authorised amount is reserved whenever any mandate is active.

Mandates without a `max_amount_minor` do not contribute to the reserve.

### Formula

```
next_day_obligations =
  Σ standing_order.amount_minor  (for each SO due on businessDay + 1)
  + Σ mandate.max_amount_minor   (for each active DD mandate with a limit)
```

---

## 10. Cross-currency sweeps

If the source and target buckets hold different currencies, the sweep uses the FX service rather than a direct transfer:

1. `FXService.CreateConversion` is called with `FXInstructionType = FX_SWEEP`, fixed side = `SOURCE`, and the calculated sweep amount in source currency.
2. `FXService.ExecuteConversion` applies the best available exchange rate and posts the two ledger entries (debit in source currency, credit in target currency).
3. The `sweep_execution` record stores the `fx_conversion_id` alongside the debit and credit entry IDs.

The FX process defaults to `INTERNAL_RATE` unless the rule specifies a different `fx_process`.

Cross-currency sweeps are subject to the same amount calculation and min/max limits as same-currency sweeps. The reserve enforcement in optimisation mode is applied to the source-side amount (in source currency).

---

## 11. Worked examples

### Example A — daily savings sweep (EXCESS_ABOVE)

**Setup**
- Default bucket (GBP): balance £3,500, threshold £1,000
- Savings bucket (GBP): balance £0
- Rule: `EXCESS_ABOVE`, threshold = £1,000, trigger = `EOD`

**EoD execution**
```
available       = £3,500
excess          = £3,500 − £1,000 = £2,500
sweep_amount    = £2,500
→ COMPLETED: £2,500 debit from default, £2,500 credit to savings
```

**After sweep**
- Default: £1,000
- Savings: £2,500

---

### Example B — optimised sweep with standing order

**Setup**
- Default bucket (GBP): balance £5,000
- Savings bucket (GBP): balance £8,000
- Standing order due tomorrow: £3,000
- Rule: `FULL_BALANCE`, trigger = `EOD`
- `sweep_optimise = true`

**EoD execution**
```
next_day_obligations  = £3,000
headroom              = £5,000 − £3,000 = £2,000
rule max_sweep capped at £2,000
→ COMPLETED: £2,000 swept to savings
```

**After sweep**
- Default: £3,000 (sufficient for tomorrow's standing order)
- Savings: £10,000

---

### Example C — sweep skipped (below minimum)

**Setup**
- Default bucket: balance £150
- Rule: `EXCESS_ABOVE`, threshold = £100, `min_single_sweep_minor` = £200

**Calculation**
```
excess       = £150 − £100 = £50
min check    = £50 < £200 → SKIP
```

**Outcome**: `SKIPPED` execution record with reason `"calculated sweep 5000 is below minimum 20000"`. No ledger entries.

---

### Example D — fixed sweep, insufficient balance

**Setup**
- Default bucket: balance £80
- Rule: `FIXED`, `fixed_amount_minor` = £500

**Calculation**
```
fixed_amount = £500
available    = £80
sweep_amount = min(£500, £80) = £80
→ COMPLETED: £80 swept (sweeps what's available)
```

This avoids a hard failure when the source balance is less than the fixed amount.
