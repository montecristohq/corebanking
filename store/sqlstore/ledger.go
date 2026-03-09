package sqlstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"gitlab.com/possumco/dbstore"

	"gitlab.com/possumco/corebanking/model"
)

// PostTransaction inserts a Transaction record and its associated LedgerEntry
// records atomically. Balance records are updated within the same transaction.
// This is the core double-entry bookkeeping operation.
func (s *Store) PostTransaction(ctx context.Context, tx *model.Transaction, entries []*model.LedgerEntry, newBalances []*model.BucketBalance) error {
	return s.WithTx(ctx, func(ctx context.Context, dbTx *sql.Tx) error {
		return postTransactionTx(ctx, dbTx, tx, entries, newBalances, s.Dialect().Rebind)
	})
}

func postTransactionTx(ctx context.Context, tx *sql.Tx, t *model.Transaction, entries []*model.LedgerEntry, newBalances []*model.BucketBalance, rebind func(string) string) error {
	// Insert the transaction record.
	_, err := tx.ExecContext(ctx, rebind(`
		INSERT INTO transaction_record
		  (transaction_id,account_id,instruction_id,origin_type,
		   initiated_by,initiated_at,status,settled_at,st_from)
		VALUES (?,?,?,?,?,?,?,?,?)`),
		t.TransactionID, t.AccountID, dbstore.NullStr(t.InstructionID),
		string(t.OriginType), t.InitiatedBy, dbstore.NewTimestamp(t.InitiatedAt),
		string(t.Status), dbstore.TimestampPtr(t.SettledAt), dbstore.NewTimestamp(t.StFrom),
	)
	if err != nil {
		return fmt.Errorf("insert transaction: %w", err)
	}

	// Insert each ledger entry.
	for _, e := range entries {
		if err := insertLedgerEntry(ctx, tx, e, rebind); err != nil {
			return fmt.Errorf("insert ledger entry: %w", err)
		}
	}

	// Update balances (close old, insert new).
	for _, bal := range newBalances {
		now := dbstore.NewTimestamp(bal.StFrom)
		_, err := tx.ExecContext(ctx, rebind(
			`UPDATE bucket_balance SET st_to=? WHERE bucket_id=? AND st_to IS NULL`),
			now, bal.BucketID)
		if err != nil {
			return fmt.Errorf("close old balance: %w", err)
		}
		if err := insertBucketBalance(ctx, tx, bal, rebind); err != nil {
			return fmt.Errorf("insert new balance: %w", err)
		}
	}
	return nil
}

func insertLedgerEntry(ctx context.Context, tx *sql.Tx, e *model.LedgerEntry, rebind func(string) string) error {
	var businessDay sql.NullString
	if e.BusinessDay != nil {
		businessDay = sql.NullString{String: e.BusinessDay.Format("2006-01-02"), Valid: true}
	}
	_, err := tx.ExecContext(ctx, rebind(`
		INSERT INTO ledger_entry
		  (entry_id,bucket_id,account_id,transaction_id,entry_type,
		   amount_minor,currency,origin_type,principal_id,
		   balance_before,balance_after,value_date,booking_datetime,business_day,
		   narrative,payment_reference,fx_conversion_id,related_entry_id,
		   mandate_id,sweep_execution_id,is_reversed,reversal_entry_id,
		   st_from,chain_token)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`),
		e.EntryID, e.BucketID, e.AccountID, e.TransactionID, string(e.EntryType),
		e.AmountMinor, e.Currency, string(e.OriginType), e.PrincipalID,
		e.BalanceBefore, e.BalanceAfter,
		e.ValueDate.Format("2006-01-02"), dbstore.NewTimestamp(e.BookingDatetime), businessDay,
		e.Narrative, dbstore.NullStr(e.PaymentReference), dbstore.NullStr(e.FXConversionID),
		dbstore.NullStr(e.RelatedEntryID), dbstore.NullStr(e.MandateID), dbstore.NullStr(e.SweepExecutionID),
		boolInt(e.IsReversed), dbstore.NullStr(e.ReversalEntryID),
		dbstore.NewTimestamp(e.StFrom), e.ChainToken,
	)
	return err
}

// GetLedgerEntry retrieves a single ledger entry by ID.
func (s *Store) GetLedgerEntry(ctx context.Context, id string) (*model.LedgerEntry, error) {
	row := s.QueryRow(ctx, `
		SELECT entry_id,bucket_id,account_id,transaction_id,entry_type,
		  amount_minor,currency,origin_type,principal_id,
		  balance_before,balance_after,value_date,booking_datetime,business_day,
		  narrative,payment_reference,fx_conversion_id,related_entry_id,
		  mandate_id,sweep_execution_id,is_reversed,reversal_entry_id,
		  st_from,chain_token
		FROM ledger_entry WHERE entry_id=?`, id)
	return scanLedgerEntry(row)
}

// GetLedgerEntryTx retrieves a single ledger entry within an existing transaction.
func (s *Store) GetLedgerEntryTx(ctx context.Context, tx *sql.Tx, id string) (*model.LedgerEntry, error) {
	row := tx.QueryRowContext(ctx, s.Dialect().Rebind(`
		SELECT entry_id,bucket_id,account_id,transaction_id,entry_type,
		  amount_minor,currency,origin_type,principal_id,
		  balance_before,balance_after,value_date,booking_datetime,business_day,
		  narrative,payment_reference,fx_conversion_id,related_entry_id,
		  mandate_id,sweep_execution_id,is_reversed,reversal_entry_id,
		  st_from,chain_token
		FROM ledger_entry WHERE entry_id=?`), id)
	return scanLedgerEntry(row)
}

// PostTransactionInTx writes a transaction, entries, and balance updates within an existing transaction.
func (s *Store) PostTransactionInTx(ctx context.Context, tx *sql.Tx, t *model.Transaction, entries []*model.LedgerEntry, newBalances []*model.BucketBalance) error {
	return postTransactionTx(ctx, tx, t, entries, newBalances, s.Dialect().Rebind)
}

// MarkEntryReversedInTx marks a ledger entry as reversed within an existing transaction.
func (s *Store) MarkEntryReversedInTx(ctx context.Context, tx *sql.Tx, originalID, reversalID string) error {
	_, err := tx.ExecContext(ctx, s.Dialect().Rebind(
		`UPDATE ledger_entry SET is_reversed=1, reversal_entry_id=? WHERE entry_id=?`),
		reversalID, originalID)
	return err
}

func scanLedgerEntry(row *sql.Row) (*model.LedgerEntry, error) {
	var e model.LedgerEntry
	var valueDate, bookingDT, stFrom string
	var businessDay, payRef, fxConvID, relatedID, mandateID, sweepID, reversalID sql.NullString
	var isReversed int
	if err := row.Scan(
		&e.EntryID, &e.BucketID, &e.AccountID, &e.TransactionID, &e.EntryType,
		&e.AmountMinor, &e.Currency, &e.OriginType, &e.PrincipalID,
		&e.BalanceBefore, &e.BalanceAfter,
		&valueDate, &bookingDT, &businessDay,
		&e.Narrative, &payRef, &fxConvID, &relatedID,
		&mandateID, &sweepID, &isReversed, &reversalID,
		&stFrom, &e.ChainToken,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("ledger_entry %w", errNotFound)
		}
		return nil, err
	}
	e.ValueDate, _ = time.Parse("2006-01-02", valueDate)
	e.BookingDatetime, _ = dbstore.ParseTimestamp(bookingDT)
	e.StFrom, _ = dbstore.ParseTimestamp(stFrom)
	e.IsReversed = isReversed != 0
	e.PaymentReference = payRef.String
	e.FXConversionID = fxConvID.String
	e.RelatedEntryID = relatedID.String
	e.MandateID = mandateID.String
	e.SweepExecutionID = sweepID.String
	e.ReversalEntryID = reversalID.String
	if businessDay.Valid {
		t, _ := time.Parse("2006-01-02", businessDay.String)
		e.BusinessDay = &t
	}
	return &e, nil
}

// BucketLedgerEntries returns ledger entries for a bucket ordered by booking_datetime.
func (s *Store) BucketLedgerEntries(ctx context.Context, bucketID string, from, to time.Time) ([]*model.LedgerEntry, error) {
	rows, err := s.Query(ctx, `
		SELECT entry_id,bucket_id,account_id,transaction_id,entry_type,
		  amount_minor,currency,origin_type,principal_id,
		  balance_before,balance_after,value_date,booking_datetime,business_day,
		  narrative,payment_reference,fx_conversion_id,related_entry_id,
		  mandate_id,sweep_execution_id,is_reversed,reversal_entry_id,
		  st_from,chain_token
		FROM ledger_entry
		WHERE bucket_id=? AND booking_datetime>=? AND booking_datetime<=?
		ORDER BY booking_datetime`, bucketID, dbstore.NewTimestamp(from), dbstore.NewTimestamp(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []*model.LedgerEntry
	for rows.Next() {
		var e model.LedgerEntry
		var valueDate, bookingDT, stFrom string
		var businessDay, payRef, fxConvID, relatedID, mandateID, sweepID, reversalID sql.NullString
		var isReversed int
		if err := rows.Scan(
			&e.EntryID, &e.BucketID, &e.AccountID, &e.TransactionID, &e.EntryType,
			&e.AmountMinor, &e.Currency, &e.OriginType, &e.PrincipalID,
			&e.BalanceBefore, &e.BalanceAfter,
			&valueDate, &bookingDT, &businessDay,
			&e.Narrative, &payRef, &fxConvID, &relatedID,
			&mandateID, &sweepID, &isReversed, &reversalID,
			&stFrom, &e.ChainToken,
		); err != nil {
			return nil, err
		}
		e.ValueDate, _ = time.Parse("2006-01-02", valueDate)
		e.BookingDatetime, _ = dbstore.ParseTimestamp(bookingDT)
		e.StFrom, _ = dbstore.ParseTimestamp(stFrom)
		e.IsReversed = isReversed != 0
		e.PaymentReference = payRef.String
		e.FXConversionID = fxConvID.String
		e.RelatedEntryID = relatedID.String
		e.MandateID = mandateID.String
		e.SweepExecutionID = sweepID.String
		e.ReversalEntryID = reversalID.String
		if businessDay.Valid {
			t, _ := time.Parse("2006-01-02", businessDay.String)
			e.BusinessDay = &t
		}
		entries = append(entries, &e)
	}
	return entries, rows.Err()
}

// LastLedgerEntryForBucket retrieves the most recent ledger entry for chain linking.
func (s *Store) LastLedgerEntryForBucket(ctx context.Context, tx *sql.Tx, bucketID string) (*model.LedgerEntry, error) {
	row := tx.QueryRowContext(ctx, s.Dialect().Rebind(`
		SELECT entry_id,bucket_id,account_id,transaction_id,entry_type,
		  amount_minor,currency,origin_type,principal_id,
		  balance_before,balance_after,value_date,booking_datetime,business_day,
		  narrative,payment_reference,fx_conversion_id,related_entry_id,
		  mandate_id,sweep_execution_id,is_reversed,reversal_entry_id,
		  st_from,chain_token
		FROM ledger_entry
		WHERE bucket_id=?
		ORDER BY booking_datetime DESC, st_from DESC LIMIT 1`), bucketID)
	return scanLedgerEntry(row)
}

// UpdateTransactionStatus updates the status of a transaction record.
func (s *Store) UpdateTransactionStatus(ctx context.Context, txID string, status model.TransactionStatus, settledAt *time.Time) error {
	return s.WithTx(ctx, func(ctx context.Context, dbTx *sql.Tx) error {
		_, err := dbTx.ExecContext(ctx, s.Dialect().Rebind(
			`UPDATE transaction_record SET status=?, settled_at=? WHERE transaction_id=?`),
			string(status), dbstore.TimestampPtr(settledAt), txID)
		return err
	})
}

// GetTransaction retrieves a transaction record.
func (s *Store) GetTransaction(ctx context.Context, id string) (*model.Transaction, error) {
	row := s.QueryRow(ctx, `
		SELECT transaction_id,account_id,instruction_id,origin_type,
		  initiated_by,initiated_at,status,settled_at,st_from
		FROM transaction_record WHERE transaction_id=?`, id)
	var t model.Transaction
	var instrID, settledAt sql.NullString
	var initiatedAt, stFrom string
	if err := row.Scan(
		&t.TransactionID, &t.AccountID, &instrID, &t.OriginType,
		&t.InitiatedBy, &initiatedAt, &t.Status, &settledAt, &stFrom,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("transaction %w", errNotFound)
		}
		return nil, err
	}
	t.InstructionID = instrID.String
	t.InitiatedAt, _ = dbstore.ParseTimestamp(initiatedAt)
	t.StFrom, _ = dbstore.ParseTimestamp(stFrom)
	t.SettledAt = dbstore.NullableTimestamp(settledAt)
	return &t, nil
}

// DailyDebitTotal returns the sum of debit amounts posted for a bucket on the
// given calendar day (UTC). Used for daily limit enforcement.
func (s *Store) DailyDebitTotal(ctx context.Context, tx *sql.Tx, bucketID string, day time.Time) (int64, error) {
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	var total sql.NullInt64
	row := tx.QueryRowContext(ctx, s.Dialect().Rebind(`
		SELECT SUM(amount_minor) FROM ledger_entry
		WHERE bucket_id=? AND entry_type='DEBIT'
		  AND booking_datetime>=? AND booking_datetime<?
		  AND is_reversed=0`),
		bucketID, dbstore.NewTimestamp(from), dbstore.NewTimestamp(to))
	if err := row.Scan(&total); err != nil {
		return 0, err
	}
	return total.Int64, nil
}

// AssignBusinessDay sets the business_day on all unassigned ledger entries for
// a bucket up to and including the cut-off datetime.
func (s *Store) AssignBusinessDay(ctx context.Context, tx *sql.Tx, bucketID, businessDay string, cutOff time.Time) error {
	_, err := tx.ExecContext(ctx, s.Dialect().Rebind(`
		UPDATE ledger_entry
		SET business_day=?
		WHERE bucket_id=? AND business_day IS NULL AND booking_datetime<=?`),
		businessDay, bucketID, dbstore.NewTimestamp(cutOff))
	return err
}

// DayLedgerSummary returns aggregated credit and debit totals for a bucket on a business day.
func (s *Store) DayLedgerSummary(ctx context.Context, tx *sql.Tx, bucketID, businessDay string) (creditCount int, creditTotal int64, debitCount int, debitTotal int64, err error) {
	row := tx.QueryRowContext(ctx, s.Dialect().Rebind(`
		SELECT
		  COALESCE(SUM(CASE WHEN entry_type='CREDIT' THEN 1 ELSE 0 END),0),
		  COALESCE(SUM(CASE WHEN entry_type='CREDIT' THEN amount_minor ELSE 0 END),0),
		  COALESCE(SUM(CASE WHEN entry_type='DEBIT'  THEN 1 ELSE 0 END),0),
		  COALESCE(SUM(CASE WHEN entry_type='DEBIT'  THEN amount_minor ELSE 0 END),0)
		FROM ledger_entry
		WHERE bucket_id=? AND business_day=? AND is_reversed=0`),
		bucketID, businessDay)
	err = row.Scan(&creditCount, &creditTotal, &debitCount, &debitTotal)
	return
}

// MarkEntryReversed marks a ledger entry as reversed by the given reversal entry.
func (s *Store) MarkEntryReversed(ctx context.Context, originalID, reversalID string) error {
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, s.Dialect().Rebind(
			`UPDATE ledger_entry SET is_reversed=1, reversal_entry_id=? WHERE entry_id=?`),
			reversalID, originalID)
		return err
	})
}
