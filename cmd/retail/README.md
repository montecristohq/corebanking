# cmd/retail

A runnable demonstration of a retail banking lifecycle for a single customer.

## What it demonstrates

- Creating a natural person identity with contact details and a low risk classification
- Initiating and completing a KYC review (automated, GB jurisdiction, ENHANCED level)
- Opening a sole-ownership current account and activating it
- Creating a secondary savings bucket with a minimum balance rule
- Posting an external credit (salary payment) to the default bucket
- Performing an intra-account transfer from the current bucket to the savings bucket
- Reading bucket balances after transactions
- Running End-of-Day (EoD) processing to produce daily balance snapshots

## Flow

```
1. Identity created       — Jane Smith, RiskLow
2. KYC initiated          — GB, automated
3. KYC completed          — PASS, ENHANCED
4. Account opened         — RETAIL_CURRENT, GBP, SOLE
5. Account activated      — status → ACTIVE
6. Savings bucket created — Easy Access Savings, min balance £100
7. External credit        — £2,500 salary → default bucket
8. Inter-bucket transfer  — £500 default → savings bucket
9. Balances read          — current: £2,000 | savings: £500
10. EoD run               — snapshots produced for both buckets
```

## Running

```bash
go run ./cmd/retail
```

Or as a test (uses in-memory SQLite, no external dependencies):

```bash
go test ./cmd/retail -v
```
