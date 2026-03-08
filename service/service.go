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
}

func defaultOptions() Options {
	return Options{
		TxTimeout:            DefaultTxTimeout,
		EoDTimeout:           DefaultEoDTimeout,
		MaxBucketsPerAccount: 20,
	}
}

// Services holds all domain services and shared infrastructure.
// Obtain one via New.
type Services struct {
	opts    Options
	store   *sqlstore.Store
	chain   *chain.Manager
	Identity *IdentityService
	Account  *AccountService
	Bucket   *BucketService
	Ledger   *LedgerService
	KYC      *KYCService
	FX       *FXService
	Sweep    *SweepService
	EoD      *EoDService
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
	svc.Identity = &IdentityService{svc: svc}
	svc.Account = &AccountService{svc: svc}
	svc.Bucket = &BucketService{svc: svc}
	svc.Ledger = &LedgerService{svc: svc}
	svc.KYC = &KYCService{svc: svc}
	svc.FX = &FXService{svc: svc}
	svc.Sweep = &SweepService{svc: svc}
	svc.EoD = &EoDService{svc: svc}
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
