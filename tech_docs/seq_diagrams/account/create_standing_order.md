# Create Standing Order

## Description

Registers a recurring payment instruction (standing order) against an account. The standing order records the target account, amount, currency, frequency, and start date. It is used during End-of-Day processing to calculate next-day obligations when `SweepOptimise` is enabled — the EoD service reserves sufficient funds in the default bucket to cover standing orders falling due the next business day.

## Actors

| Actor | Role |
|-------|------|
| Caller | External consumer (customer instruction, payment operations) |
| AccountService | Validates the account and persists the standing order |
| Store | Persists the `standing_order` record |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant AccountService
    participant Store

    Caller->>AccountService: CreateStandingOrder(req)

    AccountService->>Store: GetAccount(accountID)
    Store-->>AccountService: account (validates existence)

    AccountService->>Store: InsertStandingOrder(standingOrder)
    Store-->>AccountService: standingOrder

    AccountService-->>Caller: *model.StandingOrder
```

## Calls to Other Services

_None._ The standing order is a data record; its scheduling effect is realised by EoDService during nightly processing.
