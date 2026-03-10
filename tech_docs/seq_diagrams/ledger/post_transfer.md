# Post Transfer

## Description

Posts a same-currency inter-bucket transfer as a double-entry ledger transaction. One `DEBIT` entry is created in the source bucket and one `CREDIT` entry in the destination bucket. The entire operation — validation, entry creation, and balance updates — executes within a single database transaction (TOCTOU-safe). The source bucket's `BucketRuleSet` is enforced: allowed debit origins, min/max transaction amounts, `FIXED_TERM` maturity locks, `NOTICE_PERIOD` requirements, and daily debit limits. Both entries are sealed into per-bucket chain sequences.

## Actors

| Actor | Role |
|-------|------|
| Caller | BucketService (closure sweep), SweepService, or external consumer |
| LedgerService | Validates rules, orchestrates double-entry posting |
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

    Caller->>LedgerService: PostTransfer(req)

    LedgerService->>Store: WithTx (open transaction)

    Store-->>LedgerService: tx

    LedgerService->>Store: CurrentAccountVersionTx(accountID)
    Store-->>LedgerService: accountVersion (validates ACTIVE)

    LedgerService->>Store: GetBucketDefinitionTx(sourceBucketID)
    Store-->>LedgerService: sourceDef

    LedgerService->>Store: CurrentBucketVersionTx(sourceBucketID)
    Store-->>LedgerService: sourceVersion (validates ACTIVE or PENDING_CLOSURE)

    LedgerService->>Store: CurrentBucketVersionTx(destBucketID)
    Store-->>LedgerService: destVersion (validates ACTIVE)

    LedgerService->>Store: CurrentBucketBalanceTx(sourceBucketID)
    Store-->>LedgerService: sourceBalance

    LedgerService->>Store: GetBucketRuleSetTx(sourceBucketID)
    Store-->>LedgerService: ruleSet

    Note over LedgerService: validateDebit: check origins, min/max amounts,<br/>FIXED_TERM maturity, NOTICE_PERIOD, daily limits

    LedgerService->>Store: DailyDebitTotal(sourceBucketID, today)
    Store-->>LedgerService: dailyTotal

    LedgerService->>Store: GetOverdraftConfigTx(accountID)
    Store-->>LedgerService: overdraftConfig

    Note over LedgerService: Check available balance (with overdraft)

    Note over LedgerService,Chain: Seal source DEBIT entry
    LedgerService->>Store: LastLedgerEntryForBucket(sourceBucketID)
    Store-->>LedgerService: priorSourceEntry
    LedgerService->>Chain: Seal(debitEntryData, priorSourceToken)
    Chain-->>LedgerService: debitChainToken

    Note over LedgerService,Chain: Seal dest CREDIT entry
    LedgerService->>Store: LastLedgerEntryForBucket(destBucketID)
    Store-->>LedgerService: priorDestEntry
    LedgerService->>Chain: Seal(creditEntryData, priorDestToken)
    Chain-->>LedgerService: creditChainToken

    LedgerService->>Store: PostTransactionInTx(transaction, debitEntry, creditEntry, balanceUpdates)
    Store-->>LedgerService: transaction

    LedgerService->>Store: commit tx

    LedgerService->>EventSink: EventTransactionSettled

    LedgerService-->>Caller: PostTransferResult{Transaction, DebitEntry, CreditEntry}
```

## Calls to Other Services

_None._ LedgerService is the terminal bookkeeping service; all operations execute directly against the Store and Chain manager.
