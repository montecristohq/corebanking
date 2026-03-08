package corebanking

import "errors"

// Sentinel errors corresponding to the domain error codes defined in spec §31.
// Callers should test with errors.Is; service methods wrap these with context
// using fmt.Errorf("…: %w", errX).
var (
	// ErrNotFound is returned when a requested record does not exist in the store.
	ErrNotFound = errors.New("NOT_FOUND")

	// ErrInsufficientFunds is returned when a debit would exceed the bucket's
	// available balance (current_balance − reserved_amount).
	ErrInsufficientFunds = errors.New("INSUFFICIENT_FUNDS")

	// ErrInsufficientFundsSavings is returned when a debit on a SAVINGS bucket
	// would breach the rule-set minimum balance.
	ErrInsufficientFundsSavings = errors.New("INSUFFICIENT_FUNDS_SAVINGS")

	// ErrBucketFixedTermActive is returned when a debit is attempted on a
	// FIXED_TERM bucket before the maturity date and no partial-withdrawal
	// config is present.
	ErrBucketFixedTermActive = errors.New("BUCKET_FIXED_TERM_ACTIVE")

	// ErrPartialWithdrawalLimit is returned when a partial withdrawal from a
	// FIXED_TERM bucket exceeds the configured per-event or per-term limit.
	ErrPartialWithdrawalLimit = errors.New("PARTIAL_WITHDRAWAL_LIMIT_EXCEEDED")

	// ErrInvestmentWindowClosed is returned when a credit is attempted on an
	// INVESTMENT_WINDOW bucket outside the defined deposit window.
	ErrInvestmentWindowClosed = errors.New("INVESTMENT_WINDOW_CLOSED")

	// ErrWithdrawalNoticeRequired is returned when a debit is attempted on a
	// NOTICE_PERIOD bucket without a lodged withdrawal notice.
	ErrWithdrawalNoticeRequired = errors.New("WITHDRAWAL_NOTICE_REQUIRED")

	// ErrDailyLimitExceeded is returned when a debit would cause the bucket's
	// daily debit total to exceed the rule-set daily_debit_limit.
	ErrDailyLimitExceeded = errors.New("DAILY_LIMIT_EXCEEDED")

	// ErrMonthlyLimitExceeded is returned when a debit would cause the bucket's
	// monthly debit total to exceed the rule-set monthly_debit_limit.
	ErrMonthlyLimitExceeded = errors.New("MONTHLY_LIMIT_EXCEEDED")

	// ErrOriginNotPermitted is returned when the debit's OriginType is not in
	// the bucket's allowed_debit_origins list.
	ErrOriginNotPermitted = errors.New("ORIGIN_NOT_PERMITTED")

	// ErrAuthRequired is returned when an operation requires owner authentication
	// that has not been provided.
	ErrAuthRequired = errors.New("AUTH_REQUIRED")

	// ErrAuthorisationDenied is returned when the caller is not the account
	// owner and the operation is restricted to owners only.
	ErrAuthorisationDenied = errors.New("AUTHORISATION_DENIED_OWNER_ONLY")

	// ErrIncompatibleBucketTraits is returned when the requested combination of
	// BucketTypeTraits is not permitted (e.g. SAVINGS + OVERDRAFT_ELIGIBLE).
	ErrIncompatibleBucketTraits = errors.New("INCOMPATIBLE_BUCKET_TRAITS")

	// ErrDefaultBucketChangeNotPermitted is returned when an operation attempts
	// to close or individually modify the Default Bucket.
	ErrDefaultBucketChangeNotPermitted = errors.New("DEFAULT_BUCKET_CHANGE_NOT_PERMITTED")

	// ErrDefaultBucketCurrencyImmutable is returned when an operation attempts
	// to change the currency of the Default Bucket.
	ErrDefaultBucketCurrencyImmutable = errors.New("DEFAULT_BUCKET_CURRENCY_IMMUTABLE")

	// ErrFXQuoteExpired is returned when an FX conversion is executed after the
	// quoted rate's validity window has elapsed.
	ErrFXQuoteExpired = errors.New("FX_QUOTE_EXPIRED")

	// ErrFXRateUnavailable is returned when no valid FX rate exists for the
	// requested currency pair at the requested time.
	ErrFXRateUnavailable = errors.New("FX_RATE_UNAVAILABLE")

	// ErrAccountNotActive is returned when an operation requires the account to
	// be in ACTIVE status but it is not (e.g. PENDING, SUSPENDED, CLOSED).
	ErrAccountNotActive = errors.New("ACCOUNT_NOT_ACTIVE")

	// ErrBucketNotActive is returned when an operation targets a bucket that is
	// not in ACTIVE status (e.g. PENDING_CLOSURE, CLOSED, FROZEN).
	ErrBucketNotActive = errors.New("BUCKET_NOT_ACTIVE")

	// ErrKYCIdentityJurisdictionFailed is returned when the identity has not
	// passed KYC for its primary jurisdiction.
	ErrKYCIdentityJurisdictionFailed = errors.New("KYC_IDENTITY_JURISDICTION_FAILED")

	// ErrKYCAccountJurisdictionFailed is returned when the account's jurisdiction
	// KYC check has not passed.
	ErrKYCAccountJurisdictionFailed = errors.New("KYC_ACCOUNT_JURISDICTION_FAILED")

	// ErrKYCImmediatePending is returned when a KYC review with IMMEDIATE urgency
	// is already in progress and must be resolved before proceeding.
	ErrKYCImmediatePending = errors.New("KYC_REVIEW_IMMEDIATE_PENDING")

	// ErrIdentitySanctioned is returned when the identity appears on a sanctions
	// list and the operation is therefore blocked.
	ErrIdentitySanctioned = errors.New("IDENTITY_SANCTIONED")

	// ErrUsabilityInsufficient is returned when the account's current usability
	// level does not permit the requested operation.
	ErrUsabilityInsufficient = errors.New("ACCOUNT_USABILITY_INSUFFICIENT")

	// ErrPrimaryPromotionRequiresKYC is returned when an address cannot be
	// promoted to primary because no KYC record exists for its jurisdiction,
	// or the address is not currently a verified secondary address.
	ErrPrimaryPromotionRequiresKYC = errors.New("PRIMARY_PROMOTION_REQUIRES_PRIOR_KYC")

	// ErrClosureDestinationRequired is returned when closing an account that
	// still has funds but no external destination account has been provided.
	ErrClosureDestinationRequired = errors.New("CLOSURE_EXTERNAL_DESTINATION_REQUIRED")

	// ErrPendingTransactionsExist is returned when an account-level operation
	// (e.g. closure) cannot proceed because unsettled transactions are outstanding.
	ErrPendingTransactionsExist = errors.New("PENDING_TRANSACTIONS_EXIST")

	// ErrSweepBelowMinimum is returned when the calculated sweep amount is less
	// than the rule's min_single_sweep_minor threshold.
	ErrSweepBelowMinimum = errors.New("SWEEP_BELOW_MINIMUM")

	// ErrMaxBucketsReached is returned when an account has reached the configured
	// MaxBucketsPerAccount limit and a new bucket cannot be created.
	ErrMaxBucketsReached = errors.New("MAX_BUCKETS_REACHED")

	// ErrBalanceNotZeroOnClose is returned when a bucket closure is attempted
	// but the balance is non-zero and no sweep destination has been specified.
	ErrBalanceNotZeroOnClose = errors.New("BALANCE_NOT_ZERO_ON_CLOSE")

	// ErrOperationTimeout is returned when a service operation exceeds its
	// configured TxTimeout or EoDTimeout budget.
	ErrOperationTimeout = errors.New("OPERATION_TIMEOUT")

	// ErrChainVerificationFailed is returned when the ECDSA chain token on a
	// version or ledger entry record fails signature verification, indicating
	// possible tampering.
	ErrChainVerificationFailed = errors.New("CHAIN_VERIFICATION_FAILED")

	// ErrDuplicateRecord is returned when an insert would violate a unique
	// constraint (e.g. duplicate KYC record for the same identity and jurisdiction).
	ErrDuplicateRecord = errors.New("DUPLICATE_RECORD")
)
