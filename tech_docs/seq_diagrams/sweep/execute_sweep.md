# Execute Sweep

## Description

Executes a single sweep rule, always producing a `SweepExecution` record regardless of outcome. The sweep amount is calculated from the source bucket's available balance and the rule's amount type. If the amount is zero or below the minimum, a `SKIPPED` execution is recorded with a skip reason. For same-currency sweeps, a transfer is posted via LedgerService. For cross-currency sweeps, an FX conversion is created then immediately executed. Transfer failures produce a `FAILED` execution record rather than propagating the error.

## Actors

| Actor | Role |
|-------|------|
| Caller | EoDService (EOD-triggered rules), or external consumer (manual/scheduled rules) |
| SweepService | Calculates amount, routes to ledger or FX, records outcome |
| Store | Reads balances and bucket definitions; persists sweep execution |
| LedgerService | Posts the transfer for same-currency sweeps |
| FXService | Creates and executes conversion for cross-currency sweeps |
| EventSink | Receives domain events |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant SweepService
    participant Store
    participant LedgerService
    participant FXService
    participant EventSink

    Caller->>SweepService: ExecuteSweep(req)

    SweepService->>Store: CurrentBucketBalance(sourceBucketID)
    Store-->>SweepService: sourceBalance

    SweepService->>Store: GetBucketDefinition(sourceBucketID)
    Store-->>SweepService: sourceDef

    SweepService->>Store: GetBucketDefinition(targetBucketID)
    Store-->>SweepService: targetDef

    Note over SweepService: calculateSweepAmount(rule, availableBalance)<br/>→ (amount, skipReason)

    alt amount ≤ 0 or below minimum
        SweepService->>Store: InsertSweepExecution(SKIPPED, skipReason)
        Store-->>SweepService: sweepExecution
        SweepService-->>Caller: sweepExecution (skipped)
    else same currency
        SweepService->>LedgerService: PostTransfer(sourceBucketID, targetBucketID, amount)
        LedgerService-->>SweepService: PostTransferResult (or error)

        alt transfer succeeded
            SweepService->>Store: InsertSweepExecution(COMPLETED, entryIDs)
            SweepService->>EventSink: EventSweepExecuted
        else transfer failed
            SweepService->>Store: InsertSweepExecution(FAILED, errorReason)
        end

        Store-->>SweepService: sweepExecution
        SweepService-->>Caller: sweepExecution
    else cross currency
        SweepService->>FXService: CreateConversion(sourceBucketID, targetBucketID, fixedSide, amount)
        FXService-->>SweepService: conversionRequest

        SweepService->>FXService: ExecuteConversion(conversionRequest.ID)
        FXService-->>SweepService: executedConversion (or error)

        alt conversion succeeded
            SweepService->>Store: InsertSweepExecution(COMPLETED, conversionID)
            SweepService->>EventSink: EventSweepExecuted
        else conversion failed
            SweepService->>Store: InsertSweepExecution(FAILED, errorReason)
        end

        Store-->>SweepService: sweepExecution
        SweepService-->>Caller: sweepExecution
    end
```

## Calls to Other Services

| Service | Method | Reason |
|---------|--------|--------|
| LedgerService | `PostTransfer` | Same-currency sweeps move funds between buckets; LedgerService is the authoritative bookkeeping service and enforces all rule-set constraints. |
| FXService | `CreateConversion` | Cross-currency sweeps require an FX conversion record to be created first, establishing the fixed side, amounts, and triggering instruction before rate application. |
| FXService | `ExecuteConversion` | After creation, the conversion must be executed to apply the current best rate and post the cross-currency ledger entries via LedgerService (called internally by FXService). |
