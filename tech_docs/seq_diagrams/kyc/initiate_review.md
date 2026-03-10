# Initiate KYC Review

## Description

Creates a new KYC review record for an identity in a given jurisdiction, setting the initial outcome to `IN_PROGRESS`. The review records the jurisdiction, rule set, review type (`INITIAL`, `PERIODIC`, `TRIGGERED`, `ENHANCED`), and review method. The review acts as a container for subsequent `RecordCheck` calls. Account usability is not updated at this stage; it is updated when `CompleteReview` is called.

## Actors

| Actor | Role |
|-------|------|
| Caller | KYC provider integration, compliance workflow |
| KYCService | Validates inputs and creates the review record |
| Store | Persists the `kyc_record` |
| EventSink | Receives domain events |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant KYCService
    participant Store
    participant EventSink

    Caller->>KYCService: InitiateReview(req)

    Note over KYCService: Validate identityID, jurisdiction, ruleSetID

    KYCService->>Store: InsertKYCRecord(record{outcome=IN_PROGRESS})
    Store-->>KYCService: kycRecord

    KYCService->>EventSink: EventKYCReviewRequired

    KYCService-->>Caller: *model.KYCRecord
```

## Calls to Other Services

_None._ Initiation only creates the review container; usability recomputation is deferred to `CompleteReview`.
