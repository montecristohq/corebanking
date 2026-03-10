# Create Sweep Rule

## Description

Creates a bi-temporal sweep rule definition for an account. The rule records the source and target buckets, the trigger type (`EOD`, `BALANCE_THRESHOLD`, `SCHEDULE`, `MANUAL`), the amount calculation type (`FULL_BALANCE`, `FIXED`, `EXCESS_ABOVE`, `TO_TARGET_BALANCE`), optional min/max sweep limits, rule priority, and the FX process to use for cross-currency sweeps. Rules are ordered by priority when multiple apply simultaneously.

## Actors

| Actor | Role |
|-------|------|
| Caller | Product configuration, operations |
| SweepService | Validates inputs and persists the rule |
| Store | Persists the `sweep_rule_definition` record |

## Sequence Diagram

```mermaid
sequenceDiagram
    participant Caller
    participant SweepService
    participant Store

    Caller->>SweepService: CreateSweepRule(req)

    Note over SweepService: Validate source ≠ target bucket
    Note over SweepService: Validate amount parameters are consistent

    SweepService->>Store: InsertSweepRuleDefinition(rule)
    Store-->>SweepService: sweepRuleDefinition

    SweepService-->>Caller: *model.SweepRuleDefinition
```

## Calls to Other Services

_None._ Rule creation is a data record; execution is triggered later by EoDService or other callers via `ExecuteSweep`.
