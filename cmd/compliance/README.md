# cmd/compliance

A runnable demonstration of compliance and audit workflows: KYC lifecycle management across multiple jurisdictions, ECDSA chain verification, address management, and risk classification.

## What it demonstrates

- Creating a high-risk natural person identity
- Verifying the ECDSA chain token on an identity version record
- Adding a secondary address in a second jurisdiction (France) to an existing identity
- Initiating KYC reviews for two jurisdictions (GB and FR) with different review methods
- Recording individual compliance checks (sanctions screening, PEP screening) against a KYC record
- Completing GB KYC at ENHANCED level (PASS) and FR KYC at PASS_WITH_CONDITIONS
- Promoting the secondary address to primary (customer relocation)
- Recording a legal name change (marriage) and verifying the chain token on the updated version
- Querying the composite KYC status showing overall usability and per-jurisdiction outcomes
- Reading the current risk classification

## Flow

```
1. Identity created              — Alexandre Dupont, RiskHigh
2. Chain token verified          — initial version
3. Secondary address added       — 45 Rue de Rivoli, Paris, FR (unverified)
4. GB KYC initiated              — hybrid review method
5. Sanctions check recorded      — WorldCheck, PASS
6. PEP check recorded            — WorldCheck, PASS
7. GB KYC completed              — PASS, ENHANCED, next review in 1 year
8. FR KYC initiated              — manual review method
9. FR KYC completed              — PASS_WITH_CONDITIONS, annual review required
10. Primary address promoted     — Paris, FR replaces previous primary
11. Legal name updated           — → Alexandre Dupont-Martin (marriage)
12. Chain token verified         — updated version
13. KYC status printed           — overall level + per-jurisdiction breakdown
14. Risk classification read     — HIGH
```

## Concepts

**Chain verification** — each identity version carries an ECDSA P-256 signature over its content hash; `VerifyChain` confirms the record has not been tampered with since it was written.

**Multi-jurisdiction KYC** — the overall usability level is the worst-case across all jurisdictions linked via the identity's addresses; PASS_WITH_CONDITIONS in FR caps the overall level accordingly.

**Address role** — `PRIMARY` address determines the primary jurisdiction for usability derivation; promoting a secondary address to primary changes which jurisdiction is weighted first.

**KYC check records** — individual check results (sanctions, PEP, document verification, etc.) are recorded against the KYC record before completion, providing a granular audit trail.

## Running

```bash
go run ./cmd/compliance
```

Or as a test (uses in-memory SQLite, no external dependencies):

```bash
go test ./cmd/compliance -v
```
