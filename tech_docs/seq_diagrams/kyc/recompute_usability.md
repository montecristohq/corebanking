# Recompute Usability

## Description

Re-derives account usability from the current KYC state of all active account owners. For each owner, the latest KYC record is fetched for each of their active jurisdiction addresses. The outcome is mapped to a usability level and the worst-case level across all owners and jurisdictions is computed. If there are no owners the level is `BLOCKED`. The resulting level is persisted via an upsert on `account_usability_state`.

The mapping from KYC outcome to usability level is:

| Outcome | Primary address | Secondary address |
|---------|----------------|-------------------|
| PASS / PASS_WITH_CONDITIONS | FULL | FULL |
| IN_PROGRESS | INBOUND_ONLY | LIMITED |
| EXPIRED | READ_ONLY | LIMITED |
| FAIL / INCONCLUSIVE / WITHDRAWN | BLOCKED | BLOCKED |
| No KYC record | BLOCKED | BLOCKED |

Ordinal for worst-case: `BLOCKED(0) < READ_ONLY(1) < INBOUND_ONLY(2) < LIMITED(3) < FULL(4)`.

## Actors

| Actor | Role |
|-------|------|
| Caller | AccountService (on activate or owner change) or external compliance tool |
| KYCService | Aggregates KYC state and persists derived usability |
| Store | Reads owners, addresses, and KYC records; writes usability state |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant KYCService
    participant Store

    Caller->>KYCService: RecomputeUsability(accountID, principalID)

    KYCService->>Store: CurrentAccountOwners(accountID)
    Store-->>KYCService: owners

    alt no owners
        Note over KYCService: level = BLOCKED
    else has owners
        loop for each owner
            KYCService->>Store: CurrentAddresses(identityID)
            Store-->>KYCService: addressLinks (active jurisdictions)

            loop for each jurisdiction address
                KYCService->>Store: LatestKYCRecord(identityID, jurisdictionCode)
                Store-->>KYCService: latestRecord (or nil)

                Note over KYCService: outcomeToUsability(outcome, addressType) → level
                Note over KYCService: Track worst-case level across all
            end
        end
    end

    KYCService->>Store: UpsertAccountUsability(accountID, worstCaseLevel)
    Store-->>KYCService: ok

    KYCService-->>Caller: nil
```

## Calls to Other Services

_None._ All KYC data is read directly from the Store; no other service is invoked.
