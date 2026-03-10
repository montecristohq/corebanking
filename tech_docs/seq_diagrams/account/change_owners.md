# Change Owners

## Description

Atomically adds and/or removes owners on a `MULTIPLE` ownership account. This operation is only permitted on `MULTIPLE` accounts. Validations ensure: no identity appears in both the add and remove lists; at least one owner remains after changes; and the account is currently `ACTIVE`. After the ownership roster changes, account usability is recomputed via KYCService to reflect the updated set of owners.

## Actors

| Actor | Role |
|-------|------|
| Caller | External consumer (customer request, operations) |
| AccountService | Validates ownership rules and orchestrates changes |
| Store | Reads current owners; closes removed and inserts new owner records |
| KYCService | Recomputes account usability after the ownership change |
| EventSink | Receives domain events |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant AccountService
    participant Store
    participant KYCService
    participant EventSink

    Caller->>AccountService: ChangeOwners(req)

    Note over AccountService: Validate account type is MULTIPLE
    Note over AccountService: Validate no identity in both add+remove lists

    AccountService->>Store: CurrentAccountOwners(accountID)
    Store-->>AccountService: currentOwners

    Note over AccountService: Validate ≥1 owner remains after removals

    loop for each identity to remove
        AccountService->>Store: CloseAccountOwner(ownerID, closedAt)
        Store-->>AccountService: ok
        AccountService->>EventSink: EventAccountOwnerRemoved
    end

    loop for each identity to add
        AccountService->>Store: InsertAccountOwner(newOwner)
        Store-->>AccountService: ok
        AccountService->>EventSink: EventAccountOwnerAdded
    end

    AccountService->>KYCService: RecomputeUsability(accountID, principalID)
    KYCService-->>AccountService: ok

    AccountService-->>Caller: nil
```

## Calls to Other Services

| Service | Method | Reason |
|---------|--------|--------|
| KYCService | `RecomputeUsability` | Adding or removing owners changes the set of KYC records that determine account usability. The new worst-case usability across all current owners must be persisted after each ownership change. |
