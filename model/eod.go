package model

import "time"

// EndOfDayConfig is a bi-temporal reference record defining the EoD cut-off
// time and calendar for an account. Versioned independently so history is
// preserved when the cut-off changes.
type EndOfDayConfig struct {
	ConfigID     ID          `json:"config_id"`
	BiTemporalRecord          // vt/st time axes + audit
	ConfigName   string      `json:"config_name"`               // short identifier (e.g. "UK_STANDARD")
	CutOffTime   string      `json:"cut_off_time"`              // wall-clock cut-off in HH:MM:SS format
	CutOffTZ     string      `json:"cut_off_timezone"`          // IANA timezone name (e.g. "Europe/London")
	CutOffBasis  CutOffBasis `json:"cut_off_basis"`             // whether cut-off is CALENDAR or BUSINESS day based
	CalendarID   string      `json:"business_day_calendar,omitempty"` // business day calendar reference; "" = all days are business days
	Description  string      `json:"description"`               // human-readable description of the EoD configuration
}

// DailyBalanceSnapshot is an immutable operational record of a bucket's
// closing balance for a given business day. Produced by EoD processing.
//
// Snapshots are never modified. If a correction is needed (e.g. a late
// posting is backdated), a new correction snapshot is produced and the
// original is flagged is_corrected = true.
type DailyBalanceSnapshot struct {
	SnapshotID      ID        `json:"snapshot_id"`
	BucketID        ID        `json:"bucket_id"`
	AccountID       ID        `json:"account_id"`
	BusinessDay     time.Time `json:"business_day"`                  // calendar date this snapshot represents (UTC midnight)
	EoDConfigID     ID        `json:"eod_config_id"`                 // FK → EndOfDayConfig that governed this cut-off
	CutOffDatetime  time.Time `json:"cut_off_datetime"`              // exact UTC moment used as the business day boundary
	OpeningBalance  int64     `json:"opening_balance"`               // closing balance from the prior business day (minor units)
	ClosingBalance  int64     `json:"closing_balance"`               // posted balance at cut-off (minor units)
	CreditCount     int       `json:"credit_count"`                  // number of credit entries within the business day
	CreditTotal     int64     `json:"credit_total"`                  // sum of credit entry amounts (minor units)
	DebitCount      int       `json:"debit_count"`                   // number of debit entries within the business day
	DebitTotal      int64     `json:"debit_total"`                   // sum of debit entry amounts (minor units)
	AccruedInterest int64     `json:"accrued_interest"`              // interest accrued as of close; not yet posted to the ledger
	AccruedFee      int64     `json:"accrued_fee"`                   // fees accrued as of close; not yet posted to the ledger
	Currency        string    `json:"currency"`                      // ISO-4217 currency (denormalised from BucketDefinition)
	ProducedAt      time.Time `json:"produced_at"`                   // when this snapshot was generated
	ProducedBy      string    `json:"produced_by"`                   // identifier of the EoD process or operator that produced it
	IsCorrected     bool      `json:"is_corrected"`                  // true if a later correction snapshot supersedes this one
	CorrectionOf    ID        `json:"correction_of,omitempty"`       // FK → original SnapshotID that this corrects
	StFrom          time.Time `json:"st_from"`                       // system time of insert; immutable
}
