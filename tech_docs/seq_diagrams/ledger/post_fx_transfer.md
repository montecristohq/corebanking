# Post FX Transfer

## Description

Posts a cross-currency double-entry transfer where the debit is in the source bucket's currency and the credit is in the destination bucket's currency. The amounts are provided by the caller (pre-calculated by FXService). Validations confirm both amounts are positive and the source has sufficient balance. Both entries are sealed into their respective per-bucket chain sequences and all writes are atomic within a single transaction.

## Actors

| Actor | Role |
|-------|------|
| Caller | FXService (after rate calculation) |
| LedgerService | Validates balances, posts cross-currency double-entry |
| Store | All reads and writes within a single transaction |
| Chain | ECDSA P-256 signing of each ledger entry |
| EventSink | Receives domain events |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant LedgerService
    participant Store
    participant Chain
    participant EventSink

    Caller->>LedgerService: PostFXTransfer(req)

    Note over LedgerService: Validate sourceAmountMinor > 0
    Note over LedgerService: Validate targetAmountMinor > 0

    LedgerService->>Store: WithTx (open transaction)
    Store-->>LedgerService: tx

    LedgerService->>Store: CurrentBucketBalanceTx(sourceBucketID)
    Store-->>LedgerService: sourceBalance

    Note over LedgerService: Validate sourceBalance ≥ sourceAmount

    LedgerService->>Store: CurrentBucketVersionTx(sourceBucketID)
    Store-->>LedgerService: sourceVersion (validates ACTIVE)

    LedgerService->>Store: CurrentBucketVersionTx(destBucketID)
    Store-->>LedgerService: destVersion (validates ACTIVE)

    Note over LedgerService,Chain: Seal source DEBIT entry
    LedgerService->>Store: LastLedgerEntryForBucket(sourceBucketID)
    Store-->>LedgerService: priorSourceEntry
    LedgerService->>Chain: Seal(debitEntryData{currency=source}, priorSourceToken)
    Chain-->>LedgerService: debitChainToken

    Note over LedgerService,Chain: Seal dest CREDIT entry
    LedgerService->>Store: LastLedgerEntryForBucket(destBucketID)
    Store-->>LedgerService: priorDestEntry
    LedgerService->>Chain: Seal(creditEntryData{currency=target}, priorDestToken)
    Chain-->>LedgerService: creditChainToken

    LedgerService->>Store: PostTransactionInTx(transaction, debitEntry, creditEntry, balanceUpdates)
    Store-->>LedgerService: transaction

    LedgerService->>Store: commit tx

    LedgerService->>EventSink: EventTransactionSettled

    LedgerService-->>Caller: PostFXTransferResult{Transaction, DebitEntry, CreditEntry}
```

## Calls to Other Services

_None._ FX rate calculation and conversion record management are handled by FXService before this call; LedgerService only posts the pre-computed amounts.
