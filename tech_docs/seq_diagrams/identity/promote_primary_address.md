# Promote Primary Address

## Description

Promotes a secondary address to become the primary address for an identity. Before promotion, two validations are required: the address must already exist as a secondary address for this identity, and a KYC record must already exist for the address's jurisdiction (ensuring the identity has been verified in that locale). If a primary address already exists, it is closed before the new one is created.

## Actors

| Actor | Role |
|-------|------|
| Caller | External consumer (compliance officer, customer support) |
| IdentityService | Orchestrates validation and address role transition |
| Store | Validates prerequisites; reads and writes address link records |
| EventSink | Receives domain events |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant IdentityService
    participant Store
    participant EventSink

    Caller->>IdentityService: PromotePrimaryAddress(req)

    IdentityService->>Store: SecondaryAddressExists(identityID, addressID)
    Store-->>IdentityService: exists (error if not found)

    IdentityService->>Store: KYCRecordExistsForJurisdiction(identityID, jurisdictionCode)
    Store-->>IdentityService: exists (error if no KYC on file)

    IdentityService->>Store: CurrentPrimaryAddress(identityID)
    Store-->>IdentityService: existingPrimary (or "not found")

    alt existing primary found
        IdentityService->>Store: CloseIdentityAddress(existingPrimary, closedAt)
        Store-->>IdentityService: ok
    end

    IdentityService->>Store: InsertIdentityAddress(link{identityID, addressID, PRIMARY})
    Store-->>IdentityService: ok

    IdentityService->>EventSink: EventIdentityPrimaryChanged

    IdentityService-->>Caller: nil
```

## Calls to Other Services

_None._ The KYC prerequisite is checked via a direct Store query (`KYCRecordExistsForJurisdiction`) rather than through the KYCService interface.
