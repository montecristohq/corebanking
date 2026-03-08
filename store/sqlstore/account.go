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
	return withTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		if err := insertAccount(ctx, tx, a); err != nil {
			return err
		}
		return insertAccountVersion(ctx, tx, v)
	})
}

func insertAccount(ctx context.Context, tx *sql.Tx, a *model.Account) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO account (account_id,owner_identity_id,default_bucket_id,opened_at,created_at,created_by)
		VALUES (?,?,?,?,?,?)`,
		a.AccountID, a.OwnerIdentityID, a.DefaultBucketID,
		ts(a.OpenedAt), ts(a.CreatedAt), a.CreatedBy)
	return err
}

func insertAccountVersion(ctx context.Context, tx *sql.Tx, v *model.AccountVersion) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO account_version
		  (version_id,account_id,vt_from,vt_to,st_from,st_to,
		   recorded_by,record_reason,account_name,account_status,
		   address_id,product_code,eod_config_id,closed_at,chain_token)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		v.VersionID, v.AccountID,
		ts(v.VtFrom), tsPtr(v.VtTo), ts(v.StFrom), tsPtr(v.StTo),
		v.RecordedBy, v.RecordReason,
		v.AccountName, string(v.AccountStatus),
		nullStr(v.AddressID), v.ProductCode,
		nullStr(v.EoDConfigID), tsPtr(v.ClosedAt), v.ChainToken,
	)
	return err
}

// SetDefaultBucket updates the account's default_bucket_id (called once after
// bucket creation during account opening).
func (s *Store) SetDefaultBucket(ctx context.Context, accountID, bucketID string) error {
	return withTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`UPDATE account SET default_bucket_id=? WHERE account_id=?`,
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
	return withTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		if err := insertAccount(ctx, tx, a); err != nil {
			return err
		}
		if err := insertBucketDef(ctx, tx, def); err != nil {
			return err
		}
		if err := insertBucketVersion(ctx, tx, bv); err != nil {
			return err
		}
		if err := insertBucketBalance(ctx, tx, bal); err != nil {
			return err
		}
		return insertAccountVersion(ctx, tx, av)
	})
}

// GetAccount retrieves an account core record.
func (s *Store) GetAccount(ctx context.Context, id string) (*model.Account, error) {
	row := s.db.QueryRowContext(ctx,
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
	row := s.db.QueryRowContext(ctx, `
		SELECT version_id,account_id,vt_from,vt_to,st_from,st_to,
		  recorded_by,record_reason,account_name,account_status,
		  address_id,product_code,eod_config_id,closed_at,chain_token
		FROM account_version
		WHERE account_id=? AND vt_to IS NULL AND st_to IS NULL
		ORDER BY st_from DESC LIMIT 1`, accountID)
	return scanAccountVersion(row)
}

// LastAccountVersion returns the most recent account version (for prior chain token).
func (s *Store) LastAccountVersion(ctx context.Context, accountID string) (*model.AccountVersion, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT version_id,account_id,vt_from,vt_to,st_from,st_to,
		  recorded_by,record_reason,account_name,account_status,
		  address_id,product_code,eod_config_id,closed_at,chain_token
		FROM account_version
		WHERE account_id=?
		ORDER BY st_from DESC LIMIT 1`, accountID)
	return scanAccountVersion(row)
}

func scanAccountVersion(row *sql.Row) (*model.AccountVersion, error) {
	var v model.AccountVersion
	var vtTo, stTo, eodConfigID, closedAt, addressID sql.NullString
	var vtFrom, stFrom string
	if err := row.Scan(
		&v.VersionID, &v.AccountID,
		&vtFrom, &vtTo, &stFrom, &stTo,
		&v.RecordedBy, &v.RecordReason,
		&v.AccountName, &v.AccountStatus,
		&addressID, &v.ProductCode,
		&eodConfigID, &closedAt, &v.ChainToken,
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
	v.ClosedAt = nullableTS(closedAt)
	return &v, nil
}

// InsertAccountVersion inserts a new account version (e.g. status change).
func (s *Store) InsertAccountVersion(ctx context.Context, v *model.AccountVersion) error {
	return withTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		return insertAccountVersion(ctx, tx, v)
	})
}

// CloseAccountVersion sets vt_to and st_to on a version record.
func (s *Store) CloseAccountVersion(ctx context.Context, versionID string, vtTo, stTo time.Time) error {
	return withTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`UPDATE account_version SET vt_to=?, st_to=? WHERE version_id=?`,
			ts(vtTo), ts(stTo), versionID)
		return err
	})
}

// AccountsByOwner returns all account IDs for a given owner identity.
func (s *Store) AccountsByOwner(ctx context.Context, ownerID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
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
	return withTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		now := ts(state.StFrom)
		// Close previous record.
		_, err := tx.ExecContext(ctx,
			`UPDATE account_usability_state SET st_to=? WHERE account_id=? AND st_to IS NULL`,
			now, state.AccountID)
		if err != nil {
			return err
		}
		reasons, _ := json.Marshal(state.BlockingReasons)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO account_usability_state
			  (state_id,account_id,computed_at,usability_level,blocking_reasons_json,st_from,st_to)
			VALUES (?,?,?,?,?,?,?)`,
			state.StateID, state.AccountID, ts(state.ComputedAt),
			string(state.UsabilityLevel), string(reasons),
			ts(state.StFrom), tsPtr(state.StTo),
		)
		return err
	})
}

// CurrentAccountUsability returns the current usability state for an account.
func (s *Store) CurrentAccountUsability(ctx context.Context, accountID string) (*model.AccountUsabilityState, error) {
	row := s.db.QueryRowContext(ctx, `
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

// InsertExternalIdentifier inserts a new external identifier record.
func (s *Store) InsertExternalIdentifier(ctx context.Context, ei *model.ExternalIdentifier) error {
	return withTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		idMap, _ := json.Marshal(ei.Identifiers)
		_, err := tx.ExecContext(ctx, `
			INSERT INTO external_identifier
			  (identifier_id,account_id,vt_from,vt_to,st_from,st_to,
			   recorded_by,record_reason,scheme,identifiers_json,is_primary)
			VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			ei.IdentifierID, ei.AccountID,
			ts(ei.VtFrom), tsPtr(ei.VtTo), ts(ei.StFrom), tsPtr(ei.StTo),
			ei.RecordedBy, ei.RecordReason,
			string(ei.Scheme), string(idMap), boolInt(ei.IsPrimary),
		)
		return err
	})
}
