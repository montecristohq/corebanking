# Publish Rate

## Description

Records a new FX rate for a currency pair. The rate includes mid, buy, and sell rates together with the spread in basis points and a validity window (`ValidFrom` / `ValidTo`). Rates are immutable once published; corrections require publishing a new rate with an updated validity window. The source type indicates the rate origin (e.g. `LIVE_RATE`, `SPOT`, `INDICATIVE`).

## Actors

| Actor | Role |
|-------|------|
| Caller | FX rate feed, treasury operations, pricing engine |
| FXService | Validates the rate and persists the record |
| Store | Persists the `fx_rate_record` |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant FXService
    participant Store

    Caller->>FXService: PublishRate(req)

    Note over FXService: Validate base ≠ quote
    Note over FXService: Validate ValidFrom < ValidTo
    Note over FXService: Validate mid/buy/sell rates > 0

    FXService->>Store: InsertFXRateRecord(record)
    Store-->>FXService: fxRateRecord

    FXService-->>Caller: *model.FXRateRecord
```

## Calls to Other Services

_None._ Rate publication is a simple insert with no inter-service dependencies.
