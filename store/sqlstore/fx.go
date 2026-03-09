package sqlstore

import (
	"context"
	"database/sql"
	"fmt"

	"gitlab.com/possumco/dbstore"

	"gitlab.com/possumco/corebanking/model"
)

// InsertFXRateRecord inserts an immutable FX rate record.
func (s *Store) InsertFXRateRecord(ctx context.Context, r *model.FXRateRecord) error {
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, s.Dialect().Rebind(`
			INSERT INTO fx_rate_record
			  (rate_id,base_currency,quote_currency,mid_rate,buy_rate,sell_rate,
			   spread_bps,source,source_reference,valid_from,valid_to,created_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`),
			r.RateID, r.BaseCurrency, r.QuoteCurrency,
			r.MidRate, r.BuyRate, r.SellRate, r.SpreadBps,
			string(r.Source), dbstore.NullStr(r.SourceReference),
			dbstore.NewTimestamp(r.ValidFrom), dbstore.NewTimestamp(r.ValidTo), dbstore.NewTimestamp(r.CreatedAt),
		)
		return err
	})
}

// BestFXRate returns the most recently created rate record for a currency pair
// valid at the given timestamp.
func (s *Store) BestFXRate(ctx context.Context, base, quote string, at model.ID) (*model.FXRateRecord, error) {
	row := s.QueryRow(ctx, `
		SELECT rate_id,base_currency,quote_currency,mid_rate,buy_rate,sell_rate,
		  spread_bps,source,source_reference,valid_from,valid_to,created_at
		FROM fx_rate_record
		WHERE base_currency=? AND quote_currency=? AND valid_from<=? AND valid_to>=?
		ORDER BY created_at DESC LIMIT 1`,
		base, quote, at, at)
	return scanFXRate(row)
}

func scanFXRate(row *sql.Row) (*model.FXRateRecord, error) {
	var r model.FXRateRecord
	var srcRef sql.NullString
	var validFrom, validTo, createdAt string
	if err := row.Scan(
		&r.RateID, &r.BaseCurrency, &r.QuoteCurrency,
		&r.MidRate, &r.BuyRate, &r.SellRate, &r.SpreadBps,
		&r.Source, &srcRef, &validFrom, &validTo, &createdAt,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("fx_rate_record %w", errNotFound)
		}
		return nil, err
	}
	r.ValidFrom, _ = dbstore.ParseTimestamp(validFrom)
	r.ValidTo, _ = dbstore.ParseTimestamp(validTo)
	r.CreatedAt, _ = dbstore.ParseTimestamp(createdAt)
	r.SourceReference = srcRef.String
	return &r, nil
}

// InsertFXConversionRequest inserts a new FX conversion request.
func (s *Store) InsertFXConversionRequest(ctx context.Context, req *model.FXConversionRequest) error {
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return insertFXConversionRequest(ctx, tx, req, s.Dialect().Rebind)
	})
}

func insertFXConversionRequest(ctx context.Context, tx *sql.Tx, req *model.FXConversionRequest, rebind func(string) string) error {
	var quotedMid, quotedSpread, appliedRate sql.NullFloat64
	if req.QuotedMidRate != nil {
		quotedMid = sql.NullFloat64{Float64: *req.QuotedMidRate, Valid: true}
	}
	if req.QuotedSpreadBps != nil {
		quotedSpread = sql.NullFloat64{Float64: *req.QuotedSpreadBps, Valid: true}
	}
	if req.AppliedRate != nil {
		appliedRate = sql.NullFloat64{Float64: *req.AppliedRate, Valid: true}
	}
	_, err := tx.ExecContext(ctx, rebind(`
		INSERT INTO fx_conversion_request
		  (request_id,account_id,triggering_instruction,instruction_type,
		   source_bucket_id,target_bucket_id,source_currency,target_currency,
		   fixed_side,fixed_amount_minor,fx_process,status,
		   rate_record_id,quoted_mid_rate,quoted_spread_bps,applied_rate,
		   rate_valid_from,rate_valid_to,
		   source_amount_minor,target_amount_minor,fee_amount_minor,fee_currency,
		   quote_presented_at,quote_accepted_at,quote_rejected_at,quote_expired_at,
		   executed_at,provider_reference,debit_entry_id,credit_entry_id,fee_entry_id,
		   st_from)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`),
		req.RequestID, req.AccountID, req.TriggeringInstruction, string(req.InstructionType),
		req.SourceBucketID, req.TargetBucketID,
		req.SourceCurrency, req.TargetCurrency,
		string(req.FixedSide), req.FixedAmountMinor, string(req.FXProcess), string(req.Status),
		dbstore.NullStr(req.RateRecordID), quotedMid, quotedSpread, appliedRate,
		dbstore.TimestampPtr(req.RateValidFrom), dbstore.TimestampPtr(req.RateValidTo),
		dbstore.NullInt(req.SourceAmountMinor), dbstore.NullInt(req.TargetAmountMinor),
		dbstore.NullInt(req.FeeAmountMinor), dbstore.NullStr(req.FeeCurrency),
		dbstore.TimestampPtr(req.QuotePresentedAt), dbstore.TimestampPtr(req.QuoteAcceptedAt),
		dbstore.TimestampPtr(req.QuoteRejectedAt), dbstore.TimestampPtr(req.QuoteExpiredAt),
		dbstore.TimestampPtr(req.ExecutedAt), dbstore.NullStr(req.ProviderReference),
		dbstore.NullStr(req.DebitEntryID), dbstore.NullStr(req.CreditEntryID), dbstore.NullStr(req.FeeEntryID),
		dbstore.NewTimestamp(req.StFrom),
	)
	return err
}

// UpdateFXConversionStatus updates the status and execution fields of an FX request.
func (s *Store) UpdateFXConversionStatus(ctx context.Context, req *model.FXConversionRequest) error {
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, s.Dialect().Rebind(`
			UPDATE fx_conversion_request SET
			  status=?,applied_rate=?,source_amount_minor=?,target_amount_minor=?,
			  fee_amount_minor=?,debit_entry_id=?,credit_entry_id=?,fee_entry_id=?,
			  executed_at=?,quote_accepted_at=?,quote_rejected_at=?
			WHERE request_id=?`),
			string(req.Status),
			nullFloat64(req.AppliedRate),
			dbstore.NullInt(req.SourceAmountMinor), dbstore.NullInt(req.TargetAmountMinor),
			dbstore.NullInt(req.FeeAmountMinor),
			dbstore.NullStr(req.DebitEntryID), dbstore.NullStr(req.CreditEntryID), dbstore.NullStr(req.FeeEntryID),
			dbstore.TimestampPtr(req.ExecutedAt), dbstore.TimestampPtr(req.QuoteAcceptedAt), dbstore.TimestampPtr(req.QuoteRejectedAt),
			req.RequestID,
		)
		return err
	})
}

// GetFXConversionRequest retrieves an FX conversion request by ID.
func (s *Store) GetFXConversionRequest(ctx context.Context, id string) (*model.FXConversionRequest, error) {
	row := s.QueryRow(ctx, `
		SELECT request_id,account_id,triggering_instruction,instruction_type,
		  source_bucket_id,target_bucket_id,source_currency,target_currency,
		  fixed_side,fixed_amount_minor,fx_process,status,
		  rate_record_id,quoted_mid_rate,quoted_spread_bps,applied_rate,
		  rate_valid_from,rate_valid_to,
		  source_amount_minor,target_amount_minor,fee_amount_minor,fee_currency,
		  executed_at,provider_reference,debit_entry_id,credit_entry_id,fee_entry_id,
		  st_from
		FROM fx_conversion_request WHERE request_id=?`, id)
	return scanFXConversionRequest(row)
}

func scanFXConversionRequest(row *sql.Row) (*model.FXConversionRequest, error) {
	var req model.FXConversionRequest
	var rateRecordID, feeCurrency, provRef, debitID, creditID, feeID sql.NullString
	var quotedMid, quotedSpread, appliedRate sql.NullFloat64
	var rateFrom, rateTo, executedAt sql.NullString
	var srcAmt, tgtAmt, feeAmt sql.NullInt64
	var stFrom string
	if err := row.Scan(
		&req.RequestID, &req.AccountID, &req.TriggeringInstruction, &req.InstructionType,
		&req.SourceBucketID, &req.TargetBucketID,
		&req.SourceCurrency, &req.TargetCurrency,
		&req.FixedSide, &req.FixedAmountMinor, &req.FXProcess, &req.Status,
		&rateRecordID, &quotedMid, &quotedSpread, &appliedRate,
		&rateFrom, &rateTo,
		&srcAmt, &tgtAmt, &feeAmt, &feeCurrency,
		&executedAt, &provRef, &debitID, &creditID, &feeID,
		&stFrom,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("fx_conversion_request %w", errNotFound)
		}
		return nil, err
	}
	req.StFrom, _ = dbstore.ParseTimestamp(stFrom)
	req.RateRecordID = rateRecordID.String
	req.FeeCurrency = feeCurrency.String
	req.ProviderReference = provRef.String
	req.DebitEntryID = debitID.String
	req.CreditEntryID = creditID.String
	req.FeeEntryID = feeID.String
	req.RateValidFrom = dbstore.NullableTimestamp(rateFrom)
	req.RateValidTo = dbstore.NullableTimestamp(rateTo)
	req.ExecutedAt = dbstore.NullableTimestamp(executedAt)
	if quotedMid.Valid {
		req.QuotedMidRate = &quotedMid.Float64
	}
	if quotedSpread.Valid {
		req.QuotedSpreadBps = &quotedSpread.Float64
	}
	if appliedRate.Valid {
		req.AppliedRate = &appliedRate.Float64
	}
	req.SourceAmountMinor = nullInt64Ptr(srcAmt)
	req.TargetAmountMinor = nullInt64Ptr(tgtAmt)
	req.FeeAmountMinor = nullInt64Ptr(feeAmt)
	return &req, nil
}

func nullFloat64(p *float64) sql.NullFloat64 {
	if p == nil {
		return sql.NullFloat64{}
	}
	return sql.NullFloat64{Float64: *p, Valid: true}
}
