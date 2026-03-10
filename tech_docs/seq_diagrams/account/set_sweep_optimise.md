# Set Sweep Optimise

## Description

Enables or disables the `SweepOptimise` flag on the current account version. When enabled, the EoD sweep process will first calculate next-day obligations (standing orders and direct debits) and reserve that amount in the default bucket before executing EOD sweep rules, rather than sweeping without reservation. A new `AccountVersion` is created to record the flag change bi-temporally.

## Actors

| Actor | Role |
|-------|------|
| Caller | External consumer (customer preference, operations) |
| AccountService | Reads current version and creates updated version |
| Store | Reads current version; closes old and inserts new version |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant AccountService
    participant Store

    Caller->>AccountService: SetSweepOptimise(accountID, enabled, principalID, correlationID)

    AccountService->>Store: CurrentAccountVersion(accountID)
    Store-->>AccountService: currentVersion

    AccountService->>Store: CloseAccountVersion(currentVersion, closedAt)
    Store-->>AccountService: ok

    AccountService->>Store: InsertAccountVersion(newVersion{sweepOptimise=enabled})
    Store-->>AccountService: ok

    AccountService-->>Caller: nil
```

## Calls to Other Services

_None._ This is a configuration update only; its effect is observed by EoDService at runtime.
