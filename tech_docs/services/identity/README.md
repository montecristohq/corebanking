# IdentityService

`IdentityService` is an **interface** defined in `service/service.go`. The default implementation is the unexported `identityService` struct in `service/identity.go`.

Accessed via `bank.Identity()`. To inject a custom implementation pass `service.WithIdentityService(impl)` to `corebanking.Open` or `corebanking.OpenWithKey`.

Manages identity reference data: creation, legal name changes, address management, risk classification, and ECDSA chain token verification.

---

## Overview

An **Identity** represents a natural person or legal entity in the system. Every mutable attribute is stored in a bi-temporal version record (`identity_version`). The service maintains a cryptographically-signed hash chain across versions so any tampering is detectable.

---

## Configuration

| Option | Default | Description |
|---|---|---|
| `TxTimeout` | 10 s | Per-operation timeout |
| `WithIdentityService(impl)` | default impl | Replaces the default implementation |

---

## Public Methods

### `Create(ctx, CreateIdentityRequest) (*CreateIdentityResult, error)`

Creates a new identity with its first version and initial risk classification.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `IdentityType` | `model.IdentityType` | Yes | `NATURAL_PERSON` or `LEGAL_ENTITY` |
| `LegalName` | string | Yes | Full legal name |
| `DisplayName` | string | No | Preferred short name |
| `ContactEmail` | string | No | Primary contact e-mail |
| `ContactPhone` | string | No | Primary contact phone |
| `PrincipalID` | model.ID | Yes | Operator performing the action |
| `CorrelationID` | model.ID | Yes | Caller-supplied trace ID |
| `RiskClassification` | `model.RiskClassification` | No | Defaults to `LOW` |

**Writes**: `identity`, `identity_version`, `identity_risk_version`

**Events emitted**: `IDENTITY_CREATED`

**Chain token**: Genesis token sealed with empty prior (`""`).

---

### `UpdateLegalName(ctx, UpdateLegalNameRequest) (*model.IdentityVersion, error)`

Records a legal name change. Closes the current `identity_version` (sets `vt_to = vtFrom`, `st_to = now`) and inserts a new version chained from the previous token.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `IdentityID` | model.ID | Yes | Target identity |
| `NewLegalName` | string | Yes | New legal name |
| `VtFrom` | time.Time | No | Effective date (defaults to now) |
| `RecordReason` | string | No | Audit reason |
| `PrincipalID` | model.ID | Yes | Operator |
| `CorrelationID` | model.ID | Yes | Trace ID |

**Writes**: closes `identity_version`, inserts new `identity_version`

**Events emitted**: `IDENTITY_LEGAL_NAME_CHANGED`

---

### `AddAddress(ctx, AddAddressRequest) (*model.Address, *model.IdentityAddress, error)`

Adds a new secondary address to an identity. Primary addresses must be promoted via `PromotePrimaryAddress`.

**Request fields**

| Field | Type | Required | Description |
|---|---|---|---|
| `IdentityID` | model.ID | Yes | Target identity |
| `AddressType` | `model.AddressType` | Yes | `RESIDENTIAL`, `CORRESPONDENCE`, etc. |
| `Line1..Country` | string | Yes | Address fields |
| `SubRegion` | string | No | ISO-3166-2 code; appended to jurisdiction_code |
| `Role` | `model.AddressRole` | Yes | Must be `SECONDARY` (use `PromotePrimaryAddress` for primary) |
| `IsVerified` | bool | No | Whether the address has been verified |
| `RecordReason` | string | No | Audit reason |

**Derived**: `JurisdictionCode = Country` (or `Country:SubRegion` if SubRegion set)

**Writes**: `address`, `identity_address`

**Events emitted**: `IDENTITY_SECONDARY_ADDRESS_ADDED`

---

### `PromotePrimaryAddress(ctx, PromotePrimaryAddressRequest) error`

Promotes a secondary address to primary. Validates:
1. The address exists as a current secondary link.
2. A KYC record exists for the address's jurisdiction.

Closes the current primary link and inserts a new link with `role = PRIMARY`.

**Writes**: closes `identity_address` (old primary), inserts new `identity_address`

**Events emitted**: `IDENTITY_PRIMARY_ADDRESS_CHANGED`

---

### `VerifyChain(ctx, *model.IdentityVersion) (bool, error)`

Verifies the ECDSA chain token on a version record. Fetches the immediately preceding version's token (by `st_from`) to use as the prior token. Returns `true` if valid.

**Reads**: `identity_version` (via `PriorIdentityVersion`)

---

### `GetIdentity(ctx, id) (*model.Identity, error)`

Returns the identity core record.

### `CurrentVersion(ctx, id) (*model.IdentityVersion, error)`

Returns the current bi-temporal version (`vt_to IS NULL AND st_to IS NULL`).

### `CurrentRisk(ctx, id) (*model.IdentityRiskVersion, error)`

Returns the current risk classification version.

---

## Domain Events

| Event type | Trigger |
|---|---|
| `IDENTITY_CREATED` | `Create` |
| `IDENTITY_LEGAL_NAME_CHANGED` | `UpdateLegalName` |
| `IDENTITY_SECONDARY_ADDRESS_ADDED` | `AddAddress` |
| `IDENTITY_PRIMARY_ADDRESS_CHANGED` | `PromotePrimaryAddress` |

---

## Chain Token Design

Version chain data hashed for each `identity_version`:

```json
{
  "entity_id":    "<identity_id>",
  "version_id":   "<version_id>",
  "legal_name":   "<legal_name>",
  "display_name": "<display_name>"
}
```

- Genesis token: `Seal(data, "")` — prior token is empty string.
- Subsequent tokens: `Seal(data, priorVersion.ChainToken)`.
- Verification: `Verify(data, priorToken, version.ChainToken)` — uses `PriorIdentityVersion` to fetch the correct prior.

---

## Error Conditions

| Error | Condition |
|---|---|
| `legal_name is required` | Empty `LegalName` on create |
| `use PromotePrimaryAddress...` | Attempted to add a `PRIMARY` address directly |
| `PRIMARY_PROMOTION_REQUIRES_PRIOR_KYC` | No KYC record for the new jurisdiction, or address not a current secondary |
| `operation timed out` | `TxTimeout` exceeded |
