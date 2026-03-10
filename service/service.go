// Package service implements the business logic of the Multi-Bucket Account
// core banking system. Each service is stateless (safe for concurrent use) and
// delegates all persistence to the store layer.
//
// Timeouts: every public method accepts a context.Context. Callers should set
// deadlines on the context. Within long-running loops, service methods additionally
// use timer.After from gitlab.com/possumco/timer to enforce operation-level
// timeouts and ensure that partial work is not committed on abort.
package service

import (
	"context"
	"time"

	"gitlab.com/possumco/corebanking/chain"
	"gitlab.com/possumco/corebanking/model"
	"gitlab.com/possumco/corebanking/store/sqlstore"
)

const (
	// DefaultTxTimeout is the maximum time allowed for a single transactional
	// operation (e.g. posting a transaction, processing EoD for one account).
	DefaultTxTimeout = 10 * time.Second

	// DefaultEoDTimeout is the maximum time allowed for a full EoD processing
	// run for a single account.
	DefaultEoDTimeout = 30 * time.Second
)

// IdentityService is the interface for managing identity reference data.
type IdentityService interface {
	// Create creates a new identity with its first version and initial risk
	// classification. The genesis chain token is sealed with an empty prior.
	Create(ctx context.Context, req CreateIdentityRequest) (*CreateIdentityResult, error)

	// UpdateLegalName records a legal name change, closing the current version
	// and inserting a new chained version.
	UpdateLegalName(ctx context.Context, req UpdateLegalNameRequest) (*model.IdentityVersion, error)

	// AddAddress adds a new secondary address to an identity and records the
	// jurisdiction link. Primary addresses must be set via PromotePrimaryAddress.
	AddAddress(ctx context.Context, req AddAddressRequest) (*model.Address, *model.IdentityAddress, error)

	// PromotePrimaryAddress promotes a secondary address to primary, validating
	// that a KYC record exists for the address's jurisdiction.
	PromotePrimaryAddress(ctx context.Context, req PromotePrimaryAddressRequest) error

	// GetIdentity returns the immutable core identity record.
	GetIdentity(ctx context.Context, id model.ID) (*model.Identity, error)

	// CurrentVersion returns the current bi-temporal identity version
	// (vt_to IS NULL AND st_to IS NULL).
	CurrentVersion(ctx context.Context, id model.ID) (*model.IdentityVersion, error)

	// CurrentRisk returns the current AML risk classification version.
	CurrentRisk(ctx context.Context, id model.ID) (*model.IdentityRiskVersion, error)

	// VerifyChain verifies the ECDSA chain token on an identity version,
	// fetching the prior token automatically. Returns true if valid.
	VerifyChain(ctx context.Context, version *model.IdentityVersion) (bool, error)
}

// AccountService is the interface for managing account reference data.
type AccountService interface {
	// Open opens a new account with a Default Bucket in PENDING status.
	// The account, bucket, and initial usability state are created atomically.
	Open(ctx context.Context, req OpenAccountRequest) (*OpenAccountResult, error)

	// ActivateAccount transitions a PENDING account to ACTIVE.
	// For SOLE accounts, usability is forced to FULL_ACCESS.
	// For JOINT/MULTIPLE accounts, usability is derived from KYC state of all owners.
	ActivateAccount(ctx context.Context, accountID, principalID, correlationID model.ID) error

	// SetSweepOptimise enables or disables cost-optimised EoD sweep ordering
	// for the account, creating a new account version.
	SetSweepOptimise(ctx context.Context, accountID model.ID, enabled bool, principalID, correlationID model.ID) error

	// CreateStandingOrder registers a new scheduled outbound payment instruction
	// against the account.
	CreateStandingOrder(ctx context.Context, req CreateStandingOrderRequest) (*model.StandingOrder, error)

	// GetAccount returns the immutable account core record.
	GetAccount(ctx context.Context, id model.ID) (*model.Account, error)

	// CurrentVersion returns the current bi-temporal account version
	// (vt_to IS NULL AND st_to IS NULL).
	CurrentVersion(ctx context.Context, id model.ID) (*model.AccountVersion, error)

	// CurrentUsability returns the current derived usability state for an account.
	CurrentUsability(ctx context.Context, accountID model.ID) (*model.AccountUsabilityState, error)

	// CloseAccount permanently closes an account. ResidualFundsAccountID must
	// be specified to record where remaining funds should be sent.
	// InitiatedByOwnerID must be a current owner of the account.
	CloseAccount(ctx context.Context, req CloseAccountRequest) error

	// ChangeOwners atomically adds and/or removes owners on a MULTIPLE account.
	// At least one of AddIdentityIDs or RemoveIdentityIDs must be non-empty.
	ChangeOwners(ctx context.Context, req ChangeOwnersRequest) error

	// CurrentOwners returns the current active owners of an account.
	CurrentOwners(ctx context.Context, accountID model.ID) ([]*model.AccountOwner, error)
}

// BucketService is the interface for managing bucket lifecycle.
type BucketService interface {
	// CreateBucket creates a new non-default bucket on an active account,
	// validating trait compatibility and the per-account bucket limit.
	CreateBucket(ctx context.Context, req CreateBucketRequest) (*model.BucketDefinition, *model.BucketVersion, error)

	// CloseBucket closes a non-default bucket. Any residual balance is swept to
	// the specified target bucket (or the Default Bucket if none is given).
	CloseBucket(ctx context.Context, req CloseBucketRequest) error

	// GetBalance returns the current balance record for a bucket (st_to IS NULL).
	GetBalance(ctx context.Context, bucketID model.ID) (*model.BucketBalance, error)

	// GetDefinition returns the immutable bucket definition (currency, account,
	// is_default flag).
	GetDefinition(ctx context.Context, bucketID model.ID) (*model.BucketDefinition, error)

	// CurrentVersion returns the current bi-temporal bucket version.
	CurrentVersion(ctx context.Context, bucketID model.ID) (*model.BucketVersion, error)

	// ListBuckets returns all bucket definitions for an account, including the
	// Default Bucket.
	ListBuckets(ctx context.Context, accountID model.ID) ([]*model.BucketDefinition, error)
}

// LedgerService is the interface for double-entry bookkeeping operations.
type LedgerService interface {
	// PostTransfer posts a same-currency inter-bucket double-entry transfer,
	// enforcing all applicable BucketRuleSet constraints on the source bucket.
	PostTransfer(ctx context.Context, req PostTransferRequest) (*PostTransferResult, error)

	// PostFXTransfer posts a cross-currency double-entry transfer. The debit is
	// in the source currency and the credit in the target currency; both balance
	// updates are atomic. Used exclusively by FXService.ExecuteConversion.
	PostFXTransfer(ctx context.Context, req PostFXTransferRequest) (*PostFXTransferResult, error)

	// PostExternalCredit records an inbound payment from outside the system,
	// crediting the specified bucket and updating its balance atomically.
	PostExternalCredit(ctx context.Context, req PostExternalCreditRequest) (*PostExternalCreditResult, error)

	// ReverseEntry posts an offsetting entry to cancel a previously posted
	// ledger entry and marks the original as reversed.
	ReverseEntry(ctx context.Context, originalEntryID, principalID, correlationID model.ID, reason string) (*model.LedgerEntry, error)

	// GetBalance returns the current bucket balance record (st_to IS NULL).
	GetBalance(ctx context.Context, bucketID model.ID) (*model.BucketBalance, error)

	// GetEntry returns a single ledger entry by ID.
	GetEntry(ctx context.Context, entryID model.ID) (*model.LedgerEntry, error)

	// ListEntries returns all ledger entries for a bucket in the given booking
	// datetime range, ordered chronologically.
	ListEntries(ctx context.Context, bucketID model.ID, from, to time.Time) ([]*model.LedgerEntry, error)
}

// KYCService is the interface for managing KYC review lifecycle.
type KYCService interface {
	// InitiateReview creates a new KYC review record in IN_PROGRESS state and
	// emits a KYC_REVIEW_REQUIRED event.
	InitiateReview(ctx context.Context, req InitiateKYCReviewRequest) (*model.KYCRecord, error)

	// CompleteReview records the final outcome of a KYC review. If
	// RecomputeUsability is set, the account's usability state is re-derived.
	CompleteReview(ctx context.Context, req CompleteKYCReviewRequest) error

	// RecordCheck inserts an immutable individual check record within an
	// in-progress KYC review.
	RecordCheck(ctx context.Context, req RecordKYCCheckRequest) (*model.KYCCheck, error)

	// LatestRecord returns the most recent KYC record for an identity and
	// jurisdiction pair, regardless of outcome.
	LatestRecord(ctx context.Context, identityID, jurisdictionCode string) (*model.KYCRecord, error)

	// CurrentStatus computes the aggregate KYC status across all active
	// jurisdictions for an identity and returns the worst-case usability level.
	CurrentStatus(ctx context.Context, identityID model.ID) (*model.IdentityKYCStatus, error)

	// RecomputeUsability re-derives the account's usability level from the KYC
	// status of all its current owners (worst-case across owners and jurisdictions).
	RecomputeUsability(ctx context.Context, accountID, principalID model.ID) error
}

// FXService is the interface for managing FX rate publication and conversions.
type FXService interface {
	// PublishRate records a new FX rate for a currency pair with a validity
	// window. Validates that base ≠ quote and ValidFrom < ValidTo.
	PublishRate(ctx context.Context, req PublishRateRequest) (*model.FXRateRecord, error)

	// GetRate returns the best available rate for a currency pair at the given
	// instant (latest valid_from ≤ at, valid_to > at).
	GetRate(ctx context.Context, base, quote string, at time.Time) (*model.FXRateRecord, error)

	// CreateConversion creates a pending FX conversion request in
	// PENDING_RATE_REQUEST status without yet posting any ledger entries.
	CreateConversion(ctx context.Context, req CreateConversionRequest) (*model.FXConversionRequest, error)

	// ExecuteConversion looks up the current rate, computes source and target
	// amounts, posts the cross-currency ledger entries, and marks the request
	// EXECUTED. The call is idempotent for already-EXECUTED conversions.
	ExecuteConversion(ctx context.Context, req ExecuteConversionRequest) (*model.FXConversionRequest, error)

	// GetConversion returns an FX conversion request by ID.
	GetConversion(ctx context.Context, requestID model.ID) (*model.FXConversionRequest, error)
}

// SweepService is the interface for managing sweep rule definitions and executions.
type SweepService interface {
	// CreateSweepRule creates a new bi-temporal sweep rule definition. EXPLICIT
	// rules specify source, target, amount, and schedule directly.
	CreateSweepRule(ctx context.Context, req CreateSweepRuleRequest) (*model.SweepRuleDefinition, error)

	// ListActiveRules returns all currently active sweep rules for an account,
	// ordered by priority ascending (lowest number = highest priority).
	ListActiveRules(ctx context.Context, accountID model.ID) ([]*model.SweepRuleDefinition, error)

	// ExecuteSweep executes a single sweep rule: calculates the amount, applies
	// min/max limits, and posts the transfer (same-currency via LedgerService;
	// cross-currency via FXService). Always records a SweepExecution.
	ExecuteSweep(ctx context.Context, req ExecuteSweepRequest) (*model.SweepExecution, error)

	// ListExecutions returns the sweep execution history for an account,
	// ordered by executed_at DESC.
	ListExecutions(ctx context.Context, accountID model.ID) ([]*model.SweepExecution, error)
}

// EoDService is the interface for end-of-day processing.
type EoDService interface {
	// RunEoD processes End-of-Day for a single account: assigns business_day to
	// ledger entries, produces DailyBalanceSnapshots, accrues interest, and
	// executes EOD-triggered sweep rules. Per-bucket errors are non-fatal.
	RunEoD(ctx context.Context, req RunEoDRequest) (*RunEoDResult, error)

	// GetSnapshot returns the latest snapshot for a bucket on a given business
	// day. If a correction snapshot exists, that is returned instead of the
	// original.
	GetSnapshot(ctx context.Context, bucketID model.ID, businessDay time.Time) (*model.DailyBalanceSnapshot, error)
}

// Options configures the service layer.
type Options struct {
	// TxTimeout is the timeout for individual database transactions.
	TxTimeout time.Duration

	// EoDTimeout is the timeout for EoD processing of a single account.
	EoDTimeout time.Duration

	// MaxBucketsPerAccount is the maximum number of buckets an account may hold.
	MaxBucketsPerAccount int

	// EventSink, if set, receives domain events emitted by service operations.
	// Calls to EventSink are made synchronously within the operation; implement
	// an asynchronous sink (e.g. channel-buffered) to avoid blocking.
	EventSink func(event any)

	// IdentityService, if non-nil, replaces the default identityService
	// implementation. Pass via WithIdentityService.
	IdentityService IdentityService
	// AccountService, if non-nil, replaces the default accountService
	// implementation. Pass via WithAccountService.
	AccountService AccountService
	// BucketService, if non-nil, replaces the default bucketService
	// implementation. Pass via WithBucketService.
	BucketService BucketService
	// LedgerService, if non-nil, replaces the default ledgerService
	// implementation. Pass via WithLedgerService.
	LedgerService LedgerService
	// KYCService, if non-nil, replaces the default kycService implementation.
	// Pass via WithKYCService.
	KYCService KYCService
	// FXService, if non-nil, replaces the default fxService implementation.
	// Pass via WithFXService.
	FXService FXService
	// SweepService, if non-nil, replaces the default sweepService
	// implementation. Pass via WithSweepService.
	SweepService SweepService
	// EoDService, if non-nil, replaces the default eodService implementation.
	// Pass via WithEoDService.
	EoDService EoDService
}

func defaultOptions() Options {
	return Options{
		TxTimeout:            DefaultTxTimeout,
		EoDTimeout:           DefaultEoDTimeout,
		MaxBucketsPerAccount: 20,
	}
}

// WithIdentityService returns an option that replaces the default IdentityService.
func WithIdentityService(svc IdentityService) func(*Options) {
	return func(o *Options) { o.IdentityService = svc }
}

// WithAccountService returns an option that replaces the default AccountService.
func WithAccountService(svc AccountService) func(*Options) {
	return func(o *Options) { o.AccountService = svc }
}

// WithBucketService returns an option that replaces the default BucketService.
func WithBucketService(svc BucketService) func(*Options) {
	return func(o *Options) { o.BucketService = svc }
}

// WithLedgerService returns an option that replaces the default LedgerService.
func WithLedgerService(svc LedgerService) func(*Options) {
	return func(o *Options) { o.LedgerService = svc }
}

// WithKYCService returns an option that replaces the default KYCService.
func WithKYCService(svc KYCService) func(*Options) {
	return func(o *Options) { o.KYCService = svc }
}

// WithFXService returns an option that replaces the default FXService.
func WithFXService(svc FXService) func(*Options) {
	return func(o *Options) { o.FXService = svc }
}

// WithSweepService returns an option that replaces the default SweepService.
func WithSweepService(svc SweepService) func(*Options) {
	return func(o *Options) { o.SweepService = svc }
}

// WithEoDService returns an option that replaces the default EoDService.
func WithEoDService(svc EoDService) func(*Options) {
	return func(o *Options) { o.EoDService = svc }
}

// Services holds all domain services and shared infrastructure.
// Obtain one via New.
type Services struct {
	opts  Options
	store *sqlstore.Store
	chain *chain.Manager

	// Identity is the active implementation of IdentityService.
	Identity IdentityService
	// Account is the active implementation of AccountService.
	Account AccountService
	// Bucket is the active implementation of BucketService.
	Bucket BucketService
	// Ledger is the active implementation of LedgerService.
	Ledger LedgerService
	// KYC is the active implementation of KYCService.
	KYC KYCService
	// FX is the active implementation of FXService.
	FX FXService
	// Sweep is the active implementation of SweepService.
	Sweep SweepService
	// EoD is the active implementation of EoDService.
	EoD EoDService
}

// New assembles all services from the given store and chain manager.
// The chain manager's key pair is used to sign version hash chains for
// IdentityVersion, AccountVersion, BucketVersion, and LedgerEntry records.
func New(store *sqlstore.Store, chainMgr *chain.Manager, optFns ...func(*Options)) *Services {
	opts := defaultOptions()
	for _, fn := range optFns {
		fn(&opts)
	}
	svc := &Services{opts: opts, store: store, chain: chainMgr}

	if opts.IdentityService != nil {
		svc.Identity = opts.IdentityService
	} else {
		svc.Identity = &identityService{svc: svc}
	}
	if opts.AccountService != nil {
		svc.Account = opts.AccountService
	} else {
		svc.Account = &accountService{svc: svc}
	}
	if opts.BucketService != nil {
		svc.Bucket = opts.BucketService
	} else {
		svc.Bucket = &bucketService{svc: svc}
	}
	if opts.LedgerService != nil {
		svc.Ledger = opts.LedgerService
	} else {
		svc.Ledger = &ledgerService{svc: svc}
	}
	if opts.KYCService != nil {
		svc.KYC = opts.KYCService
	} else {
		svc.KYC = &kycService{svc: svc}
	}
	if opts.FXService != nil {
		svc.FX = opts.FXService
	} else {
		svc.FX = &fxService{svc: svc}
	}
	if opts.SweepService != nil {
		svc.Sweep = opts.SweepService
	} else {
		svc.Sweep = &sweepService{svc: svc}
	}
	if opts.EoDService != nil {
		svc.EoD = opts.EoDService
	} else {
		svc.EoD = &eodService{svc: svc}
	}

	return svc
}

// emit dispatches a domain event if an EventSink is configured.
func (s *Services) emit(event any) {
	if s.opts.EventSink != nil {
		s.opts.EventSink(event)
	}
}

// txTimeout returns the effective transaction timeout for an operation.
// If ctx already has a deadline within the configured TxTimeout, that
// deadline is honoured; otherwise the configured TxTimeout applies.
func (s *Services) txTimeout(ctx context.Context) time.Duration {
	if dl, ok := ctx.Deadline(); ok {
		remaining := time.Until(dl)
		if remaining < s.opts.TxTimeout {
			return remaining
		}
	}
	return s.opts.TxTimeout
}

