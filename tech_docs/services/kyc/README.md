# KYCService

`KYCService` is an **interface** defined in `service/service.go`. The default implementation is the unexported `kycService` struct in `service/kyc.go`.

Accessed via `bank.KYC()`. To inject a custom implementation pass `service.WithKYCService(impl)` to `corebanking.Open` or `corebanking.OpenWithKey`.

Manages KYC (Know Your Customer) review lifecycle, individual check recording, and account usability state derivation from KYC outcomes.

---

## Overview

KYC is performed per-identity, per-jurisdiction. Each review is a `kyc_record` progressing through: `IN_PROGRESS → PASS | PASS_WITH_CONDITIONS | FAIL | INCONCLUSIVE | EXPIRED | WITHDRAWN`.

Each review may contain multiple `kyc_check` records (e.g., sanctions screening, PEP screening, document verification). Checks are immutable once recorded.

KYC outcomes drive account usability: the worst outcome across all active jurisdictions (weighted by address role) determines the `AccountUsabilityState`.

---

## Configuration

| Option | Default | Description |
|---|---|---|
| `TxTimeout` | 10 s | Per-operation timeout |
| `WithKYCService(impl)` | default impl | Replaces the default implementation |

---

## Public Methods

### `InitiateReview(ctx, InitiateKYCReviewRequest) (*model.KYCRecord, error)`

Creates a new KYC review record with outcome `IN_PROGRESS`.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `IdentityID` | model.ID | Yes | Target identity |
| `JurisdictionCode` | string | Yes | e.g. `"GB"`, `"FR"`, `"US:CA"` |
| `RuleSetID` | model.ID | No | FK → `kyc_jurisdiction_rule_set` |
| `ReviewType` | `model.KYCReviewType` | Yes | `INITIAL`, `PERIODIC`, `TRIGGERED`, `ENHANCED` |
| `ReviewMethod` | `model.ReviewMethod` | Yes | `AUTOMATED`, `MANUAL`, `HYBRID` |
| `TriggerEventID` | model.ID | No | Link to `kyc_trigger_event` |
| `Notes` | string | No | Internal notes |
| `PrincipalID` | model.ID | Yes | Operator |
| `CorrelationID` | model.ID | Yes | Trace ID |

**Writes**: `kyc_record`

**Events emitted**: `KYC_REVIEW_REQUIRED`

---

### `CompleteReview(ctx, CompleteKYCReviewRequest) error`

Records the outcome of a KYC review. Optionally re-evaluates account usability if `RecomputeUsability = true`.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `KYCRecordID` | model.ID | Yes | The review to complete |
| `IdentityID` | model.ID | Yes | Target identity |
| `JurisdictionCode` | string | Yes | Used in event payload |
| `Outcome` | `model.KYCOutcome` | Yes | Final outcome |
| `OutcomeReason` | string | No | Explanation |
| `VerificationLevel` | string | No | e.g. `"STANDARD"`, `"ENHANCED"` |
| `ReviewerID` | string | No | Reviewer identifier |
| `NextReviewDue` | *time.Time | No | Next periodic review date |
| `RecomputeUsability` | bool | No | If true, triggers usability recomputation |
| `AccountID` | model.ID | Conditional | Required if `RecomputeUsability = true` |

**Writes**: updates `kyc_record` (sets `completed_at`, `outcome`, etc.); optionally upserts `account_usability_state`

**Events emitted**: `KYC_REVIEW_COMPLETED`

---

### `RecordCheck(ctx, RecordKYCCheckRequest) (*model.KYCCheck, error)`

Records an individual check within an in-progress review. Checks are **immutable** once inserted.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `KYCRecordID` | model.ID | Yes | Parent review |
| `RequirementID` | model.ID | Yes | Which requirement this satisfies |
| `CheckType` | `model.RequirementType` | Yes | `SANCTIONS_SCREEN`, `PEP_SCREEN`, `ID_DOC`, `ADDRESS_PROOF`, etc. |
| `Provider` | string | No | External provider (e.g. `"WorldCheck"`) |
| `ProviderReference` | string | No | Provider's reference ID |
| `Outcome` | `model.CheckOutcome` | Yes | `PASS`, `FAIL`, `REFER`, `UNABLE_TO_CHECK` |
| `OutcomeDetail` | string | No | Provider narrative |
| `PerformedAt` | *time.Time | No | When the check was performed |

**Writes**: `kyc_check`

---

### `LatestRecord(ctx, identityID, jurisdictionCode) (*model.KYCRecord, error)`

Returns the most recent KYC record for an identity/jurisdiction pair.

---

### `CurrentStatus(ctx, identityID) (*model.IdentityKYCStatus, error)`

Computes the overall KYC status across all active jurisdictions for an identity. Iterates current address links (`is_jurisdiction_active = true`) and aggregates outcomes.

**Result**

| Field | Description |
|---|---|
| `OverallLevel` | Worst usability across all jurisdictions |
| `Jurisdictions` | Per-jurisdiction status slice |

Each jurisdiction status contains: `JurisdictionCode`, `AddressRole`, `CurrentOutcome`, `VerificationLevel`, `LastReviewCompleted`, `NextReviewDue`, `InProgressReviewID`.

---

## KYC Outcome → Usability Mapping

| Outcome | Primary address | Secondary address |
|---|---|---|
| `PASS` / `PASS_WITH_CONDITIONS` | `FULL` | `FULL` |
| `IN_PROGRESS` | `INBOUND_ONLY` | `LIMITED` |
| `EXPIRED` | `READ_ONLY` | `LIMITED` |
| `FAIL` / `INCONCLUSIVE` / `WITHDRAWN` | `BLOCKED` | `BLOCKED` |
| No KYC record | `BLOCKED` | `BLOCKED` |

The overall usability is the **minimum** (worst) level across all active jurisdictions.

---

## Usability Ordinal (internal)

`usabilityOrdinal` assigns numeric priority for comparison:

| Level | Ordinal |
|---|---|
| `BLOCKED` | 0 (worst) |
| `READ_ONLY` | 1 |
| `INBOUND_ONLY` | 2 |
| `LIMITED` | 3 |
| `FULL` | 4 (best) |

---

## Domain Events

| Event type | Trigger |
|---|---|
| `KYC_REVIEW_REQUIRED` | `InitiateReview` |
| `KYC_REVIEW_COMPLETED` | `CompleteReview` |

---

## Error Conditions

| Error | Condition |
|---|---|
| `identity_id and jurisdiction_code are required` | Missing required fields |
| `operation timed out` | `TxTimeout` exceeded |
