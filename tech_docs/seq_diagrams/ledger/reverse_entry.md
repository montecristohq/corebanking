# Reverse Entry

## Description

Posts a correcting reversal for a previously posted ledger entry. The original entry must not already be reversed. A mirror-image entry is created (opposite sign, `origin_type=CORRECTION`) and the original entry is marked as reversed. The new balance is computed as the inverse of the original operation. The reversal entry is sealed into the per-bucket chain sequence, and both the reversal insertion and the original entry update are atomic.

## Actors

| Actor | Role |
|-------|------|
| Caller | Compliance officer, operations team, or internal correction process |
| LedgerService | Validates reversibility, posts mirror entry |
| Store | Reads original entry; atomically writes reversal and marks original |
| Chain | ECDSA P-256 signing of the reversal entry |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant LedgerService
    participant Store
    participant Chain

    Caller->>LedgerService: ReverseEntry(originalEntryID, principalID, correlationID, reason)

    LedgerService->>Store: WithTx (open transaction)
    Store-->>LedgerService: tx

    LedgerService->>Store: GetLedgerEntryTx(originalEntryID)
    Store-->>LedgerService: originalEntry

    Note over LedgerService: Validate entry is not already reversed

    Note over LedgerService: Compute reversal: opposite entry type, balance = inversed

    Note over LedgerService,Chain: Seal reversal entry
    LedgerService->>Store: LastLedgerEntryForBucket(bucketID)
    Store-->>LedgerService: priorEntry
    LedgerService->>Chain: Seal(reversalEntryData{origin_type=CORRECTION}, priorToken)
    Chain-->>LedgerService: chainToken

    LedgerService->>Store: PostTransactionInTx(reversalEntry, balanceUpdate)
    Store-->>LedgerService: reversalEntry

    LedgerService->>Store: MarkEntryReversedInTx(originalEntryID, reversalEntryID)
    Store-->>LedgerService: ok

    LedgerService->>Store: commit tx

    LedgerService-->>Caller: *model.LedgerEntry (reversal)
```

## Calls to Other Services

_None._ Entry reversal is entirely within LedgerService, the Store, and the Chain manager.
