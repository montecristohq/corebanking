# Complete KYC Review

## Description

Records the final outcome of a KYC review (`PASS`, `PASS_WITH_CONDITIONS`, `FAIL`, `INCONCLUSIVE`, `WITHDRAWN`, or `EXPIRED`). Optionally, if `RecomputeUsability` is set in the request, the account usability is re-derived from the current KYC state of all account owners. This private recomputation iterates all owners, aggregates their KYC statuses across active jurisdictions, and persists the worst-case usability level.

## Actors

| Actor | Role |
|-------|------|
| Caller | KYC provider integration, compliance workflow |
| KYCService | Records the outcome and optionally recomputes usability |
| Store | Updates the review record; reads owners, addresses, and KYC records for recomputation |
| EventSink | Receives domain events |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant KYCService
    participant Store
    participant EventSink

    Caller->>KYCService: CompleteReview(req)

    KYCService->>Store: CompleteKYCRecord(reviewID, outcome, completedAt)
    Store-->>KYCService: ok

    KYCService->>EventSink: EventKYCReviewCompleted

    opt RecomputeUsability=true
        Note over KYCService: Recompute usability for account

        KYCService->>Store: CurrentAccountOwners(accountID)
        Store-->>KYCService: owners

        loop for each owner
            KYCService->>Store: CurrentAddresses(identityID)
            Store-->>KYCService: addressLinks

            loop for each active jurisdiction address
                KYCService->>Store: LatestKYCRecord(identityID, jurisdictionCode)
                Store-->>KYCService: latestRecord

                Note over KYCService: outcomeToUsability(outcome, addressType)
            end
        end

        Note over KYCService: Aggregate worst-case usability level across all owners

        KYCService->>Store: UpsertAccountUsability(accountID, derivedLevel)
        Store-->>KYCService: ok
    end

    KYCService-->>Caller: nil
```

## Calls to Other Services

_None._ The usability recomputation is handled internally by KYCService via direct Store queries; no other service interface is invoked.
