# Verify Chain

## Description

Verifies the integrity of the ECDSA chain token attached to a given `IdentityVersion`. The prior version is fetched to reconstruct the chain link, and the chain manager is asked to verify the current version's token against the expected payload. This confirms the version has not been tampered with since it was sealed.

## Actors

| Actor | Role |
|-------|------|
| Caller | Audit tool, compliance check, or reconciliation process |
| IdentityService | Reconstructs chain payload and delegates verification |
| Store | Retrieves the prior version for chain reconstruction |
| Chain | Verifies the ECDSA P-256 signature on the version token |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant IdentityService
    participant Store
    participant Chain

    Caller->>IdentityService: VerifyChain(version)

    IdentityService->>Store: PriorIdentityVersion(version.VersionID)
    Store-->>IdentityService: priorVersion (nil if genesis)

    Note over IdentityService: Build versionChainData{entity_id, version_id, legal_name, display_name}

    IdentityService->>Chain: Verify(versionChainData, version.ChainToken, priorToken)
    Chain-->>IdentityService: valid (bool)

    IdentityService-->>Caller: (bool, error)
```

## Calls to Other Services

_None._ Chain verification is a pure read-and-verify operation using the Store and Chain manager only.
