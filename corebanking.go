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
//	b, err := corebanking.Open(corebanking.SQLiteStore(":memory:"))
//	if err != nil { ... }
//	defer b.Close()
//
//	result, err := b.Identity().Create(ctx, service.CreateIdentityRequest{...})
package corebanking

import (
	"io"

	"gitlab.com/possumco/corebanking/chain"
	"gitlab.com/possumco/corebanking/service"
	"gitlab.com/possumco/corebanking/store/sqlstore"
)

// Bank is the top-level interface for the core banking system. It exposes all
// domain services and is safe for concurrent use by multiple goroutines.
type Bank interface {
	// Identity returns the IdentityService for managing customer identity
	// records, legal name changes, addresses, and risk classifications.
	Identity() service.IdentityService

	// Account returns the AccountService for managing account lifecycle:
	// opening, status transitions, standing orders, and usability state.
	Account() service.AccountService

	// Bucket returns the BucketService for managing sub-account buckets:
	// creation, configuration versioning, and closure with residual sweeps.
	Bucket() service.BucketService

	// Ledger returns the LedgerService for double-entry bookkeeping: posting
	// transfers, external credits, FX transfers, and entry reversals.
	Ledger() service.LedgerService

	// KYC returns the KYCService for managing Know Your Customer review
	// lifecycle, individual check recording, and account usability derivation.
	KYC() service.KYCService

	// FX returns the FXService for publishing exchange rates, creating FX
	// conversion requests, and executing cross-currency transfers.
	FX() service.FXService

	// Sweep returns the SweepService for defining and executing automated
	// fund-movement rules between buckets.
	Sweep() service.SweepService

	// EoD returns the EoDService for End-of-Day processing: producing balance
	// snapshots and executing EOD-triggered sweep rules.
	EoD() service.EoDService

	// Close releases the underlying database connection and all associated
	// resources. Calling any service method after Close has undefined behaviour.
	Close() error
}

// bank is the concrete implementation of Bank.
type bank struct {
	store *sqlstore.Store
	svc   *service.Services
}

func (b *bank) Identity() service.IdentityService { return b.svc.Identity }
func (b *bank) Account() service.AccountService   { return b.svc.Account }
func (b *bank) Bucket() service.BucketService     { return b.svc.Bucket }
func (b *bank) Ledger() service.LedgerService     { return b.svc.Ledger }
func (b *bank) KYC() service.KYCService           { return b.svc.KYC }
func (b *bank) FX() service.FXService             { return b.svc.FX }
func (b *bank) Sweep() service.SweepService       { return b.svc.Sweep }
func (b *bank) EoD() service.EoDService           { return b.svc.EoD }

// Close releases the underlying database connection.
func (b *bank) Close() error { return b.store.Close() }

// SQLiteStore returns a StoreFactory that opens a SQLite database at dsn.
// Use ":memory:" for an ephemeral in-memory database (schema is applied
// automatically). File-backed databases must have the schema pre-applied.
func SQLiteStore(dsn string) func() (*sqlstore.Store, error) {
	return func() (*sqlstore.Store, error) {
		return sqlstore.Open(dsn)
	}
}

// Open opens a bank using the provided store factory. A fresh ECDSA key pair
// is generated for chain-hash signing; the key is not persisted — if you need
// to verify historical chain tokens across restarts, supply the key via
// OpenWithKey.
//
// Example (SQLite in-memory):
//
//	b, err := corebanking.Open(corebanking.SQLiteStore(":memory:"))
func Open(storeFactory func() (*sqlstore.Store, error), optFns ...func(*service.Options)) (Bank, error) {
	mgr, err := chain.NewManager("corebanking")
	if err != nil {
		return nil, err
	}
	return openWithChain(storeFactory, mgr, optFns...)
}

// OpenWithKey opens a bank using the provided store factory and chain.Manager.
// Use this when you need chain token verification to survive process restarts.
func OpenWithKey(storeFactory func() (*sqlstore.Store, error), mgr *chain.Manager, optFns ...func(*service.Options)) (Bank, error) {
	return openWithChain(storeFactory, mgr, optFns...)
}

func openWithChain(storeFactory func() (*sqlstore.Store, error), mgr *chain.Manager, optFns ...func(*service.Options)) (Bank, error) {
	st, err := storeFactory()
	if err != nil {
		return nil, err
	}
	svc := service.New(st, mgr, optFns...)
	return &bank{store: st, svc: svc}, nil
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
var _ io.Closer = (*bank)(nil)
