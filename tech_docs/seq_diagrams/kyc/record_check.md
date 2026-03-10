# Record KYC Check

## Description

Records an individual check performed within a KYC review. A check is immutable once inserted and represents a single verification step (e.g. document check, biometric check, sanctions screening). It stores the provider's reference ID and the check outcome. Multiple checks can be recorded against a single review before it is completed.

## Actors

| Actor | Role |
|-------|------|
| Caller | KYC provider integration, compliance workflow |
| KYCService | Validates the review exists and inserts the check |
| Store | Persists the `kyc_check` record |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant KYCService
    participant Store

    Caller->>KYCService: RecordCheck(req)

    Note over KYCService: Validate reviewID and check type

    KYCService->>Store: InsertKYCCheck(check{reviewID, checkType, providerRef, outcome})
    Store-->>KYCService: kycCheck

    KYCService-->>Caller: *model.KYCCheck
```

## Calls to Other Services

_None._ Check recording is a simple insert with no inter-service dependencies.
