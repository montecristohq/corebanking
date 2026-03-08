// Package corebanking provides the top-level API for the Multi-Bucket Account
// core banking system. It assembles all domain services into a single Bank
// object that is safe for concurrent use by multiple goroutines.
//
// # Architecture
//
// The system is organised into four layers:
//
//   - model: pure domain types (no database dependencies)
//   - chain: ECDSA-signed chained hashes for tamper-evident version records
//   - store/sqlstore: database persistence (SQLite or PostgreSQL)
//   - service: business logic, orchestrating store + chain operations
//
// # Bi-temporal data
//
// Every mutable reference entity (Identity, Account, Bucket) is stored with
// two time axes: valid time (when the fact was true in the real world) and
// system time (when the system recorded it). This enables point-in-time queries
// such as "what did we think the customer's name was last Tuesday?".
//
// # Double-entry bookkeeping
//
// Every balance-affecting operation posts a symmetric debit/credit pair.
// All ledger entries are immutable; corrections are separate reversal entries.
// Chain hash tokens link each entry in a per-bucket chain, making
// any tampering detectable.
//
// # Usage
//
//	bank, err := corebanking.Open(":memory:")
//	if err != nil { ... }
//	defer bank.Close()
//
//	result, err := bank.Identity.Create(ctx, service.CreateIdentityRequest{...})
package corebanking

import (
	"io"

	"gitlab.com/possumco/corebanking/chain"
	"gitlab.com/possumco/corebanking/service"
	"gitlab.com/possumco/corebanking/store/sqlstore"
)

// Bank is the top-level handle for the core banking system. It holds all
// domain services and the shared infrastructure (store, chain manager).
// All services are safe for concurrent use.
type Bank struct {
	store *sqlstore.Store
	svc   *service.Services

	// Domain services — use these to perform business operations.
	Identity *service.IdentityService
	Account  *service.AccountService
	Bucket   *service.BucketService
	Ledger   *service.LedgerService
	KYC      *service.KYCService
	FX       *service.FXService
	Sweep    *service.SweepService
	EoD      *service.EoDService
}

// Open opens (or creates) a SQLite-backed bank at the given data source name.
// For an in-memory database use ":memory:". A fresh ECDSA key pair is
// generated for chain-hash signing; the key is not persisted — if you need
// to verify historical chain tokens across restarts, supply the key via
// OpenWithKey.
func Open(dsn string, optFns ...func(*service.Options)) (*Bank, error) {
	mgr, err := chain.NewManager("corebanking")
	if err != nil {
		return nil, err
	}
	return openWithChain(dsn, mgr, optFns...)
}

// OpenWithKey opens a bank and uses the provided chain.Manager (and its key
// pair) for signing. Use this when you need chain token verification to survive
// process restarts.
func OpenWithKey(dsn string, mgr *chain.Manager, optFns ...func(*service.Options)) (*Bank, error) {
	return openWithChain(dsn, mgr, optFns...)
}

func openWithChain(dsn string, mgr *chain.Manager, optFns ...func(*service.Options)) (*Bank, error) {
	st, err := sqlstore.Open(dsn)
	if err != nil {
		return nil, err
	}
	svc := service.New(st, mgr, optFns...)
	return &Bank{
		store:    st,
		svc:      svc,
		Identity: svc.Identity,
		Account:  svc.Account,
		Bucket:   svc.Bucket,
		Ledger:   svc.Ledger,
		KYC:      svc.KYC,
		FX:       svc.FX,
		Sweep:    svc.Sweep,
		EoD:      svc.EoD,
	}, nil
}

// Close releases the underlying database connection.
func (b *Bank) Close() error {
	return b.store.Close()
}

// WithEventSink returns an Options function that sets the event sink.
// The sink is called synchronously for every domain event; use a buffered
// channel or non-blocking handler to avoid stalling service operations.
func WithEventSink(sink func(event any)) func(*service.Options) {
	return func(o *service.Options) {
		o.EventSink = sink
	}
}

// WithMaxBuckets returns an Options function setting the per-account bucket limit.
func WithMaxBuckets(n int) func(*service.Options) {
	return func(o *service.Options) {
		o.MaxBucketsPerAccount = n
	}
}

// ensure io is used for the Closer pattern
var _ io.Closer = (*Bank)(nil)
