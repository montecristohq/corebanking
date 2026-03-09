package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"gitlab.com/possumco/corebanking/model"
)

// ─── BucketRuleSet ────────────────────────────────────────────────────────────

// InsertBucketRuleSet inserts an immutable rule set record.
func (s *Store) InsertBucketRuleSet(ctx context.Context, rs *model.BucketRuleSet) error {
	return s.withTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return insertBucketRuleSet(ctx, tx, rs, s.rebind)
	})
}

func insertBucketRuleSet(ctx context.Context, tx *sql.Tx, rs *model.BucketRuleSet, rebind func(string) string) error {
	debitOrigins, _ := json.Marshal(rs.AllowedDebitOrigins)
	creditOrigins, _ := json.Marshal(rs.AllowedCreditOrigins)
	partialJSON, _ := json.Marshal(rs.PartialWithdrawalConfig)
	_, err := tx.ExecContext(ctx, rebind(`
		INSERT INTO bucket_rule_set
		  (rule_set_id,created_at,created_by,description,
		   min_balance,max_balance,min_transaction_debit,max_transaction_debit,
		   min_transaction_credit,max_transaction_credit,
		   daily_debit_limit,monthly_debit_limit,daily_credit_limit,monthly_credit_limit,
		   allowed_debit_origins_json,allowed_credit_origins_json,
		   withdrawal_notice_days,maturity_date,partial_withdrawal_json,
		   investment_window_open,investment_window_close,
		   escrow_purpose,escrow_release_condition,
		   requires_owner_auth,cooling_off_hours)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`),
		rs.RuleSetID, ts(rs.CreatedAt), rs.CreatedBy, rs.Description,
		nullInt(rs.MinBalance), nullInt(rs.MaxBalance),
		nullInt(rs.MinTransactionDebit), nullInt(rs.MaxTransactionDebit),
		nullInt(rs.MinTransactionCredit), nullInt(rs.MaxTransactionCredit),
		nullInt(rs.DailyDebitLimit), nullInt(rs.MonthlyDebitLimit),
		nullInt(rs.DailyCreditLimit), nullInt(rs.MonthlyCreditLimit),
		string(debitOrigins), string(creditOrigins),
		nullIntPtr(rs.WithdrawalNoticeDays),
		optTime(rs.MaturityDate), nullableJSON(rs.PartialWithdrawalConfig, partialJSON),
		optTime(rs.InvestmentWindowOpen), optTime(rs.InvestmentWindowClose),
		nullStr(rs.EscrowPurpose), nullStr(rs.EscrowReleaseCondition),
		boolInt(rs.RequiresOwnerAuth), nullIntPtr(rs.CoolingOffHours),
	)
	return err
}

// GetBucketRuleSet retrieves a rule set by ID.
func (s *Store) GetBucketRuleSet(ctx context.Context, id string) (*model.BucketRuleSet, error) {
	row := s.queryRow(ctx, `
		SELECT rule_set_id,created_at,created_by,description,
		  min_balance,max_balance,min_transaction_debit,max_transaction_debit,
		  min_transaction_credit,max_transaction_credit,
		  daily_debit_limit,monthly_debit_limit,daily_credit_limit,monthly_credit_limit,
		  allowed_debit_origins_json,allowed_credit_origins_json,
		  withdrawal_notice_days,maturity_date,partial_withdrawal_json,
		  investment_window_open,investment_window_close,
		  escrow_purpose,escrow_release_condition,
		  requires_owner_auth,cooling_off_hours
		FROM bucket_rule_set WHERE rule_set_id=?`, id)
	return scanBucketRuleSet(row)
}

func scanBucketRuleSet(row *sql.Row) (*model.BucketRuleSet, error) {
	var rs model.BucketRuleSet
	var createdAt string
	var minBal, maxBal, minDebit, maxDebit, minCredit, maxCredit sql.NullInt64
	var dailyDebit, monthlyDebit, dailyCredit, monthlyCredit sql.NullInt64
	var debitOrigJSON, creditOrigJSON string
	var noticeDays, coolingOff sql.NullInt64
	var maturityDate, partialJSON, windowOpen, windowClose sql.NullString
	var escrowPurpose, escrowCond sql.NullString
	var requiresOwnerAuth int

	if err := row.Scan(
		&rs.RuleSetID, &createdAt, &rs.CreatedBy, &rs.Description,
		&minBal, &maxBal, &minDebit, &maxDebit, &minCredit, &maxCredit,
		&dailyDebit, &monthlyDebit, &dailyCredit, &monthlyCredit,
		&debitOrigJSON, &creditOrigJSON,
		&noticeDays, &maturityDate, &partialJSON,
		&windowOpen, &windowClose,
		&escrowPurpose, &escrowCond,
		&requiresOwnerAuth, &coolingOff,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("bucket_rule_set %w", errNotFound)
		}
		return nil, err
	}
	rs.CreatedAt, _ = pt(createdAt)
	rs.MinBalance = nullInt64Ptr(minBal)
	rs.MaxBalance = nullInt64Ptr(maxBal)
	rs.MinTransactionDebit = nullInt64Ptr(minDebit)
	rs.MaxTransactionDebit = nullInt64Ptr(maxDebit)
	rs.MinTransactionCredit = nullInt64Ptr(minCredit)
	rs.MaxTransactionCredit = nullInt64Ptr(maxCredit)
	rs.DailyDebitLimit = nullInt64Ptr(dailyDebit)
	rs.MonthlyDebitLimit = nullInt64Ptr(monthlyDebit)
	rs.DailyCreditLimit = nullInt64Ptr(dailyCredit)
	rs.MonthlyCreditLimit = nullInt64Ptr(monthlyCredit)
	rs.RequiresOwnerAuth = requiresOwnerAuth != 0

	_ = json.Unmarshal([]byte(debitOrigJSON), &rs.AllowedDebitOrigins)
	_ = json.Unmarshal([]byte(creditOrigJSON), &rs.AllowedCreditOrigins)

	if noticeDays.Valid {
		n := int(noticeDays.Int64)
		rs.WithdrawalNoticeDays = &n
	}
	if coolingOff.Valid {
		n := int(coolingOff.Int64)
		rs.CoolingOffHours = &n
	}
	if maturityDate.Valid {
		t, _ := pt(maturityDate.String)
		rs.MaturityDate = &t
	}
	if partialJSON.Valid && partialJSON.String != "null" {
		var cfg model.PartialWithdrawalConfig
		_ = json.Unmarshal([]byte(partialJSON.String), &cfg)
		rs.PartialWithdrawalConfig = &cfg
	}
	if windowOpen.Valid {
		t, _ := pt(windowOpen.String)
		rs.InvestmentWindowOpen = &t
	}
	if windowClose.Valid {
		t, _ := pt(windowClose.String)
		rs.InvestmentWindowClose = &t
	}
	rs.EscrowPurpose = escrowPurpose.String
	rs.EscrowReleaseCondition = escrowCond.String
	return &rs, nil
}

// ─── BucketDefinition ─────────────────────────────────────────────────────────

// InsertBucket inserts a bucket definition and its first version atomically.
func (s *Store) InsertBucket(ctx context.Context, def *model.BucketDefinition, ver *model.BucketVersion, bal *model.BucketBalance) error {
	return s.withTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := insertBucketDef(ctx, tx, def, s.rebind); err != nil {
			return err
		}
		if err := insertBucketVersion(ctx, tx, ver, s.rebind); err != nil {
			return err
		}
		return insertBucketBalance(ctx, tx, bal, s.rebind)
	})
}

func insertBucketDef(ctx context.Context, tx *sql.Tx, def *model.BucketDefinition, rebind func(string) string) error {
	_, err := tx.ExecContext(ctx, rebind(`
		INSERT INTO bucket_definition
		  (bucket_id,account_id,currency,is_default,opened_at,created_at,created_by)
		VALUES (?,?,?,?,?,?,?)`),
		def.BucketID, def.AccountID, def.Currency, boolInt(def.IsDefault),
		ts(def.OpenedAt), ts(def.CreatedAt), def.CreatedBy,
	)
	return err
}

func insertBucketVersion(ctx context.Context, tx *sql.Tx, v *model.BucketVersion, rebind func(string) string) error {
	traits, _ := json.Marshal(v.TypeTraits)
	_, err := tx.ExecContext(ctx, rebind(`
		INSERT INTO bucket_version
		  (version_id,bucket_id,vt_from,vt_to,st_from,st_to,
		   recorded_by,record_reason,bucket_name,bucket_status,
		   type_traits_json,rule_set_id,interest_structure_id,
		   fee_schedule_id,overdraft_config_id,display_order,chain_token)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`),
		v.VersionID, v.BucketID,
		ts(v.VtFrom), tsPtr(v.VtTo), ts(v.StFrom), tsPtr(v.StTo),
		v.RecordedBy, v.RecordReason,
		v.BucketName, string(v.BucketStatus),
		string(traits), v.RuleSetID,
		nullStr(v.InterestStructureID), nullStr(v.FeeScheduleID),
		nullStr(v.OverdraftConfigID), v.DisplayOrder, v.ChainToken,
	)
	return err
}

func insertBucketBalance(ctx context.Context, tx *sql.Tx, b *model.BucketBalance, rebind func(string) string) error {
	_, err := tx.ExecContext(ctx, rebind(`
		INSERT INTO bucket_balance
		  (balance_id,bucket_id,account_id,st_from,st_to,
		   current_balance,available_balance,reserved_amount,
		   accrued_interest,accrued_fees,currency)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`),
		b.BalanceID, b.BucketID, b.AccountID,
		ts(b.StFrom), tsPtr(b.StTo),
		b.CurrentBalance, b.AvailableBalance, b.ReservedAmount,
		b.AccruedInterest, b.AccruedFees, b.Currency,
	)
	return err
}

// GetBucketDefinition retrieves a bucket definition by ID.
func (s *Store) GetBucketDefinition(ctx context.Context, id string) (*model.BucketDefinition, error) {
	row := s.queryRow(ctx, `
		SELECT bucket_id,account_id,currency,is_default,opened_at,created_at,created_by
		FROM bucket_definition WHERE bucket_id=?`, id)
	var def model.BucketDefinition
	var isDefault int
	var openedAt, createdAt string
	if err := row.Scan(&def.BucketID, &def.AccountID, &def.Currency, &isDefault,
		&openedAt, &createdAt, &def.CreatedBy); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("bucket_definition %w", errNotFound)
		}
		return nil, err
	}
	def.IsDefault = isDefault != 0
	def.OpenedAt, _ = pt(openedAt)
	def.CreatedAt, _ = pt(createdAt)
	return &def, nil
}

// AccountBuckets returns all bucket definitions for an account.
func (s *Store) AccountBuckets(ctx context.Context, accountID string) ([]*model.BucketDefinition, error) {
	rows, err := s.query(ctx, `
		SELECT bucket_id,account_id,currency,is_default,opened_at,created_at,created_by
		FROM bucket_definition WHERE account_id=?`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var defs []*model.BucketDefinition
	for rows.Next() {
		var def model.BucketDefinition
		var isDefault int
		var openedAt, createdAt string
		if err := rows.Scan(&def.BucketID, &def.AccountID, &def.Currency, &isDefault,
			&openedAt, &createdAt, &def.CreatedBy); err != nil {
			return nil, err
		}
		def.IsDefault = isDefault != 0
		def.OpenedAt, _ = pt(openedAt)
		def.CreatedAt, _ = pt(createdAt)
		defs = append(defs, &def)
	}
	return defs, rows.Err()
}

// CurrentBucketVersion returns the current bi-temporal bucket version.
func (s *Store) CurrentBucketVersion(ctx context.Context, bucketID string) (*model.BucketVersion, error) {
	row := s.queryRow(ctx, `
		SELECT version_id,bucket_id,vt_from,vt_to,st_from,st_to,
		  recorded_by,record_reason,bucket_name,bucket_status,
		  type_traits_json,rule_set_id,interest_structure_id,
		  fee_schedule_id,overdraft_config_id,display_order,chain_token
		FROM bucket_version
		WHERE bucket_id=? AND vt_to IS NULL AND st_to IS NULL
		ORDER BY st_from DESC LIMIT 1`, bucketID)
	return scanBucketVersion(row)
}

// LastBucketVersion returns the most recent bucket version (for prior chain token).
func (s *Store) LastBucketVersion(ctx context.Context, bucketID string) (*model.BucketVersion, error) {
	row := s.queryRow(ctx, `
		SELECT version_id,bucket_id,vt_from,vt_to,st_from,st_to,
		  recorded_by,record_reason,bucket_name,bucket_status,
		  type_traits_json,rule_set_id,interest_structure_id,
		  fee_schedule_id,overdraft_config_id,display_order,chain_token
		FROM bucket_version
		WHERE bucket_id=?
		ORDER BY st_from DESC LIMIT 1`, bucketID)
	return scanBucketVersion(row)
}

func scanBucketVersion(row *sql.Row) (*model.BucketVersion, error) {
	var v model.BucketVersion
	var vtTo, stTo, interestID, feeID, overdraftID sql.NullString
	var vtFrom, stFrom, traitsJSON string
	if err := row.Scan(
		&v.VersionID, &v.BucketID,
		&vtFrom, &vtTo, &stFrom, &stTo,
		&v.RecordedBy, &v.RecordReason,
		&v.BucketName, &v.BucketStatus,
		&traitsJSON, &v.RuleSetID,
		&interestID, &feeID, &overdraftID,
		&v.DisplayOrder, &v.ChainToken,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("bucket_version %w", errNotFound)
		}
		return nil, err
	}
	v.VtFrom, _ = pt(vtFrom)
	v.StFrom, _ = pt(stFrom)
	v.VtTo = nullableTS(vtTo)
	v.StTo = nullableTS(stTo)
	v.InterestStructureID = interestID.String
	v.FeeScheduleID = feeID.String
	v.OverdraftConfigID = overdraftID.String
	_ = json.Unmarshal([]byte(traitsJSON), &v.TypeTraits)
	return &v, nil
}

// InsertBucketVersion inserts a new bucket version.
func (s *Store) InsertBucketVersion(ctx context.Context, v *model.BucketVersion) error {
	return s.withTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return insertBucketVersion(ctx, tx, v, s.rebind)
	})
}

// CloseBucketVersion closes a bucket version (sets vt_to and st_to).
func (s *Store) CloseBucketVersion(ctx context.Context, versionID string, vtTo, stTo time.Time) error {
	return s.withTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, s.rebind(
			`UPDATE bucket_version SET vt_to=?, st_to=? WHERE version_id=?`),
			ts(vtTo), ts(stTo), versionID)
		return err
	})
}

// ─── BucketBalance ────────────────────────────────────────────────────────────

// CurrentBucketBalance returns the current bucket balance (st_to IS NULL).
func (s *Store) CurrentBucketBalance(ctx context.Context, bucketID string) (*model.BucketBalance, error) {
	row := s.queryRow(ctx, `
		SELECT balance_id,bucket_id,account_id,st_from,st_to,
		  current_balance,available_balance,reserved_amount,
		  accrued_interest,accrued_fees,currency
		FROM bucket_balance
		WHERE bucket_id=? AND st_to IS NULL
		ORDER BY st_from DESC LIMIT 1`, bucketID)
	return scanBucketBalance(row)
}

func scanBucketBalance(row *sql.Row) (*model.BucketBalance, error) {
	var b model.BucketBalance
	var stTo sql.NullString
	var stFrom string
	if err := row.Scan(
		&b.BalanceID, &b.BucketID, &b.AccountID,
		&stFrom, &stTo,
		&b.CurrentBalance, &b.AvailableBalance, &b.ReservedAmount,
		&b.AccruedInterest, &b.AccruedFees, &b.Currency,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("bucket_balance %w", errNotFound)
		}
		return nil, err
	}
	b.StFrom, _ = pt(stFrom)
	b.StTo = nullableTS(stTo)
	return &b, nil
}

// UpdateBucketBalance closes the current balance record and inserts a new one atomically.
// This implements the system-time versioning pattern for operational data.
func (s *Store) UpdateBucketBalance(ctx context.Context, tx *sql.Tx, newBalance *model.BucketBalance) error {
	now := ts(newBalance.StFrom)
	// Close current record.
	_, err := tx.ExecContext(ctx, s.rebind(
		`UPDATE bucket_balance SET st_to=? WHERE bucket_id=? AND st_to IS NULL`),
		now, newBalance.BucketID)
	if err != nil {
		return err
	}
	return insertBucketBalance(ctx, tx, newBalance, s.rebind)
}

// AccountBucketBalances returns the current balances for all buckets on an account.
func (s *Store) AccountBucketBalances(ctx context.Context, accountID string) ([]*model.BucketBalance, error) {
	rows, err := s.query(ctx, `
		SELECT balance_id,bucket_id,account_id,st_from,st_to,
		  current_balance,available_balance,reserved_amount,
		  accrued_interest,accrued_fees,currency
		FROM bucket_balance
		WHERE account_id=? AND st_to IS NULL`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var balances []*model.BucketBalance
	for rows.Next() {
		var b model.BucketBalance
		var stTo sql.NullString
		var stFrom string
		if err := rows.Scan(
			&b.BalanceID, &b.BucketID, &b.AccountID,
			&stFrom, &stTo,
			&b.CurrentBalance, &b.AvailableBalance, &b.ReservedAmount,
			&b.AccruedInterest, &b.AccruedFees, &b.Currency,
		); err != nil {
			return nil, err
		}
		b.StFrom, _ = pt(stFrom)
		b.StTo = nullableTS(stTo)
		balances = append(balances, &b)
	}
	return balances, rows.Err()
}

// InsertInterestStructure inserts an interest structure record.
func (s *Store) InsertInterestStructure(ctx context.Context, is *model.InterestStructure) error {
	return s.withTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		tiers, _ := json.Marshal(is.Tiers)
		var marginBps sql.NullFloat64
		if is.MarginBps != nil {
			marginBps = sql.NullFloat64{Float64: *is.MarginBps, Valid: true}
		}
		_, err := tx.ExecContext(ctx, s.rebind(`
			INSERT INTO interest_structure
			  (structure_id,created_at,created_by,description,structure_type,
			   tiers_json,accrual_basis,payment_frequency,payment_bucket_id,
			   compounding,rate_type,base_rate_ref,margin_bps,effective_from,effective_to)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`),
			is.StructureID, ts(is.CreatedAt), is.CreatedBy, is.Description,
			string(is.StructureType), string(tiers), string(is.AccrualBasis),
			string(is.PaymentFrequency), nullStr(is.PaymentBucketID),
			boolInt(is.Compounding), string(is.RateType),
			nullStr(is.BaseRateReference), marginBps,
			ts(is.EffectiveFrom), tsPtr(is.EffectiveTo),
		)
		return err
	})
}

// GetInterestStructure retrieves an interest structure by ID.
func (s *Store) GetInterestStructure(ctx context.Context, id string) (*model.InterestStructure, error) {
	row := s.queryRow(ctx, `
		SELECT structure_id,created_at,created_by,description,structure_type,
		  tiers_json,accrual_basis,payment_frequency,payment_bucket_id,
		  compounding,rate_type,base_rate_ref,margin_bps,effective_from,effective_to
		FROM interest_structure WHERE structure_id=?`, id)
	var is model.InterestStructure
	var createdAt, tiersJSON, effectiveFrom string
	var paymentBucketID, baseRateRef, effectiveTo sql.NullString
	var marginBps sql.NullFloat64
	var compounding int
	if err := row.Scan(
		&is.StructureID, &createdAt, &is.CreatedBy, &is.Description, &is.StructureType,
		&tiersJSON, &is.AccrualBasis, &is.PaymentFrequency,
		&paymentBucketID, &compounding, &is.RateType,
		&baseRateRef, &marginBps, &effectiveFrom, &effectiveTo,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("interest_structure %w", errNotFound)
		}
		return nil, err
	}
	is.CreatedAt, _ = pt(createdAt)
	is.EffectiveFrom, _ = pt(effectiveFrom)
	is.EffectiveTo = nullableTS(effectiveTo)
	is.PaymentBucketID = paymentBucketID.String
	is.BaseRateReference = baseRateRef.String
	is.Compounding = compounding != 0
	if marginBps.Valid {
		is.MarginBps = &marginBps.Float64
	}
	_ = json.Unmarshal([]byte(tiersJSON), &is.Tiers)
	return &is, nil
}

// InsertOverdraftConfig inserts an overdraft configuration record.
func (s *Store) InsertOverdraftConfig(ctx context.Context, oc *model.OverdraftConfig) error {
	return s.withTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, s.rebind(`
			INSERT INTO overdraft_config
			  (config_id,created_at,created_by,description,
			   authorised_limit,buffer_amount,unauthorised_threshold,grace_period_hours,
			   authorised_interest_id,unauthorised_interest_id,
			   requires_credit_check,credit_check_reference,annual_review_date)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`),
			oc.ConfigID, ts(oc.CreatedAt), oc.CreatedBy, oc.Description,
			oc.AuthorisedLimit, oc.BufferAmount, oc.UnauthorisedThreshold, oc.GracePeriodHours,
			nullStr(oc.AuthorisedInterestID), nullStr(oc.UnauthorisedInterestID),
			boolInt(oc.RequiresCreditCheck), nullStr(oc.CreditCheckReference),
			tsPtr(oc.AnnualReviewDate),
		)
		return err
	})
}

// GetOverdraftConfig retrieves an overdraft configuration by ID.
func (s *Store) GetOverdraftConfig(ctx context.Context, id string) (*model.OverdraftConfig, error) {
	row := s.queryRow(ctx, `
		SELECT config_id,created_at,created_by,description,
		  authorised_limit,buffer_amount,unauthorised_threshold,grace_period_hours,
		  authorised_interest_id,unauthorised_interest_id,
		  requires_credit_check,credit_check_reference,annual_review_date
		FROM overdraft_config WHERE config_id=?`, id)
	var oc model.OverdraftConfig
	var createdAt string
	var authInterest, unauthInterest, creditRef, annualReview sql.NullString
	var requiresCredit int
	if err := row.Scan(
		&oc.ConfigID, &createdAt, &oc.CreatedBy, &oc.Description,
		&oc.AuthorisedLimit, &oc.BufferAmount, &oc.UnauthorisedThreshold, &oc.GracePeriodHours,
		&authInterest, &unauthInterest,
		&requiresCredit, &creditRef, &annualReview,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("overdraft_config %w", errNotFound)
		}
		return nil, err
	}
	oc.CreatedAt, _ = pt(createdAt)
	oc.AuthorisedInterestID = authInterest.String
	oc.UnauthorisedInterestID = unauthInterest.String
	oc.CreditCheckReference = creditRef.String
	oc.RequiresCreditCheck = requiresCredit != 0
	oc.AnnualReviewDate = nullableTS(annualReview)
	return &oc, nil
}

// InsertDailyBalanceSnapshot inserts an immutable EoD snapshot.
func (s *Store) InsertDailyBalanceSnapshot(ctx context.Context, snap *model.DailyBalanceSnapshot) error {
	return s.withTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return insertSnapshot(ctx, tx, snap, s.rebind)
	})
}

func insertSnapshot(ctx context.Context, tx *sql.Tx, snap *model.DailyBalanceSnapshot, rebind func(string) string) error {
	_, err := tx.ExecContext(ctx, rebind(`
		INSERT INTO daily_balance_snapshot
		  (snapshot_id,bucket_id,account_id,business_day,eod_config_id,cut_off_datetime,
		   opening_balance,closing_balance,credit_count,credit_total,debit_count,debit_total,
		   accrued_interest,accrued_fee,currency,produced_at,produced_by,
		   is_corrected,correction_of,st_from)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`),
		snap.SnapshotID, snap.BucketID, snap.AccountID,
		snap.BusinessDay.Format("2006-01-02"), snap.EoDConfigID, ts(snap.CutOffDatetime),
		snap.OpeningBalance, snap.ClosingBalance,
		snap.CreditCount, snap.CreditTotal, snap.DebitCount, snap.DebitTotal,
		snap.AccruedInterest, snap.AccruedFee, snap.Currency,
		ts(snap.ProducedAt), snap.ProducedBy,
		boolInt(snap.IsCorrected), nullStr(snap.CorrectionOf), ts(snap.StFrom),
	)
	return err
}

// SnapshotForDay returns the latest (possibly corrected) snapshot for a bucket on a day.
func (s *Store) SnapshotForDay(ctx context.Context, bucketID string, day time.Time) (*model.DailyBalanceSnapshot, error) {
	row := s.queryRow(ctx, `
		SELECT snapshot_id,bucket_id,account_id,business_day,eod_config_id,cut_off_datetime,
		  opening_balance,closing_balance,credit_count,credit_total,debit_count,debit_total,
		  accrued_interest,accrued_fee,currency,produced_at,produced_by,
		  is_corrected,correction_of,st_from
		FROM daily_balance_snapshot
		WHERE bucket_id=? AND business_day=?
		ORDER BY st_from DESC LIMIT 1`,
		bucketID, day.Format("2006-01-02"))
	return scanSnapshot(row)
}

func scanSnapshot(row *sql.Row) (*model.DailyBalanceSnapshot, error) {
	var snap model.DailyBalanceSnapshot
	var businessDay, cutOff, producedAt, stFrom string
	var correctionOf sql.NullString
	var isCorrected int
	if err := row.Scan(
		&snap.SnapshotID, &snap.BucketID, &snap.AccountID,
		&businessDay, &snap.EoDConfigID, &cutOff,
		&snap.OpeningBalance, &snap.ClosingBalance,
		&snap.CreditCount, &snap.CreditTotal, &snap.DebitCount, &snap.DebitTotal,
		&snap.AccruedInterest, &snap.AccruedFee, &snap.Currency,
		&producedAt, &snap.ProducedBy,
		&isCorrected, &correctionOf, &stFrom,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("daily_balance_snapshot %w", errNotFound)
		}
		return nil, err
	}
	snap.BusinessDay, _ = time.Parse("2006-01-02", businessDay)
	snap.CutOffDatetime, _ = pt(cutOff)
	snap.ProducedAt, _ = pt(producedAt)
	snap.StFrom, _ = pt(stFrom)
	snap.IsCorrected = isCorrected != 0
	snap.CorrectionOf = correctionOf.String
	return &snap, nil
}

// ─── Helpers ──────────────────────────────────────────────────────────────────

func nullInt64Ptr(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	return &n.Int64
}

func nullIntPtr(p *int) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*p), Valid: true}
}

func optTime(t *time.Time) sql.NullString {
	if t == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: ts(*t), Valid: true}
}

func nullableJSON(v any, encoded []byte) sql.NullString {
	if v == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: string(encoded), Valid: true}
}
