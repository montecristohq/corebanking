# Execute Conversion

## Description

Executes a previously created FX conversion request. The best available rate for the currency pair at the current time is fetched. Source and target amounts are calculated from the fixed side: if `SOURCE` is fixed, the target amount is `round(sourceAmount × sellRate)`; if `TARGET` is fixed, the source amount is `round(targetAmount / sellRate)`. The cross-currency double-entry is posted via LedgerService. The conversion record is updated to `EXECUTED` with the applied rate and entry IDs. The operation is idempotent for already-`EXECUTED` conversions.

## Actors

| Actor | Role |
|-------|------|
| Caller | SweepService (cross-currency sweep), or external consumer |
| FXService | Looks up rate, computes amounts, updates conversion record |
| Store | Reads conversion and rate; updates conversion status |
| LedgerService | Posts the cross-currency double-entry ledger transaction |
| EventSink | Receives domain events |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant FXService
    participant Store
    participant LedgerService
    participant EventSink

    Caller->>FXService: ExecuteConversion(req)

    FXService->>Store: GetFXConversionRequest(requestID)
    Store-->>FXService: conversionRequest

    alt already EXECUTED
        FXService-->>Caller: existing conversionRequest (idempotent)
    else PENDING_RATE_REQUEST
        FXService->>Store: BestFXRate(baseCurrency, quoteCurrency, now)
        Store-->>FXService: fxRateRecord

        Note over FXService: Calculate amounts based on FixedSide:<br/>SOURCE fixed → target = round(fixed × sellRate)<br/>TARGET fixed → source = round(fixed / sellRate)

        FXService->>LedgerService: PostFXTransfer(sourceBucketID, destBucketID, sourceAmount, targetAmount, rateRecordID)
        LedgerService-->>FXService: PostFXTransferResult{DebitEntryID, CreditEntryID}

        FXService->>Store: UpdateFXConversionStatus(requestID, EXECUTED, appliedRate, entryIDs)
        Store-->>FXService: ok

        FXService->>EventSink: EventFXConversionExecuted

        FXService-->>Caller: *model.FXConversionRequest (status=EXECUTED)
    end
```

## Calls to Other Services

| Service | Method | Reason |
|---------|--------|--------|
| LedgerService | `PostFXTransfer` | The actual movement of funds between the source and target buckets must be posted as a double-entry ledger transaction. LedgerService owns all bookkeeping; FXService supplies the pre-computed amounts and delegates the atomic write to it. |
