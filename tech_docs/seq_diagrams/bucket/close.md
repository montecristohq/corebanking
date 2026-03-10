# Close Bucket

## Description

Closes a non-default bucket. The bucket must be `ACTIVE`; the default bucket cannot be closed through this process. Any residual balance is swept to a nominated target bucket (or the default bucket if none is specified). Cross-currency closure is rejected — the caller must first execute an FX conversion. Same-currency residual balances are swept via LedgerService. The bucket transitions through `PENDING_CLOSURE` to `CLOSED`.

## Actors

| Actor | Role |
|-------|------|
| Caller | External consumer (product teardown, customer request) |
| BucketService | Validates closure eligibility and orchestrates the transition |
| Store | Reads current version and balance; writes version transitions |
| LedgerService | Posts the residual balance sweep transfer |
| EventSink | Receives domain events |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant BucketService
    participant Store
    participant LedgerService
    participant EventSink

    Caller->>BucketService: CloseBucket(req)

    BucketService->>Store: CurrentBucketVersion(bucketID)
    Store-->>BucketService: currentVersion (validates ACTIVE, not default)

    BucketService->>Store: CurrentBucketBalance(bucketID)
    Store-->>BucketService: balance

    Note over BucketService: Validate same currency as target bucket

    BucketService->>Store: CloseBucketVersion(currentVersion, PENDING_CLOSURE)
    Store-->>BucketService: ok

    BucketService->>Store: InsertBucketVersion(newVersion{status=PENDING_CLOSURE})
    Store-->>BucketService: ok

    alt residual balance > 0
        BucketService->>LedgerService: PostTransfer(source=bucketID, target=targetBucketID, amount=balance)
        LedgerService-->>BucketService: PostTransferResult
    end

    BucketService->>Store: CloseBucketVersion(pendingVersion, CLOSED)
    Store-->>BucketService: ok

    BucketService->>Store: InsertBucketVersion(newVersion{status=CLOSED})
    Store-->>BucketService: ok

    BucketService->>EventSink: EventBucketClosed

    BucketService-->>Caller: nil
```

## Calls to Other Services

| Service | Method | Reason |
|---------|--------|--------|
| LedgerService | `PostTransfer` | Any residual balance must be moved to the target (or default) bucket before the bucket can be closed. LedgerService is used to ensure the transfer is posted as a valid double-entry ledger transaction, enforcing all rule-set constraints and maintaining the audit trail. |
