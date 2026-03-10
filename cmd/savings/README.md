# cmd/savings

A runnable demonstration of a savings platform with multiple bucket types, sweep automation, and foreign-currency conversion.

## What it demonstrates

- Opening a sole-ownership savings account and funding it with £100,000
- Creating a notice-period bucket (90-day withdrawal notice rule)
- Creating a fixed-term deposit bucket (12-month maturity date)
- Configuring an automatic sweep rule that moves excess funds to the notice account at EoD
- Creating a foreign-currency bucket (USD) and publishing a GBP/USD FX rate
- Executing a GBP → USD conversion between buckets
- Running EoD processing which evaluates and fires the sweep rule
- Printing final balances across all buckets

## Flow

```
1. Identity created              — Robert Chen
2. Account opened & activated    — SAVINGS_PLATFORM, GBP, SOLE
3. Account funded                — £100,000 external credit → default bucket
4. Notice bucket created         — 90-day notice period, transfers £20,000 in
5. Fixed-term bucket created     — 12-month maturity, transfers £50,000 in
6. Sweep rule created            — at EoD, move excess above £5,000 from default → notice
7. USD bucket created            — FX foreign-currency bucket
8. GBP/USD rate published        — mid 1.2650
9. FX conversion executed        — £5,000 GBP → USD at sell rate
10. EoD run                      — sweep fires, snapshots produced
11. Final balances printed       — across all five buckets
```

## Concepts

**Notice bucket** — withdrawals require advance notice (here 90 days); modelled via `TraitNoticePeriod` and `WithdrawalNoticeDays` rule.

**Fixed-term bucket** — funds locked until a maturity date; modelled via `TraitFixedTerm` and `MaturityDate` rule.

**Sweep rule** — `SweepAmountExcessAbove` with a threshold keeps the default bucket at a target floor and automatically parks surplus into the notice account each EoD.

**FX conversion** — `CreateConversion` + `ExecuteConversion` posts debit/credit entries at the locked applied rate; the USD bucket holds the converted balance.

## Running

```bash
go run ./cmd/savings
```

Or as a test (uses in-memory SQLite, no external dependencies):

```bash
go test ./cmd/savings -v
```
