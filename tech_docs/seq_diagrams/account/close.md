# Close Account

## Description

Permanently closes an account. The request must include a `ResidualFundsAccountID` identifying where any remaining funds will be swept (enforcement of the sweep itself is the caller's responsibility prior to this call). The initiating principal must be a current owner. All owner records are closed atomically alongside the account version transition to `CLOSED`.

## Actors

| Actor | Role |
|-------|------|
| Caller | External consumer (customer request, regulatory action) |
| AccountService | Validates initiator ownership and orchestrates closure |
| Store | Reads current owners and version; atomically closes all records |
| EventSink | Receives domain events |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant AccountService
    participant Store
    participant EventSink

    Caller->>AccountService: CloseAccount(req)

    Note over AccountService: Validate ResidualFundsAccountID present

    AccountService->>Store: CurrentAccountOwners(accountID)
    Store-->>AccountService: owners

    Note over AccountService: Validate initiator is in owners list

    AccountService->>Store: CurrentAccountVersion(accountID)
    Store-->>AccountService: currentVersion

    Note over AccountService: Validate account is not already CLOSED

    AccountService->>Store: CloseAccountVersion(currentVersion, closedAt)
    Store-->>AccountService: ok

    AccountService->>Store: InsertAccountVersion(newVersion{status=CLOSED, closedAt})
    Store-->>AccountService: ok

    loop for each owner
        AccountService->>Store: CloseAccountOwner(ownerID, closedAt)
        Store-->>AccountService: ok
    end

    AccountService->>EventSink: EventAccountClosed

    AccountService-->>Caller: nil
```

## Calls to Other Services

_None._ Fund sweeping prior to closure is the caller's responsibility; this process only records the closure.
