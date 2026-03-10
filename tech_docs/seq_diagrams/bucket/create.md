# Create Bucket

## Description

Creates a new non-default bucket on an existing active account. Trait compatibility is validated (e.g. `NOTICE_PERIOD` requires a notice period duration; `FIXED_TERM` requires maturity date). The total bucket count including the default must not exceed `MaxBucketsPerAccount` (default 20). A `BucketRuleSet` is created or reused, the `BucketDefinition` and initial `BucketVersion` are persisted, and the version is sealed into the chain. An initial zero `BucketBalance` is created.

## Actors

| Actor | Role |
|-------|------|
| Caller | External consumer (product setup, customer request) |
| BucketService | Validates traits and max count; orchestrates creation |
| Store | Reads account version and existing buckets; persists new records |
| Chain | ECDSA P-256 signing of the bucket version payload |
| EventSink | Receives domain events |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant BucketService
    participant Store
    participant Chain
    participant EventSink

    Caller->>BucketService: CreateBucket(req)

    BucketService->>Store: CurrentAccountVersion(accountID)
    Store-->>BucketService: accountVersion (validates ACTIVE)

    BucketService->>Store: AccountBuckets(accountID)
    Store-->>BucketService: existingBuckets

    Note over BucketService: Validate trait compatibility
    Note over BucketService: Validate count < MaxBucketsPerAccount

    BucketService->>Store: InsertBucketRuleSet(ruleSet)
    Store-->>BucketService: ruleSetID

    Note over BucketService,Chain: Seal BucketVersion
    BucketService->>Chain: Seal(bucketVersionData)
    Chain-->>BucketService: chainToken

    BucketService->>Store: InsertBucketDefinition(definition)
    Store-->>BucketService: bucketDefinition

    BucketService->>Store: InsertBucketVersion(version + chainToken)
    Store-->>BucketService: bucketVersion

    BucketService->>Store: InsertBucketBalance(zero balance)
    Store-->>BucketService: ok

    BucketService->>EventSink: EventBucketCreated

    BucketService-->>Caller: (*BucketDefinition, *BucketVersion)
```

## Calls to Other Services

_None._ Bucket creation is self-contained within BucketService, the Store, and the Chain manager.
