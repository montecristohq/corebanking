# Access Control — Store Method Matrix

All database access in the corebanking system goes through `*sqlstore.Store` methods. No service layer touches the database directly. This document lists every table and the `Store` methods that write to or read from it, along with the calling context.

Source files reviewed:

- `store/sqlstore/account.go`
- `store/sqlstore/identity.go`
- `store/sqlstore/bucket.go`
- `store/sqlstore/ledger.go`
- `store/sqlstore/sweep.go`
- `store/sqlstore/fx.go`

---

## Reference Data

### `address`

**Writers**:
- `Store.InsertAddress(ctx, *model.Address)` — called by identity/account onboarding services when a new address is recorded for an identity

**Readers**:
- `Store.GetAddress(ctx, id)` — called by any service needing to resolve an address by ID (e.g. account version resolution, KYC document review)

---

### `identity`

**Writers**:
- `Store.InsertIdentity(ctx, *model.Identity)` — called by the identity onboarding service when a new natural person or legal entity is registered

**Readers**:
- `Store.GetIdentity(ctx, id)` — called by any service that needs to look up an identity anchor record (account service, KYC service)

---

### `identity_version`

**Writers**:
- `Store.InsertIdentityVersion(ctx, *model.IdentityVersion)` — called by the identity management service when creating the first version of an identity or recording an update (e.g. name change)
- `Store.CloseIdentityVersion(ctx, versionID, vtTo, stTo)` — called by the identity management service to close the current version before inserting a new one (bi-temporal close-and-replace pattern)

**Readers**:
- `Store.CurrentIdentityVersion(ctx, identityID)` — called by any service needing the current identity details (account service, KYC service, usability engine)
- `Store.LastIdentityVersion(ctx, identityID)` — called by the identity management service to retrieve the prior chain token before inserting a new version
- `Store.PriorIdentityVersion(ctx, identityID, beforeStFrom)` — called by chain verification tooling to walk the version chain backwards

---

### `identity_risk_version`

**Writers**:
- `Store.InsertIdentityRiskVersion(ctx, *model.IdentityRiskVersion)` — called by the KYC/risk service when a new risk classification is recorded
- `Store.CloseIdentityRiskVersion(ctx, riskVersionID, stTo)` — called by the KYC/risk service to close the current risk version before inserting an updated classification

**Readers**:
- `Store.CurrentIdentityRiskVersion(ctx, identityID)` — called by the usability engine and KYC service to retrieve the current risk tier for an identity

---

### `tax_identifier`

**Writers**:
- No dedicated public `Store` method identified in the reviewed source files. Tax identifiers are expected to be inserted via a method analogous to `InsertAddress` in the identity management service (pattern established in `identity.go`).

**Readers**:
- No dedicated public `Store` method identified in the reviewed source files. Direct queries expected from identity or compliance service code.

---

### `identity_address`

**Writers**:
- `Store.InsertIdentityAddress(ctx, *model.IdentityAddress)` — called by the identity management service when linking an address to an identity
- `Store.CloseIdentityAddress(ctx, linkID, vtTo, stTo)` — called by the identity management service when an address link is terminated (e.g. customer moves)

**Readers**:
- `Store.CurrentPrimaryAddress(ctx, identityID)` — called by the account and KYC services to retrieve the identity's current primary address
- `Store.CurrentAddresses(ctx, identityID)` — called by the identity management service to return all current address links for an identity
- `Store.SecondaryAddressExists(ctx, identityID, addressID)` — called by the identity management service to check for duplicate secondary address links before inserting

---

## KYC Rule Sets

### `kyc_jurisdiction_rule_set`

**Writers**:
- No `Store` method identified in the reviewed source files. Rule sets are expected to be seeded via a separate configuration/migration process.

**Readers**:
- No `Store` method identified in the reviewed source files. The KYC engine reads rule sets directly during evaluation.

---

### `kyc_trigger_rule_set`

**Writers**:
- No `Store` method identified in the reviewed source files. Rule sets are seeded via configuration/migration.

**Readers**:
- No `Store` method identified in the reviewed source files. The KYC trigger engine reads trigger rules during event evaluation.

---

## Account Reference

### `end_of_day_config`

**Writers**:
- No `Store` method identified in the reviewed source files. EoD configurations are expected to be seeded via a configuration/migration process.

**Readers**:
- No `Store` method identified in the reviewed source files. The EoD processing service reads config at cut-off time.

---

### `account`

**Writers**:
- `Store.InsertAccountWithDefaultBucket(ctx, *model.Account, []*model.AccountOwner, *model.AccountVersion, *model.BucketDefinition, *model.BucketVersion, *model.BucketBalance)` — called by the account opening service for full account creation in a single transaction; inserts account, all initial owner records, first version, bucket, bucket version, and initial balance atomically
- `Store.SetDefaultBucket(ctx, accountID, bucketID)` — called by the account opening service after bucket creation to update `default_bucket_id`

**Readers**:
- `Store.GetAccount(ctx, id)` — called by any service needing to retrieve account metadata (ledger service, account management service)
- `Store.AccountsByOwner(ctx, ownerID)` — called by the account management service to list all accounts on which an identity is a current owner (queries `account_owner`, not `account` directly)

---

### `account_owner`

**Writers**:
- `Store.InsertAccountWithDefaultBucket(...)` — inserts all initial owner records as part of account creation
- `Store.InsertAccountOwner(ctx, *model.AccountOwner)` — called by the account management service when adding a new owner to a MULTIPLE account
- `Store.CloseAccountOwner(ctx, ownerRecordID, stTo, removeInitiatedByOwner, removedBy, removeReason)` — called by the account management service when removing an owner (sets `st_to` and writes removal metadata in place)

**Readers**:
- `Store.CurrentAccountOwners(ctx, accountID)` — called by the account management service and KYC usability engine to retrieve all currently active owners; also called by `ChangeOwners` and `CloseAccount` within transactions
- `Store.CurrentAccountOwnersTx(ctx, tx, accountID)` — transactional variant used within `ChangeOwners` and `CloseAccount`

---

### `account_version`

**Writers**:
- `Store.InsertAccount(ctx, *model.Account, *model.AccountVersion)` — inserts the first version as part of account creation
- `Store.InsertAccountWithDefaultBucket(...)` — inserts the first version as part of full account creation
- `Store.InsertAccountVersion(ctx, *model.AccountVersion)` — called by the account management service when recording a status change or attribute update
- `Store.CloseAccountVersion(ctx, versionID, vtTo, stTo)` — called by the account management service to close the current version before inserting a new one

**Readers**:
- `Store.CurrentAccountVersion(ctx, accountID)` — called by any service needing current account attributes (status, product code, address)
- `Store.LastAccountVersion(ctx, accountID)` — called by the account management service to retrieve the prior chain token before inserting a new version

---

### `external_identifier`

**Writers**:
- `Store.InsertExternalIdentifier(ctx, *model.ExternalIdentifier)` — called by the payment rails onboarding service when assigning an IBAN, sort code, or other scheme identifier to an account

**Readers**:
- No dedicated public `Store` read method identified in the reviewed source files. Reads expected from payment routing or account lookup services.

---

### `standing_order`

**Writers**:
- No `Store` method identified in the reviewed source files. Standing orders are expected to be managed by a payment instruction service using methods following the bi-temporal insert pattern.

**Readers**:
- No `Store` method identified in the reviewed source files.

---

### `direct_debit_mandate`

**Writers**:
- No `Store` method identified in the reviewed source files. Mandates are expected to be managed by a direct debit service.

**Readers**:
- No `Store` method identified in the reviewed source files.

---

## Bucket Reference

### `bucket_rule_set`

**Writers**:
- `Store.InsertBucketRuleSet(ctx, *model.BucketRuleSet)` — called by the product configuration service when defining a new rule set for a bucket type

**Readers**:
- `Store.GetBucketRuleSet(ctx, id)` — called by the bucket management service when resolving the rules governing a bucket version

---

### `interest_structure`

**Writers**:
- `Store.InsertInterestStructure(ctx, *model.InterestStructure)` — called by the product configuration service when defining a new interest structure

**Readers**:
- `Store.GetInterestStructure(ctx, id)` — called by the interest accrual service to retrieve the rate structure for a bucket

---

### `fee_schedule`

**Writers**:
- No dedicated public `Store` method identified for `fee_schedule` in the reviewed source files. Expected to follow the same pattern as `InsertInterestStructure`.

**Readers**:
- No dedicated public `Store` read method identified in the reviewed source files.

---

### `overdraft_config`

**Writers**:
- `Store.InsertOverdraftConfig(ctx, *model.OverdraftConfig)` — called by the product configuration service when defining an overdraft facility

**Readers**:
- `Store.GetOverdraftConfig(ctx, id)` — called by the transaction processing service to enforce overdraft limits at posting time

---

### `bucket_definition`

**Writers**:
- `Store.InsertBucket(ctx, *model.BucketDefinition, *model.BucketVersion, *model.BucketBalance)` — called by the bucket management service to create a new bucket, its first version, and its initial balance atomically
- `Store.InsertAccountWithDefaultBucket(...)` — inserts the default bucket definition as part of account creation

**Readers**:
- `Store.GetBucketDefinition(ctx, id)` — called by any service needing bucket metadata (ledger service, sweep service)
- `Store.AccountBuckets(ctx, accountID)` — called by the account management service to list all buckets on an account

---

### `bucket_version`

**Writers**:
- `Store.InsertBucket(...)` — inserts the first version as part of bucket creation
- `Store.InsertAccountWithDefaultBucket(...)` — inserts the first version as part of account creation
- `Store.InsertBucketVersion(ctx, *model.BucketVersion)` — called by the bucket management service when updating bucket attributes (name, status, rule set change)
- `Store.CloseBucketVersion(ctx, versionID, vtTo, stTo)` — called by the bucket management service to close the current version before inserting a new one

**Readers**:
- `Store.CurrentBucketVersion(ctx, bucketID)` — called by any service needing current bucket attributes (transaction validator, sweep engine, interest accrual)
- `Store.LastBucketVersion(ctx, bucketID)` — called by the bucket management service to retrieve the prior chain token before inserting a new version

---

## Operational

### `account_usability_state`

**Writers**:
- `Store.UpsertAccountUsability(ctx, *model.AccountUsabilityState)` — called by the usability/compliance engine when an account's access level changes; atomically closes the previous record and inserts the new state

**Readers**:
- `Store.CurrentAccountUsability(ctx, accountID)` — called by the transaction processing service and API layer to enforce access restrictions before posting transactions

---

### `bucket_balance`

**Writers**:
- `Store.InsertBucket(...)` — inserts the initial zero balance when a bucket is created
- `Store.InsertAccountWithDefaultBucket(...)` — inserts the initial balance as part of account creation
- `Store.UpdateBucketBalance(ctx, tx, *model.BucketBalance)` — called within `PostTransaction` to close the current balance row and insert an updated one atomically; also called by `UpsertAccountUsability` for balance adjustments
- `Store.PostTransaction(...)` — internally calls `UpdateBucketBalance` for each affected bucket within the transaction

**Readers**:
- `Store.CurrentBucketBalance(ctx, bucketID)` — called by the transaction processing service and sweep engine to retrieve the live balance before posting
- `Store.AccountBucketBalances(ctx, accountID)` — called by the account management service and API layer to return all current balances for an account

---

### `daily_balance_snapshot`

**Writers**:
- `Store.InsertDailyBalanceSnapshot(ctx, *model.DailyBalanceSnapshot)` — called by the EoD processing service at cut-off time to record the closing balance and transaction summary for each bucket

**Readers**:
- `Store.SnapshotForDay(ctx, bucketID, day)` — called by the reporting service and the EoD processing service to retrieve the latest snapshot for a bucket on a given business day (returns the most recent row, including corrections)

---

## KYC Operational

### `kyc_trigger_event`

**Writers**:
- No dedicated public `Store` method identified in the reviewed source files. Expected to be inserted by the KYC trigger evaluation engine via an `InsertKYCTriggerEvent` method following the standard insert pattern.

**Readers**:
- No dedicated public `Store` read method identified in the reviewed source files.

---

### `kyc_record`

**Writers**:
- `Store.InsertKYCRecord(ctx, *model.KYCRecord)` — called by the KYC service when opening a new review
- `Store.CompleteKYCRecord(ctx, id, outcome, reason, level, completedAt, nextDue)` — called by the KYC service when recording the final outcome of a review (updates outcome, verification level, and completion timestamp in place)

**Readers**:
- `Store.LatestKYCRecord(ctx, identityID, jurisdictionCode)` — called by the KYC service and usability engine to retrieve the most recent review for an identity in a jurisdiction
- `Store.LatestKYCRecordsByIdentity(ctx, identityID)` — called by the usability engine to retrieve the latest KYC record per jurisdiction for an identity when no address links are present; used as a fallback in `recomputeUsability`
- `Store.KYCRecordExistsForJurisdiction(ctx, identityID, jurisdictionCode)` — called by the identity management service to check whether a KYC record exists before creating a new account or address link

---

### `kyc_check`

**Writers**:
- `Store.InsertKYCCheck(ctx, *model.KYCCheck)` — called by the KYC service when recording the outcome of an individual verification check within a review

**Readers**:
- No dedicated public `Store` read method identified in the reviewed source files. Reads expected from the KYC review management service.

---

### `kyc_document`

**Writers**:
- No dedicated public `Store` method identified in the reviewed source files. Documents are expected to be inserted by a document management service following the standard insert pattern.

**Readers**:
- No dedicated public `Store` read method identified in the reviewed source files.

---

## Ledger

### `transaction_record`

**Writers**:
- `Store.PostTransaction(ctx, *model.Transaction, []*model.LedgerEntry, []*model.BucketBalance)` — called by the ledger service for every financial posting; inserts the transaction record, all ledger entries, and updated balances atomically
- `Store.UpdateTransactionStatus(ctx, txID, status, settledAt)` — called by the settlement service when a transaction's status changes (e.g. PENDING to SETTLED)

**Readers**:
- `Store.GetTransaction(ctx, id)` — called by any service needing to look up a transaction record by ID (reconciliation, payment status, reversal service)

---

### `ledger_entry`

**Writers**:
- `Store.PostTransaction(...)` — inserts all entries for a transaction atomically; also closes and replaces bucket balance records within the same database transaction
- `Store.MarkEntryReversed(ctx, originalID, reversalID)` — called by the reversal service to set `is_reversed=1` and `reversal_entry_id` on the original entry after a reversal entry has been posted

**Readers**:
- `Store.GetLedgerEntry(ctx, id)` — called by any service needing a single entry by ID (reconciliation, chain verification)
- `Store.BucketLedgerEntries(ctx, bucketID, from, to)` — called by the reporting service and statement generation service to retrieve entries for a bucket within a date range
- `Store.LastLedgerEntryForBucket(ctx, tx, bucketID)` — called within a posting transaction to retrieve the prior chain token before inserting a new entry
- `Store.DailyDebitTotal(ctx, tx, bucketID, day)` — called by the transaction validation service within a posting transaction to enforce daily debit limits
- `Store.DayLedgerSummary(ctx, tx, bucketID, businessDay)` — called by the EoD processing service to compute the credit/debit totals for a business day snapshot
- `Store.AssignBusinessDay(ctx, tx, bucketID, businessDay, cutOff)` — called by the EoD processing service to stamp `business_day` on all unassigned entries up to the cut-off time

---

## FX

### `fx_rate_record`

**Writers**:
- `Store.InsertFXRateRecord(ctx, *model.FXRateRecord)` — called by the FX rate ingestion service when a new rate is received from a market data provider

**Readers**:
- `Store.BestFXRate(ctx, base, quote, at)` — called by the FX conversion service to retrieve the most recently created rate record for a currency pair valid at a given point in time

---

### `fx_conversion_request`

**Writers**:
- `Store.InsertFXConversionRequest(ctx, *model.FXConversionRequest)` — called by the FX service when a conversion is initiated (status: `PENDING_RATE_REQUEST`)
- `Store.UpdateFXConversionStatus(ctx, *model.FXConversionRequest)` — called by the FX service at each lifecycle transition: rate presented, quote accepted/rejected, executed, cancelled, or failed

**Readers**:
- `Store.GetFXConversionRequest(ctx, id)` — called by the FX service and payment processing service to retrieve the current state of a conversion request

---

## Sweep

### `sweep_policy`

**Writers**:
- No `Store` method identified in the reviewed source files. Policies are seeded via configuration/migration.

**Readers**:
- No `Store` method identified in the reviewed source files. The sweep engine reads policies during rule evaluation.

---

### `sweep_rule_definition`

**Writers**:
- `Store.InsertSweepRuleDefinition(ctx, *model.SweepRuleDefinition)` — called by the sweep configuration service when a new sweep rule is set up on an account
- `Store.CloseSweepRuleDefinition(ctx, ruleID, vtTo, stTo)` — called by the sweep configuration service when a sweep rule is deactivated or replaced; sets `vt_to`, `st_to`, and `is_active=0`

**Readers**:
- `Store.ActiveSweepRules(ctx, accountID)` — called by the sweep engine to retrieve all currently active and valid sweep rules for an account, ordered by priority, for evaluation at each trigger point

---

### `sweep_execution`

**Writers**:
- `Store.InsertSweepExecution(ctx, *model.SweepExecution)` — called by the sweep engine after each sweep attempt (whether completed, skipped, or failed) to record the immutable audit trail

**Readers**:
- `Store.SweepExecutionsForAccount(ctx, accountID)` — called by the reporting service and account management service to retrieve the chronological sweep history for an account
