# cmd/multiowner

A runnable demonstration of a MULTIPLE-ownership account lifecycle: founding, partner onboarding, KYC-gated usability, atomic ownership transfer, and closure.

## What it demonstrates

- Opening a MULTIPLE-ownership account with a single founding owner
- How KYC gating applies to multi-owner accounts: usability is the worst-case across all current owners
- Adding a new owner whose KYC is still IN_PROGRESS, immediately downgrading account usability to INBOUND_ONLY
- Completing KYC for the new owner, restoring FULL_ACCESS
- Atomically removing one owner and adding another in a single `ChangeOwners` call (including self-removal by the initiating owner)
- Closing a MULTIPLE-ownership account with a recorded `ResidualFundsAccountID`
- Domain events emitted for each ownership change

## Flow

```
Phase 1 — Alice founds the account
  1. Identity created   — Alice Founder
  2. KYC completed      — Alice, PASS
  3. Account opened     — PARTNERSHIP_CURRENT, GBP, MULTIPLE, Alice as sole owner
  4. Account activated  — usability → FULL (Alice has PASS)
  5. Capital deposited  — £50,000 external credit

Phase 2 — Bob joins; KYC gates usability
  6.  Identity created  — Bob Partner
  7.  KYC initiated     — Bob, IN_PROGRESS
  8.  ChangeOwners      — Alice adds Bob (atomic); RecomputeUsability fires
  9.  Usability shown   — INBOUND_ONLY (Bob's KYC pending)
  10. KYC completed     — Bob, PASS; RecomputeUsability fires
  11. Usability shown   — FULL (all owners have PASS)

Phase 3 — Ownership transfer: Alice exits, Carol takes over
  12. Identity created  — Carol Successor
  13. KYC initiated     — Carol, IN_PROGRESS
  14. ChangeOwners      — Alice removes herself AND adds Carol atomically
                          (initiator may appear in RemoveIdentityIDs)
  15. Owners shown      — [Bob, Carol]
  16. Usability shown   — INBOUND_ONLY (Carol's KYC pending)
  17. KYC completed     — Carol, PASS; RecomputeUsability fires
  18. Usability shown   — FULL (Bob and Carol both have PASS)

Phase 4 — Operations and closure
  19. External credit   — £5,000 client payment, posted by Bob
  20. Balance read      — £55,000
  21. CloseAccount      — Bob initiates closure, ResidualFundsAccountID recorded
  22. Status shown      — CLOSED, active owners → 0
```

## Key rules

**Ownership changes (MULTIPLE only)**
- `InitiatedByOwnerID` must be a current owner at the time of the call.
- `InitiatedByOwnerID` may appear in `RemoveIdentityIDs` (self-removal is allowed).
- `InitiatedByOwnerID` must not appear in `AddIdentityIDs`.
- No identity may appear in both the add and remove lists.
- The result must leave at least one owner; removing the last owner without adding a replacement is rejected.
- `ChangeOwners` is atomic — removes happen before adds within a single transaction.

**KYC gating on MULTIPLE/JOINT accounts**
- `ActivateAccount` calls `RecomputeUsability` rather than forcing FULL_ACCESS directly.
- Usability is the worst-case level across all current owners' KYC states.
- Any subsequent `ChangeOwners` or KYC completion triggers a fresh `RecomputeUsability`.

**Account closure**
- Any current owner may close a MULTIPLE account.
- `ResidualFundsAccountID` records the external account that should receive remaining funds; actual fund movement is the caller's responsibility.
- `CloseAccount` atomically closes all active owner records and the account version.

## Running

```bash
go run ./cmd/multiowner
```

Or as a test (uses in-memory SQLite, no external dependencies):

```bash
go test ./cmd/multiowner -v
```
