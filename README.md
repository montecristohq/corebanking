# corebanking

[![GoDoc](https://godoc.org/gitlab.com/possumco/corebanking?status.svg)](https://godoc.org/gitlab.com/possumco/corebanking)

A Go implementation of a core banking platform.

The implementation provides the domain services, persistence layer, and tamper-evident audit infrastructure needed to model retail savings and current accounts in accordance with the [Core Banking Account Specification](docs/core_banking_spec.md) (v1.3.0).

Specifically it provides the management features for creating and operating accounts which comprise multiple buckets (and containing at least one, the *default bucket*), in which each bucket can have specific traits (e.g. savings accounts, credit accounts etc.), sometimes referred to as pots or jars. The default bucket is used to provide external interactions (receive/pay money etc.) and any additional buckets are internal only.

Accounts support three ownership models: **SOLE** (one owner, fixed), **JOINT** (two owners, fixed), and **MULTIPLE** (one or more owners, mutable). For JOINT and MULTIPLE accounts the account's usability level is derived from the worst-case KYC state across all current owners — adding an owner with a pending review immediately restricts the account until their review completes.

## Overview

The platform manages the full lifecycle of banking identities, accounts, and the money movements between them. All data is **bi-temporal** (valid-time + system-time) so every historical state is queryable and every change is auditable. Ledger entries are protected by **ECDSA P-256 signed chain hashes** that make tampering detectable.

### Architecture

```bash
cmd/
  compliance/   — compliance & KYC demo scenario
  multiowner/   — MULTIPLE ownership account lifecycle demo
  retail/       — retail current account demo scenario
  savings/      — savings account with FX conversion demo scenario

service/        — domain service layer (business logic)
store/
  sqlstore/     — domain SQL methods wrapping a dbstore.Store
model/          — domain types (bi-temporal, value types, enums)
chain/          — ECDSA chain-hash integrity manager
```

The persistence layer is built on [`gitlab.com/possumco/dbstore`](https://gitlab.com/possumco/dbstore), which provides a dialect-aware `Store` type (SQLite and PostgreSQL), prepared-statement caching, and helper functions for timestamp and nullable-value marshalling. The `store/sqlstore` package adds domain-specific query methods on top of that foundation.

Services are exposed as `interface` types with default in-process implementations.  This permits engineers to create their own wrapper implementations (e.g. to create microservices) if desired.

### Quick start

```go
import (
    "gitlab.com/possumco/dbstore"
    "gitlab.com/possumco/finance"
    "gitlab.com/possumco/corebanking"
    "gitlab.com/possumco/corebanking/service"
    "gitlab.com/possumco/corebanking/store/sqlstore"
)

// 1. Open the database store (caller chooses the backend).
st, err := dbstore.OpenSqlite(":memory:", dbstore.WithPragmas(sqlstore.SQLitePragmas), dbstore.WithSchema(sqlstore.Schema))
if err != nil { log.Fatal(err) }

// 2. Open the bank, passing the store directly.
b, err := corebanking.Open(st, corebanking.WithMaxBuckets(10))
if err != nil { log.Fatal(err) }
defer b.Close()

// 3. Use domain services.
gbp, _ := finance.Get("GBP")
result, err := b.Account().Open(ctx, service.OpenAccountRequest{
    OwnerIdentityIDs: []model.ID{identityID},
    OwnershipType:    model.OwnershipSole,
    AccountName:      "Current Account",
    Currency:         gbp,
    PrincipalID:      principalID,
    CorrelationID:    correlationID,
})
```

For PostgreSQL, create the store with `dbstore.OpenPostgres(db)` (schema must be pre-applied externally) and pass it to `corebanking.Open` identically.

### Data schema

```mermaid
erDiagram
    identity ||--o{ identity_version : "versioned"
    identity ||--o{ identity_risk_version : "risk"
    identity ||--o{ identity_address : "linked"
    identity ||--o{ kyc_record : "reviewed"
    address ||--o{ identity_address : "linked"
    kyc_record ||--o{ kyc_check : "checks"

    account ||--o{ account_version : "versioned"
    account ||--o{ account_owner : "owners"
    account ||--o{ account_usability_state : "usability"
    account ||--o{ standing_order : "payments"
    identity ||--o{ account_owner : "owns"

    account ||--o{ bucket_definition : "contains"
    bucket_definition ||--o{ bucket_version : "versioned"
    bucket_definition ||--o{ bucket_balance : "balance"
    bucket_definition ||--o{ daily_balance_snapshot : "eod"
    bucket_rule_set ||--o{ bucket_version : "governs"
    interest_structure ||--o{ bucket_version : "interest"

    account ||--o{ ledger_entry : "entries"
    bucket_definition ||--o{ ledger_entry : "entries"
    transaction ||--o{ ledger_entry : "groups"

    account ||--o{ sweep_rule_definition : "rules"
    sweep_rule_definition ||--o{ sweep_execution : "history"
    account ||--o{ fx_conversion_request : "conversions"
    fx_rate_record }o--o{ fx_conversion_request : "rate"
```

## Services

| Service | Responsibility |
| --- | --- |
| **Identity** | Create and update natural-person / legal-entity identities; address management; KYC-triggered name-change workflow; ECDSA chain verification |
| **Account** | Open accounts (SOLE/JOINT/MULTIPLE) with a default bucket; activate / close; change owners (MULTIPLE); sweep-optimise flag; standing-order management; account usability state |
| **KYC** | Initiate and complete KYC reviews per jurisdiction; record individual checks; compute aggregate usability level (FULL → BLOCKED); `RecomputeUsability` re-derives account usability from the worst-case KYC state across all current owners |
| **Bucket** | Create non-default buckets with composable traits; enforce rule-set constraints; close buckets with residual-balance sweep |
| **Ledger** | Post transfers, external credits, FX legs, and reversals; per-bucket tamper-evident chain hashes; debit validation (origin, limits, FIXED_TERM lock) |
| **FX** | Publish exchange rates; create and execute inter-bucket FX conversions |
| **Sweep** | Define and execute sweep rules (explicit amount types: full, fixed, excess-above, to-target); record immutable execution history |
| **EoD** | End-of-day processing per account: assign business day, snapshot balances, run sweep rules (priority order or cost-optimised), compute accrued interest |

## Key design decisions

**Bi-temporal records** — every mutable entity carries `vt_from/vt_to` (valid time) and `st_from/st_to` (system time). Closing a version sets the `_to` timestamps; a new version is inserted for the new state. This enables point-in-time and as-of queries.

**Composable bucket traits** — buckets are typed by a set of orthogonal traits (`TRANSACTIONAL`, `SAVINGS`, `NOTICE_PERIOD`, `FIXED_TERM`, `FOREIGN_CURRENCY`, `ESCROW`, …). `BucketRuleSet` enforces constraints specific to the active trait combination.

**ECDSA chain hashes** — the `chain` package seals each version/entry with a signed hash of its content chained to the prior token. Verification detects both field tampering and record reordering.

**EoD sweep optimisation** — when `SweepOptimise` is enabled on an account, the EoD sweep reserves the default bucket's next-day standing-order and direct-debit obligations before sweeping any excess to savings buckets, preventing inadvertent payment failures.

**Multi-owner accounts** — `OwnershipType` is fixed at account creation: `SOLE` (1 owner), `JOINT` (2 owners, immutable), or `MULTIPLE` (N ≥ 1 owners, mutable). For JOINT and MULTIPLE accounts usability is always the worst-case across all current owners' KYC states. `ChangeOwners` atomically adds and removes owners in a single transaction and automatically triggers `RecomputeUsability`. An owner may remove themselves (self-removal) as long as at least one other owner is added in the same call. `CloseAccount` accepts a `ResidualFundsAccountID` referencing the external account that should receive remaining funds, and atomically closes all owner records with the account.

**Ledger atomicity / TOCTOU prevention** — every ledger-mutating operation (`PostTransfer`, `PostFXTransfer`, `PostExternalCredit`, `ReverseEntry`) performs all balance reads, rule-set validation, chain-token computation, and writes inside a **single database transaction**. This eliminates the time-of-check/time-of-use race where a concurrent operation could alter a balance or bucket version between the read that validated the transfer and the write that applied it. `ReverseEntry` additionally combines the reversal post and the `MarkEntryReversed` update into that same transaction so the two steps cannot diverge. See [`tech_docs/services/ledger/`](tech_docs/services/ledger/) for full details.

**finance.Money** — all externally visible monetary amounts use `gitlab.com/possumco/finance.Money` (amount + currency in one value). The persistence layer stores the constituent `amount_minor` and `currency` columns separately.

## Running the demos

```bash
go run ./cmd/retail       # retail current account scenario
go run ./cmd/savings      # savings + FX conversion scenario
go run ./cmd/compliance   # identity / KYC compliance scenario
go run ./cmd/multiowner   # MULTIPLE ownership, KYC gating, ownership transfer
```

## Testing

```bash
go test ./...                      # run all tests
go test -cover ./...               # with per-package coverage (all ≥ 70%)
go test ./store/sqlstore/... -v    # store integration tests (in-memory SQLite)
```

Coverage summary (representative):

| Package | Coverage |
|---|---|
| `corebanking` (integration) | ≥ 80% |
| `chain` | ≥ 83% |
| `model` | ≥ 80% |
| `service` | ≥ 70% |
| `store/sqlstore` | ≥ 79% |
| `cmd/*` | ≥ 77% |

## Technical documentation

Detailed service and data-model documentation lives in [`tech_docs/`](tech_docs/):

- [`tech_docs/services/identity/`](tech_docs/services/identity/) — identity & address lifecycle
- [`tech_docs/services/account/`](tech_docs/services/account/) — account opening, usability, EoD config
- [`tech_docs/services/bucket/`](tech_docs/services/bucket/) — bucket traits, rule sets, closure
- [`tech_docs/services/ledger/`](tech_docs/services/ledger/) — transaction model, chain integrity
- [`tech_docs/services/kyc/`](tech_docs/services/kyc/) — KYC review workflow, jurisdiction rules
- [`tech_docs/services/fx/`](tech_docs/services/fx/) — FX rate publication, conversion lifecycle
- [`tech_docs/services/sweep/`](tech_docs/services/sweep/) — sweep rule types, policy engine
- [`tech_docs/services/eod/`](tech_docs/services/eod/) — end-of-day processing, interest accrual
- [`tech_docs/data_model/`](tech_docs/data_model/) — physical data model, table definitions, data dictionary

The authoritative domain specification is [`docs/core_banking_spec.md`](docs/core_banking_spec.md) (v1.3.0).
