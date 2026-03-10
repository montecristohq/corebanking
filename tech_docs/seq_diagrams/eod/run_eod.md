# Run EoD

## Description

Processes End-of-Day for a single account. For each active bucket, two atomic transactions are executed: the first assigns `business_day` to all unassigned ledger entries up to the cut-off time and produces a day ledger summary; the second computes accrued interest and updates the bucket balance, then inserts a `DailyBalanceSnapshot`. Running EoD twice on the same day is idempotent — a correction snapshot is inserted (`is_corrected=true`) referencing the previous one. After all buckets are processed, all active `EOD`-triggered sweep rules are executed in priority order.

If `SweepOptimise` is enabled on the account, the default bucket's sweep is deferred: the next-day obligations (standing orders due tomorrow + direct debit mandate maximums) are calculated first, and only the balance in excess of that reserve is swept.

Per-bucket errors are non-fatal; processing continues with remaining buckets.

## Actors

| Actor | Role |
|-------|------|
| Caller | Scheduler or batch orchestrator |
| EoDService | Iterates buckets, computes interest, produces snapshots, runs sweeps |
| Store | Reads account/bucket state; writes snapshots and balance updates |
| SweepService | Executes each EOD-triggered sweep rule |
| EventSink | Receives domain events |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant EoDService
    participant Store
    participant SweepService
    participant EventSink

    Caller->>EoDService: RunEoD(req{accountID, cutOffUTC, businessDay})

    EoDService->>Store: GetAccount(accountID)
    Store-->>EoDService: account

    EoDService->>Store: CurrentAccountVersion(accountID)
    Store-->>EoDService: accountVersion (SweepOptimise flag)

    EoDService->>Store: AccountBuckets(accountID)
    Store-->>EoDService: buckets (active buckets)

    loop for each active bucket
        Note over EoDService: processBucket(bucket, cutOffUTC, businessDay)

        EoDService->>Store: WithTx — Tx 1: assign business days + summarise
        Store-->>EoDService: AssignBusinessDay(bucketID, cutOffUTC, businessDay)
        Store-->>EoDService: DayLedgerSummary(bucketID, businessDay)

        EoDService->>Store: WithTx — Tx 2: compute interest + snapshot
        Store-->>EoDService: CurrentBucketBalance(bucketID)
        Store-->>EoDService: GetInterestStructure(bucketID)

        Note over EoDService: computeInterest(balance, structure)<br/>= balance × annualRate / divisorDays

        Store-->>EoDService: InsertDailyBalanceSnapshot(snapshot)
        Store-->>EoDService: UpdateBucketBalance(bucketID, +accruedInterest)
    end

    Note over EoDService: runEoDSweeps(accountID, businessDay)

    EoDService->>Store: ActiveSweepRules(accountID, trigger=EOD)
    Store-->>EoDService: sweepRules (ordered by priority)

    alt SweepOptimise enabled
        EoDService->>Store: ActiveStandingOrders(accountID)
        Store-->>EoDService: standingOrders

        EoDService->>Store: ActiveDirectDebitMandates(accountID)
        Store-->>EoDService: mandates

        Note over EoDService: nextDayObligations = sum of standing orders due tomorrow<br/>+ sum of mandate max_amount_minor
        Note over EoDService: Reserve obligation amount in default bucket before sweeping
    end

    loop for each sweep rule (by priority)
        EoDService->>SweepService: ExecuteSweep(rule, businessDay)
        SweepService-->>EoDService: sweepExecution
    end

    EoDService->>EventSink: EventEoDCompleted

    EoDService-->>Caller: RunEoDResult{Snapshots, SweepExecutions, Errors}
```

## Calls to Other Services

| Service | Method | Reason |
|---------|--------|--------|
| SweepService | `ExecuteSweep` | EOD-triggered sweep rules must be executed after snapshots are produced. SweepService owns sweep rule execution logic, amount calculation, same/cross-currency routing, and execution record persistence. EoDService delegates entirely rather than duplicating this logic. |
