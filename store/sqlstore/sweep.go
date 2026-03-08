package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"gitlab.com/possumco/corebanking/model"
)

// InsertSweepRuleDefinition inserts a sweep rule definition record.
func (s *Store) InsertSweepRuleDefinition(ctx context.Context, r *model.SweepRuleDefinition) error {
	return withTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		return insertSweepRule(ctx, tx, r)
	})
}

func insertSweepRule(ctx context.Context, tx *sql.Tx, r *model.SweepRuleDefinition) error {
	var triggerStr, amountTypeStr sql.NullString
	if r.Trigger != nil {
		triggerStr = sql.NullString{String: string(*r.Trigger), Valid: true}
	}
	if r.AmountType != nil {
		amountTypeStr = sql.NullString{String: string(*r.AmountType), Valid: true}
	}
	policyParams, _ := json.Marshal(r.PolicyParameters)
	var fxProcess sql.NullString
	if r.FXProcess != nil {
		fxProcess = sql.NullString{String: string(*r.FXProcess), Valid: true}
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO sweep_rule_definition
		  (rule_id,account_id,vt_from,vt_to,st_from,st_to,recorded_by,record_reason,
		   rule_name,rule_type,is_active,priority,
		   source_bucket_id,target_bucket_id,trigger,amount_type,
		   fixed_amount_minor,threshold_amount_minor,target_balance_minor,
		   schedule,fx_process,policy_id,policy_parameters_json,
		   max_single_sweep_minor,min_single_sweep_minor)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.RuleID, r.AccountID,
		ts(r.VtFrom), tsPtr(r.VtTo), ts(r.StFrom), tsPtr(r.StTo),
		r.RecordedBy, r.RecordReason,
		r.RuleName, string(r.RuleType), boolInt(r.IsActive), r.Priority,
		nullStr(r.SourceBucketID), nullStr(r.TargetBucketID),
		triggerStr, amountTypeStr,
		nullInt(r.FixedAmountMinor), nullInt(r.ThresholdAmountMinor), nullInt(r.TargetBalanceMinor),
		nullStr(r.Schedule), fxProcess, nullStr(r.PolicyID), string(policyParams),
		nullInt(r.MaxSingleSweepMinor), nullInt(r.MinSingleSweepMinor),
	)
	return err
}

// CloseSweepRuleDefinition closes the sweep rule (sets vt_to and st_to).
func (s *Store) CloseSweepRuleDefinition(ctx context.Context, ruleID string, vtTo, stTo model.ID) error {
	return withTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		now := vtTo // reuse the same timestamp
		_ = now
		_, err := tx.ExecContext(ctx,
			`UPDATE sweep_rule_definition SET vt_to=?, st_to=?, is_active=0 WHERE rule_id=?`,
			vtTo, stTo, ruleID)
		return err
	})
}

// ActiveSweepRules returns all active sweep rules for an account.
func (s *Store) ActiveSweepRules(ctx context.Context, accountID string) ([]*model.SweepRuleDefinition, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT rule_id,account_id,vt_from,vt_to,st_from,st_to,recorded_by,record_reason,
		  rule_name,rule_type,is_active,priority,
		  source_bucket_id,target_bucket_id,trigger,amount_type,
		  fixed_amount_minor,threshold_amount_minor,target_balance_minor,
		  schedule,fx_process,policy_id,policy_parameters_json,
		  max_single_sweep_minor,min_single_sweep_minor
		FROM sweep_rule_definition
		WHERE account_id=? AND is_active=1 AND vt_to IS NULL AND st_to IS NULL
		ORDER BY priority`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var rules []*model.SweepRuleDefinition
	for rows.Next() {
		r, err := scanSweepRule(rows)
		if err != nil {
			return nil, err
		}
		rules = append(rules, r)
	}
	return rules, rows.Err()
}

func scanSweepRule(rows *sql.Rows) (*model.SweepRuleDefinition, error) {
	var r model.SweepRuleDefinition
	var vtTo, stTo sql.NullString
	var vtFrom, stFrom string
	var srcBucket, tgtBucket, trigger, amountType, schedule, fxProcess, policyID, policyParamsJSON sql.NullString
	var fixedAmt, threshAmt, tgtBal, maxSweep, minSweep sql.NullInt64
	var isActive int
	if err := rows.Scan(
		&r.RuleID, &r.AccountID,
		&vtFrom, &vtTo, &stFrom, &stTo,
		&r.RecordedBy, &r.RecordReason,
		&r.RuleName, &r.RuleType, &isActive, &r.Priority,
		&srcBucket, &tgtBucket, &trigger, &amountType,
		&fixedAmt, &threshAmt, &tgtBal,
		&schedule, &fxProcess, &policyID, &policyParamsJSON,
		&maxSweep, &minSweep,
	); err != nil {
		return nil, err
	}
	r.VtFrom, _ = pt(vtFrom)
	r.StFrom, _ = pt(stFrom)
	r.VtTo = nullableTS(vtTo)
	r.StTo = nullableTS(stTo)
	r.IsActive = isActive != 0
	r.SourceBucketID = srcBucket.String
	r.TargetBucketID = tgtBucket.String
	r.Schedule = schedule.String
	r.PolicyID = policyID.String
	if trigger.Valid {
		t := model.SweepTrigger(trigger.String)
		r.Trigger = &t
	}
	if amountType.Valid {
		a := model.SweepAmountType(amountType.String)
		r.AmountType = &a
	}
	if fxProcess.Valid {
		f := model.FXProcess(fxProcess.String)
		r.FXProcess = &f
	}
	r.FixedAmountMinor = nullInt64Ptr(fixedAmt)
	r.ThresholdAmountMinor = nullInt64Ptr(threshAmt)
	r.TargetBalanceMinor = nullInt64Ptr(tgtBal)
	r.MaxSingleSweepMinor = nullInt64Ptr(maxSweep)
	r.MinSingleSweepMinor = nullInt64Ptr(minSweep)
	if policyParamsJSON.Valid {
		_ = json.Unmarshal([]byte(policyParamsJSON.String), &r.PolicyParameters)
	}
	return &r, nil
}

// InsertSweepExecution inserts an immutable sweep execution record.
func (s *Store) InsertSweepExecution(ctx context.Context, e *model.SweepExecution) error {
	return withTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		ctxJSON, _ := json.Marshal(e.TriggerContext)
		_, err := tx.ExecContext(ctx, `
			INSERT INTO sweep_execution
			  (execution_id,rule_id,rule_vt_from,account_id,
			   source_bucket_id,target_bucket_id,trigger_type,trigger_context_json,
			   policy_id,policy_rationale,sweep_amount_minor,source_currency,target_currency,
			   fx_conversion_id,debit_entry_id,credit_entry_id,
			   executed_at,business_day,status,skip_reason,failure_reason,st_from)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			e.ExecutionID, e.RuleID, ts(e.RuleVtFrom), e.AccountID,
			e.SourceBucketID, e.TargetBucketID,
			string(e.TriggerType), string(ctxJSON),
			nullStr(e.PolicyID), nullStr(e.PolicyRationale),
			e.SweepAmountMinor, e.SourceCurrency, e.TargetCurrency,
			nullStr(e.FXConversionID), e.DebitEntryID, e.CreditEntryID,
			ts(e.ExecutedAt), e.BusinessDay.Format("2006-01-02"),
			string(e.Status), nullStr(e.SkipReason), nullStr(e.FailureReason),
			ts(e.StFrom),
		)
		return err
	})
}

// SweepExecutionsForAccount returns sweep execution history for an account.
func (s *Store) SweepExecutionsForAccount(ctx context.Context, accountID string) ([]*model.SweepExecution, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT execution_id,rule_id,rule_vt_from,account_id,
		  source_bucket_id,target_bucket_id,trigger_type,trigger_context_json,
		  policy_id,policy_rationale,sweep_amount_minor,source_currency,target_currency,
		  fx_conversion_id,debit_entry_id,credit_entry_id,
		  executed_at,business_day,status,skip_reason,failure_reason,st_from
		FROM sweep_execution WHERE account_id=? ORDER BY executed_at DESC`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var execs []*model.SweepExecution
	for rows.Next() {
		var e model.SweepExecution
		var ruleVtFrom, executedAt, businessDay, stFrom string
		var ctxJSON, policyID, policyRationale, fxConvID, skipReason, failureReason sql.NullString
		if err := rows.Scan(
			&e.ExecutionID, &e.RuleID, &ruleVtFrom, &e.AccountID,
			&e.SourceBucketID, &e.TargetBucketID,
			&e.TriggerType, &ctxJSON,
			&policyID, &policyRationale,
			&e.SweepAmountMinor, &e.SourceCurrency, &e.TargetCurrency,
			&fxConvID, &e.DebitEntryID, &e.CreditEntryID,
			&executedAt, &businessDay, &e.Status, &skipReason, &failureReason, &stFrom,
		); err != nil {
			return nil, fmt.Errorf("scan sweep_execution: %w", err)
		}
		e.RuleVtFrom, _ = pt(ruleVtFrom)
		e.ExecutedAt, _ = pt(executedAt)
		e.BusinessDay, _ = pt(businessDay)
		e.StFrom, _ = pt(stFrom)
		e.PolicyID = policyID.String
		e.PolicyRationale = policyRationale.String
		e.FXConversionID = fxConvID.String
		e.SkipReason = skipReason.String
		e.FailureReason = failureReason.String
		if ctxJSON.Valid {
			_ = json.Unmarshal([]byte(ctxJSON.String), &e.TriggerContext)
		}
		execs = append(execs, &e)
	}
	return execs, rows.Err()
}
