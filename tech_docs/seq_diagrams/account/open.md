# Open Account

## Description

Creates a new account with an associated default bucket in `PENDING` status. The owner list is validated against the ownership type (`SOLE`=1 owner, `JOINT`=2 owners, `MULTIPLE`≥1 owner). The account and its default bucket are created atomically; both are sealed into the chain. An initial usability state of `BLOCKED` is set, pending KYC completion. The account transitions to `ACTIVE` via a separate `ActivateAccount` call.

## Actors

| Actor | Role |
|-------|------|
| Caller | External consumer (onboarding flow, operations) |
| AccountService | Validates ownership rules and orchestrates creation |
| Store | Atomically persists account, default bucket, rule set, and usability state |
| Chain | ECDSA P-256 signing of account and bucket version payloads |
| EventSink | Receives domain events |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant AccountService
    participant Store
    participant Chain
    participant EventSink

    Caller->>AccountService: Open(req)

    Note over AccountService: Validate owner count vs ownership type
    Note over AccountService: Build default BucketRuleSet

    AccountService->>Store: InsertBucketRuleSet(defaultRuleSet)
    Store-->>AccountService: ruleSetID

    Note over AccountService,Chain: Seal Account + DefaultBucket versions
    AccountService->>Chain: Seal(accountVersionData)
    Chain-->>AccountService: accountChainToken

    AccountService->>Chain: Seal(bucketVersionData)
    Chain-->>AccountService: bucketChainToken

    AccountService->>Store: InsertAccountWithDefaultBucket(account, defaultBucket, owners, tokens)
    Store-->>AccountService: account, bucketDefinition

    AccountService->>Store: UpsertAccountUsability(accountID, BLOCKED)
    Store-->>AccountService: ok

    AccountService->>EventSink: EventAccountCreated

    AccountService-->>Caller: OpenAccountResult{Account, DefaultBucket}
```

## Calls to Other Services

_None._ The initial usability is unconditionally set to `BLOCKED`; KYC-based usability derivation is deferred to `ActivateAccount`.
