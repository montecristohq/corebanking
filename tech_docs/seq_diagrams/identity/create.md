# Create Identity

## Description

Creates a new identity record with an initial chain-signed version and a default risk classification. The identity captures the individual's legal name, display name, date of birth, and contact details. A genesis `IdentityVersion` is sealed into the tamper-evident chain. An `IdentityRiskVersion` is created simultaneously with a default risk tier of `LOW`.

## Actors

| Actor | Role |
|-------|------|
| Caller | External consumer (onboarding flow, compliance tool) |
| IdentityService | Orchestrates creation and chain sealing |
| Store | Persists identity, version, and risk records |
| Chain | ECDSA P-256 signing of version payloads |
| EventSink | Receives domain events |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant IdentityService
    participant Store
    participant Chain
    participant EventSink

    Caller->>IdentityService: Create(req)

    IdentityService->>Store: InsertIdentity(identity)
    Store-->>IdentityService: identity

    Note over IdentityService,Chain: Seal genesis IdentityVersion
    IdentityService->>Chain: Seal({entity_id, version_id, legal_name, display_name})
    Chain-->>IdentityService: chainToken

    IdentityService->>Store: InsertIdentityVersion(version + chainToken)
    Store-->>IdentityService: identityVersion

    Note over IdentityService,Chain: Seal initial RiskVersion
    IdentityService->>Chain: Seal({entity_id, risk_version_id, tier})
    Chain-->>IdentityService: riskChainToken

    IdentityService->>Store: InsertIdentityRiskVersion(riskVersion + riskChainToken)
    Store-->>IdentityService: riskVersion

    IdentityService->>EventSink: EventIdentityCreated

    IdentityService-->>Caller: CreateIdentityResult{Identity, Version, RiskVersion}
```

## Calls to Other Services

_None._ This process operates entirely within IdentityService, the Store, and the Chain manager.
