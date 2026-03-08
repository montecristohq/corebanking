package model

import "time"

// EndOfDayConfig is a bi-temporal reference record defining the EoD cut-off
// time and calendar for an account. Versioned independently so history is
// preserved when the cut-off changes.
type EndOfDayConfig struct {
	ConfigID    ID          `json:"config_id"`
	BiTemporalRecord         // vt/st time axes + audit
	ConfigName  string      `json:"config_name"`   // e.g. "UK_STANDARD"
	CutOffTime  string      `json:"cut_off_time"`  // HH:MM:SS wall-clock time
	CutOffTZ    string      `json:"cut_off_timezone"` // IANA TZ e.g. "Europe/London"
	CutOffBasis CutOffBasis `json:"cut_off_basis"`
	CalendarID  string      `json:"business_day_calendar,omitempty"`
	Description string      `json:"description"`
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
	BusinessDay     time.Time `json:"business_day"`
	EoDConfigID     ID        `json:"eod_config_id"`
	CutOffDatetime  time.Time `json:"cut_off_datetime"` // exact UTC moment
	OpeningBalance  int64     `json:"opening_balance"`  // = prior day's closing_balance
	ClosingBalance  int64     `json:"closing_balance"`
	CreditCount     int       `json:"credit_count"`
	CreditTotal     int64     `json:"credit_total"`
	DebitCount      int       `json:"debit_count"`
	DebitTotal      int64     `json:"debit_total"`
	AccruedInterest int64     `json:"accrued_interest"` // not yet posted
	AccruedFee      int64     `json:"accrued_fee"`
	Currency        string    `json:"currency"`
	ProducedAt      time.Time `json:"produced_at"`
	ProducedBy      string    `json:"produced_by"`
	IsCorrected     bool      `json:"is_corrected"`
	CorrectionOf    ID        `json:"correction_of,omitempty"` // original snapshot_id
	StFrom          time.Time `json:"st_from"`
}
