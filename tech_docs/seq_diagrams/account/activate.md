# Activate Account

## Description

Transitions an account from `PENDING` to `ACTIVE` status. For `SOLE` accounts, usability is immediately set to `FULL` without a KYC check. For `JOINT` and `MULTIPLE` accounts, usability is derived from the KYC state of all current owners by delegating to KYCService. A new `AccountVersion` is created, closing the previous one bi-temporally.

## Actors

| Actor | Role |
|-------|------|
| Caller | External consumer (onboarding flow, operations) |
| AccountService | Orchestrates status transition and usability assignment |
| Store | Reads current version; writes new version and usability state |
| KYCService | Recomputes account usability from owner KYC state (JOINT/MULTIPLE only) |
| EventSink | Receives domain events |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant AccountService
    participant Store
    participant KYCService
    participant EventSink

    Caller->>AccountService: ActivateAccount(accountID, principalID, correlationID)

    AccountService->>Store: CurrentAccountVersion(accountID)
    Store-->>AccountService: currentVersion (status=PENDING)

    Note over AccountService: Validate current status is PENDING

    AccountService->>Store: CloseAccountVersion(currentVersion, closedAt)
    Store-->>AccountService: ok

    AccountService->>Store: InsertAccountVersion(newVersion{status=ACTIVE})
    Store-->>AccountService: newVersion

    alt SOLE account
        Note over AccountService: Set usability to FULL immediately
        AccountService->>Store: UpsertAccountUsability(accountID, FULL)
        Store-->>AccountService: ok
    else JOINT or MULTIPLE account
        AccountService->>KYCService: RecomputeUsability(accountID, principalID)
        KYCService-->>AccountService: ok (usability derived and persisted internally)
    end

    AccountService->>EventSink: EventAccountStatusChanged

    AccountService-->>Caller: nil
```

## Calls to Other Services

| Service | Method | Reason |
|---------|--------|--------|
| KYCService | `RecomputeUsability` | For `JOINT`/`MULTIPLE` accounts, usability must reflect the worst-case KYC outcome across all owners. KYCService aggregates KYC records per owner per jurisdiction and persists the derived usability level. |
