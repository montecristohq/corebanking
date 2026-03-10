# Post External Credit

## Description

Records an inbound external payment as a credit to a bucket. A contra `DEBIT` entry represents the external source and a `CREDIT` entry is posted to the destination bucket. This operation is permitted even when account usability is `INBOUND_ONLY`. Trait-specific constraints are enforced: `INVESTMENT_WINDOW` buckets reject credits outside their open window; `max_balance` constraints are checked. The payment reference is recorded for reconciliation.

## Actors

| Actor | Role |
|-------|------|
| Caller | External consumer (payment gateway, inbound payment processor) |
| LedgerService | Validates constraints, posts the credit |
| Store | All reads and writes within a single transaction |
| Chain | ECDSA P-256 signing of the credit entry |
| EventSink | Receives domain events |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant LedgerService
    participant Store
    participant Chain
    participant EventSink

    Caller->>LedgerService: PostExternalCredit(req)

    LedgerService->>Store: CurrentAccountVersionTx(accountID)
    Store-->>LedgerService: accountVersion (validates ACTIVE or INBOUND_ONLY usability)

    LedgerService->>Store: GetBucketDefinitionTx(bucketID)
    Store-->>LedgerService: bucketDef

    LedgerService->>Store: CurrentBucketVersionTx(bucketID)
    Store-->>LedgerService: bucketVersion (validates ACTIVE)

    Note over LedgerService: Validate currency matches bucket currency

    alt INVESTMENT_WINDOW trait
        Note over LedgerService: Validate window is currently open
    end

    LedgerService->>Store: CurrentBucketBalanceTx(bucketID)
    Store-->>LedgerService: currentBalance

    Note over LedgerService: Validate currentBalance + amount ≤ max_balance (if set)

    Note over LedgerService,Chain: Seal CREDIT entry
    LedgerService->>Store: LastLedgerEntryForBucket(bucketID)
    Store-->>LedgerService: priorEntry
    LedgerService->>Chain: Seal(creditEntryData{paymentReference}, priorToken)
    Chain-->>LedgerService: chainToken

    LedgerService->>Store: PostTransactionInTx(creditEntry, balanceUpdate)
    Store-->>LedgerService: transaction

    LedgerService->>Store: commit tx

    LedgerService->>EventSink: EventLedgerEntryPosted

    LedgerService-->>Caller: PostExternalCreditResult{Transaction, CreditEntry}
```

## Calls to Other Services

_None._ External credit posting is entirely within LedgerService, the Store, and the Chain manager.
