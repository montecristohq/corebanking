package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"gitlab.com/possumco/corebanking/model"
)

// ─── Account ──────────────────────────────────────────────────────────────────

// InsertAccount inserts an account core record and its first version atomically.
func (s *Store) InsertAccount(ctx context.Context, a *model.Account, v *model.AccountVersion) error {
	return s.withTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := insertAccount(ctx, tx, a, s.rebind); err != nil {
			return err
		}
		return insertAccountVersion(ctx, tx, v, s.rebind)
	})
}

func insertAccount(ctx context.Context, tx *sql.Tx, a *model.Account, rebind func(string) string) error {
	_, err := tx.ExecContext(ctx, rebind(`
		INSERT INTO account (account_id,owner_identity_id,default_bucket_id,opened_at,created_at,created_by)
		VALUES (?,?,?,?,?,?)`),
		a.AccountID, a.OwnerIdentityID, a.DefaultBucketID,
		ts(a.OpenedAt), ts(a.CreatedAt), a.CreatedBy)
	return err
}

func insertAccountVersion(ctx context.Context, tx *sql.Tx, v *model.AccountVersion, rebind func(string) string) error {
	_, err := tx.ExecContext(ctx, rebind(`
		INSERT INTO account_version
		  (version_id,account_id,vt_from,vt_to,st_from,st_to,
		   recorded_by,record_reason,account_name,account_status,
		   address_id,product_code,eod_config_id,sweep_optimise,closed_at,chain_token)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`),
		v.VersionID, v.AccountID,
		ts(v.VtFrom), tsPtr(v.VtTo), ts(v.StFrom), tsPtr(v.StTo),
		v.RecordedBy, v.RecordReason,
		v.AccountName, string(v.AccountStatus),
		nullStr(v.AddressID), v.ProductCode,
		nullStr(v.EoDConfigID), boolInt(v.SweepOptimise), tsPtr(v.ClosedAt), v.ChainToken,
	)
	return err
}

// SetDefaultBucket updates the account's default_bucket_id (called once after
// bucket creation during account opening).
func (s *Store) SetDefaultBucket(ctx context.Context, accountID, bucketID string) error {
	return s.withTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, s.rebind(
			`UPDATE account SET default_bucket_id=? WHERE account_id=?`),
			bucketID, accountID)
		return err
	})
}

// InsertAccountWithDefaultBucket atomically inserts an account and its default
// bucket in FK-safe order: account first (default_bucket_id has no FK
// constraint), then bucket_definition, bucket_version, bucket_balance, and
// finally the first account_version.
func (s *Store) InsertAccountWithDefaultBucket(
	ctx context.Context,
	a *model.Account,
	av *model.AccountVersion,
	def *model.BucketDefinition,
	bv *model.BucketVersion,
	bal *model.BucketBalance,
) error {
	return s.withTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := insertAccount(ctx, tx, a, s.rebind); err != nil {
			return err
		}
		if err := insertBucketDef(ctx, tx, def, s.rebind); err != nil {
			return err
		}
		if err := insertBucketVersion(ctx, tx, bv, s.rebind); err != nil {
			return err
		}
		if err := insertBucketBalance(ctx, tx, bal, s.rebind); err != nil {
			return err
		}
		return insertAccountVersion(ctx, tx, av, s.rebind)
	})
}

// GetAccount retrieves an account core record.
func (s *Store) GetAccount(ctx context.Context, id string) (*model.Account, error) {
	row := s.queryRow(ctx,
		`SELECT account_id,owner_identity_id,default_bucket_id,opened_at,created_at,created_by
		 FROM account WHERE account_id=?`, id)
	var a model.Account
	var openedAt, createdAt string
	if err := row.Scan(&a.AccountID, &a.OwnerIdentityID, &a.DefaultBucketID,
		&openedAt, &createdAt, &a.CreatedBy); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("account %w", errNotFound)
		}
		return nil, err
	}
	a.OpenedAt, _ = pt(openedAt)
	a.CreatedAt, _ = pt(createdAt)
	return &a, nil
}

// CurrentAccountVersion returns the current bi-temporal account version.
func (s *Store) CurrentAccountVersion(ctx context.Context, accountID string) (*model.AccountVersion, error) {
	row := s.queryRow(ctx, `
		SELECT version_id,account_id,vt_from,vt_to,st_from,st_to,
		  recorded_by,record_reason,account_name,account_status,
		  address_id,product_code,eod_config_id,sweep_optimise,closed_at,chain_token
		FROM account_version
		WHERE account_id=? AND vt_to IS NULL AND st_to IS NULL
		ORDER BY st_from DESC LIMIT 1`, accountID)
	return scanAccountVersion(row)
}

// LastAccountVersion returns the most recent account version (for prior chain token).
func (s *Store) LastAccountVersion(ctx context.Context, accountID string) (*model.AccountVersion, error) {
	row := s.queryRow(ctx, `
		SELECT version_id,account_id,vt_from,vt_to,st_from,st_to,
		  recorded_by,record_reason,account_name,account_status,
		  address_id,product_code,eod_config_id,sweep_optimise,closed_at,chain_token
		FROM account_version
		WHERE account_id=?
		ORDER BY st_from DESC LIMIT 1`, accountID)
	return scanAccountVersion(row)
}

func scanAccountVersion(row *sql.Row) (*model.AccountVersion, error) {
	var v model.AccountVersion
	var vtTo, stTo, eodConfigID, closedAt, addressID sql.NullString
	var vtFrom, stFrom string
	var sweepOptimise int
	if err := row.Scan(
		&v.VersionID, &v.AccountID,
		&vtFrom, &vtTo, &stFrom, &stTo,
		&v.RecordedBy, &v.RecordReason,
		&v.AccountName, &v.AccountStatus,
		&addressID, &v.ProductCode,
		&eodConfigID, &sweepOptimise, &closedAt, &v.ChainToken,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("account_version %w", errNotFound)
		}
		return nil, err
	}
	v.VtFrom, _ = pt(vtFrom)
	v.StFrom, _ = pt(stFrom)
	v.VtTo = nullableTS(vtTo)
	v.StTo = nullableTS(stTo)
	v.AddressID = model.ID(addressID.String)
	v.EoDConfigID = eodConfigID.String
	v.SweepOptimise = sweepOptimise != 0
	v.ClosedAt = nullableTS(closedAt)
	return &v, nil
}

// ActiveStandingOrders returns all currently active (not vt/st-closed) standing
// orders for an account.
func (s *Store) ActiveStandingOrders(ctx context.Context, accountID string) ([]*model.StandingOrder, error) {
	rows, err := s.query(ctx, `
		SELECT order_id,account_id,vt_from,vt_to,st_from,st_to,
		  recorded_by,record_reason,
		  payee_identifier_json,amount_minor,currency,
		  frequency,first_payment,last_payment,reference,fx_process
		FROM standing_order
		WHERE account_id=? AND vt_to IS NULL AND st_to IS NULL`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []*model.StandingOrder
	for rows.Next() {
		var o model.StandingOrder
		var vtFrom, stFrom, firstPayment string
		var vtTo, stTo, lastPayment, reference, fxProcess sql.NullString
		var payeeJSON string
		if err := rows.Scan(
			&o.OrderID, &o.AccountID,
			&vtFrom, &vtTo, &stFrom, &stTo,
			&o.RecordedBy, &o.RecordReason,
			&payeeJSON, &o.AmountMinor, &o.Currency,
			&o.Frequency, &firstPayment, &lastPayment, &reference, &fxProcess,
		); err != nil {
			return nil, err
		}
		o.VtFrom, _ = pt(vtFrom)
		o.StFrom, _ = pt(stFrom)
		o.VtTo = nullableTS(vtTo)
		o.StTo = nullableTS(stTo)
		o.FirstPayment, _ = pt(firstPayment)
		o.LastPayment = nullableTS(lastPayment)
		if reference.Valid {
			o.Reference = reference.String
		}
		if fxProcess.Valid {
			fp := model.FXProcess(fxProcess.String)
			o.FXProcess = &fp
		}
		_ = json.Unmarshal([]byte(payeeJSON), &o.PayeeIdentifier)
		result = append(result, &o)
	}
	return result, rows.Err()
}

// ActiveDirectDebitMandates returns all currently active direct debit mandates for an account.
func (s *Store) ActiveDirectDebitMandates(ctx context.Context, accountID string) ([]*model.DirectDebitMandate, error) {
	rows, err := s.query(ctx, `
		SELECT mandate_id,account_id,vt_from,vt_to,st_from,st_to,
		  recorded_by,record_reason,
		  creditor_name,creditor_scheme_id,mandate_reference,max_amount_minor,currency
		FROM direct_debit_mandate
		WHERE account_id=? AND vt_to IS NULL AND st_to IS NULL`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []*model.DirectDebitMandate
	for rows.Next() {
		var m model.DirectDebitMandate
		var vtFrom, stFrom string
		var vtTo, stTo sql.NullString
		var maxAmount sql.NullInt64
		if err := rows.Scan(
			&m.MandateID, &m.AccountID,
			&vtFrom, &vtTo, &stFrom, &stTo,
			&m.RecordedBy, &m.RecordReason,
			&m.CreditorName, &m.CreditorSchemeID, &m.MandateReference,
			&maxAmount, &m.Currency,
		); err != nil {
			return nil, err
		}
		m.VtFrom, _ = pt(vtFrom)
		m.StFrom, _ = pt(stFrom)
		m.VtTo = nullableTS(vtTo)
		m.StTo = nullableTS(stTo)
		if maxAmount.Valid {
			m.MaxAmountMinor = &maxAmount.Int64
		}
		result = append(result, &m)
	}
	return result, rows.Err()
}

// InsertAccountVersion inserts a new account version (e.g. status change).
func (s *Store) InsertAccountVersion(ctx context.Context, v *model.AccountVersion) error {
	return s.withTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return insertAccountVersion(ctx, tx, v, s.rebind)
	})
}

// CloseAccountVersion sets vt_to and st_to on a version record.
func (s *Store) CloseAccountVersion(ctx context.Context, versionID string, vtTo, stTo time.Time) error {
	return s.withTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, s.rebind(
			`UPDATE account_version SET vt_to=?, st_to=? WHERE version_id=?`),
			ts(vtTo), ts(stTo), versionID)
		return err
	})
}

// AccountsByOwner returns all account IDs for a given owner identity.
func (s *Store) AccountsByOwner(ctx context.Context, ownerID string) ([]string, error) {
	rows, err := s.query(ctx,
		`SELECT account_id FROM account WHERE owner_identity_id=?`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// UpsertAccountUsability inserts a new usability state record and closes the previous.
func (s *Store) UpsertAccountUsability(ctx context.Context, state *model.AccountUsabilityState) error {
	return s.withTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		now := ts(state.StFrom)
		// Close previous record.
		_, err := tx.ExecContext(ctx, s.rebind(
			`UPDATE account_usability_state SET st_to=? WHERE account_id=? AND st_to IS NULL`),
			now, state.AccountID)
		if err != nil {
			return err
		}
		reasons, _ := json.Marshal(state.BlockingReasons)
		_, err = tx.ExecContext(ctx, s.rebind(`
			INSERT INTO account_usability_state
			  (state_id,account_id,computed_at,usability_level,blocking_reasons_json,st_from,st_to)
			VALUES (?,?,?,?,?,?,?)`),
			state.StateID, state.AccountID, ts(state.ComputedAt),
			string(state.UsabilityLevel), string(reasons),
			ts(state.StFrom), tsPtr(state.StTo),
		)
		return err
	})
}

// CurrentAccountUsability returns the current usability state for an account.
func (s *Store) CurrentAccountUsability(ctx context.Context, accountID string) (*model.AccountUsabilityState, error) {
	row := s.queryRow(ctx, `
		SELECT state_id,account_id,computed_at,usability_level,blocking_reasons_json,st_from,st_to
		FROM account_usability_state
		WHERE account_id=? AND st_to IS NULL
		ORDER BY st_from DESC LIMIT 1`, accountID)
	var state model.AccountUsabilityState
	var computedAt, stFrom string
	var stTo, reasonsJSON sql.NullString
	if err := row.Scan(
		&state.StateID, &state.AccountID, &computedAt,
		&state.UsabilityLevel, &reasonsJSON, &stFrom, &stTo,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("account_usability_state %w", errNotFound)
		}
		return nil, err
	}
	state.ComputedAt, _ = pt(computedAt)
	state.StFrom, _ = pt(stFrom)
	state.StTo = nullableTS(stTo)
	if reasonsJSON.Valid {
		_ = json.Unmarshal([]byte(reasonsJSON.String), &state.BlockingReasons)
	}
	return &state, nil
}

// InsertStandingOrder inserts a standing order record.
func (s *Store) InsertStandingOrder(ctx context.Context, o *model.StandingOrder) error {
	return s.withTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		payeeJSON, _ := json.Marshal(o.PayeeIdentifier)
		var fxProc sql.NullString
		if o.FXProcess != nil {
			fxProc = sql.NullString{String: string(*o.FXProcess), Valid: true}
		}
		_, err := tx.ExecContext(ctx, s.rebind(`
			INSERT INTO standing_order
			  (order_id,account_id,vt_from,vt_to,st_from,st_to,
			   recorded_by,record_reason,
			   payee_identifier_json,amount_minor,currency,
			   frequency,first_payment,last_payment,reference,fx_process)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`),
			o.OrderID, o.AccountID,
			ts(o.VtFrom), tsPtr(o.VtTo), ts(o.StFrom), tsPtr(o.StTo),
			o.RecordedBy, o.RecordReason,
			string(payeeJSON), o.AmountMinor, o.Currency,
			string(o.Frequency), ts(o.FirstPayment), tsPtr(o.LastPayment),
			nullStr(o.Reference), fxProc,
		)
		return err
	})
}

// InsertExternalIdentifier inserts a new external identifier record.
func (s *Store) InsertExternalIdentifier(ctx context.Context, ei *model.ExternalIdentifier) error {
	return s.withTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		idMap, _ := json.Marshal(ei.Identifiers)
		_, err := tx.ExecContext(ctx, s.rebind(`
			INSERT INTO external_identifier
			  (identifier_id,account_id,vt_from,vt_to,st_from,st_to,
			   recorded_by,record_reason,scheme,identifiers_json,is_primary)
			VALUES (?,?,?,?,?,?,?,?,?,?,?)`),
			ei.IdentifierID, ei.AccountID,
			ts(ei.VtFrom), tsPtr(ei.VtTo), ts(ei.StFrom), tsPtr(ei.StTo),
			ei.RecordedBy, ei.RecordReason,
			string(ei.Scheme), string(idMap), boolInt(ei.IsPrimary),
		)
		return err
	})
}
