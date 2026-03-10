# Create Conversion

## Description

Creates a pending FX conversion request in `PENDING_RATE_REQUEST` status. At this stage no ledger entries are posted and no rate is applied. The request records the source and target buckets, the fixed side (`SOURCE` or `TARGET`), the fixed amount, and the instruction that triggered the conversion (e.g. a sweep rule ID). The actual rate application and ledger posting occur via `ExecuteConversion`.

## Actors

| Actor | Role |
|-------|------|
| Caller | SweepService (cross-currency sweep), or external consumer |
| FXService | Validates inputs and creates the pending record |
| Store | Persists the `fx_conversion_request` record |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant FXService
    participant Store

    Caller->>FXService: CreateConversion(req)

    Note over FXService: Validate source ≠ target bucket
    Note over FXService: Validate fixed amount > 0

    FXService->>Store: InsertFXConversionRequest(record{status=PENDING_RATE_REQUEST})
    Store-->>FXService: fxConversionRequest

    FXService-->>Caller: *model.FXConversionRequest
```

## Calls to Other Services

_None._ Conversion creation is a record of intent only; no funds move at this stage.
