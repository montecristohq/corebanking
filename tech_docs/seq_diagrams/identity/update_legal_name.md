# Update Legal Name

## Description

Records a legal name change on an existing identity. The prior `IdentityVersion` is closed bi-temporally and a new version is inserted, sealing the new name into the chain and linking back to the prior version's chain token. This creates an auditable, tamper-evident history of all name changes.

## Actors

| Actor | Role |
|-------|------|
| Caller | External consumer (compliance officer, admin) |
| IdentityService | Orchestrates version transition and chain sealing |
| Store | Reads prior version; writes closed old and new versions |
| Chain | ECDSA P-256 signing of new version payload |
| EventSink | Receives domain events |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant IdentityService
    participant Store
    participant Chain
    participant EventSink

    Caller->>IdentityService: UpdateLegalName(req)

    IdentityService->>Store: LastIdentityVersion(identityID)
    Store-->>IdentityService: priorVersion (with prior chain token)

    IdentityService->>Store: CloseIdentityVersion(priorVersion, closedAt)
    Store-->>IdentityService: ok

    Note over IdentityService,Chain: Seal new version chained to prior
    IdentityService->>Chain: Seal({entity_id, version_id, legal_name, display_name}, priorToken)
    Chain-->>IdentityService: chainToken

    IdentityService->>Store: InsertIdentityVersion(newVersion + chainToken)
    Store-->>IdentityService: newVersion

    IdentityService->>EventSink: EventIdentityLegalNameChanged

    IdentityService-->>Caller: *model.IdentityVersion
```

## Calls to Other Services

_None._ The chain is maintained entirely within IdentityService and the Chain manager; no other service is invoked.
