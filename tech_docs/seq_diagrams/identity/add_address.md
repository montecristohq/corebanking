# Add Address

## Description

Adds a new secondary address to an existing identity. Only `SECONDARY` addresses may be added through this process; use `PromotePrimaryAddress` to establish a primary. The jurisdiction code is derived from the country and optional subregion. An `IdentityAddress` link record is created, associating the address with the identity and recording whether the jurisdiction is currently active.

## Actors

| Actor | Role |
|-------|------|
| Caller | External consumer (customer onboarding, address management) |
| IdentityService | Orchestrates address creation and linking |
| Store | Persists Address and IdentityAddress records |
| EventSink | Receives domain events |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant IdentityService
    participant Store
    participant EventSink

    Caller->>IdentityService: AddAddress(req)

    Note over IdentityService: Validate address type is SECONDARY
    Note over IdentityService: Compute jurisdictionCode from country + subregion

    IdentityService->>Store: InsertAddress(address)
    Store-->>IdentityService: address

    IdentityService->>Store: InsertIdentityAddress(link{identityID, addressID, SECONDARY, jurisdictionCode})
    Store-->>IdentityService: identityAddress

    IdentityService->>EventSink: EventIdentitySecAddrAdded

    IdentityService-->>Caller: (*model.Address, *model.IdentityAddress)
```

## Calls to Other Services

_None._ This process operates entirely within IdentityService and the Store.
