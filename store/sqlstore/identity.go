package sqlstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"gitlab.com/possumco/dbstore"

	"gitlab.com/possumco/corebanking/model"
)

// ─── Address ──────────────────────────────────────────────────────────────────

// InsertAddress inserts a new bi-temporal address record.
func (s *Store) InsertAddress(ctx context.Context, a *model.Address) error {
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return insertAddress(ctx, tx, a, s.Dialect().Rebind)
	})
}

func insertAddress(ctx context.Context, tx *sql.Tx, a *model.Address, rebind func(string) string) error {
	_, err := tx.ExecContext(ctx, rebind(`
		INSERT INTO address (address_id,vt_from,vt_to,st_from,st_to,recorded_by,record_reason,
		  address_type,line_1,line_2,line_3,city,region,postal_code,country,
		  jurisdiction_code,is_verified,verified_at,verified_by,chain_token)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`),
		a.AddressID, dbstore.NewTimestamp(a.VtFrom), dbstore.TimestampPtr(a.VtTo), dbstore.NewTimestamp(a.StFrom), dbstore.TimestampPtr(a.StTo),
		a.RecordedBy, a.RecordReason,
		string(a.AddressType), a.Line1, dbstore.NullStr(a.Line2), dbstore.NullStr(a.Line3),
		a.City, dbstore.NullStr(a.Region), dbstore.NullStr(a.PostalCode), a.Country,
		a.JurisdictionCode, boolInt(a.IsVerified), dbstore.TimestampPtr(a.VerifiedAt), dbstore.NullStr(a.VerifiedBy),
		a.ChainToken,
	)
	return err
}

// GetAddress retrieves the current address record by ID.
func (s *Store) GetAddress(ctx context.Context, id string) (*model.Address, error) {
	row := s.QueryRow(ctx, `
		SELECT address_id,vt_from,vt_to,st_from,st_to,recorded_by,record_reason,
		  address_type,line_1,line_2,line_3,city,region,postal_code,country,
		  jurisdiction_code,is_verified,verified_at,verified_by,chain_token
		FROM address WHERE address_id = ?`, id)
	return scanAddress(row)
}

func scanAddress(row *sql.Row) (*model.Address, error) {
	var a model.Address
	var vtFrom, stFrom string
	var vtTo, stTo, verifiedAt sql.NullString
	var line2, line3, region, postal, verifiedBy sql.NullString
	var isVerified int
	err := row.Scan(
		&a.AddressID, &vtFrom, &vtTo, &stFrom, &stTo,
		&a.RecordedBy, &a.RecordReason,
		&a.AddressType, &a.Line1, &line2, &line3,
		&a.City, &region, &postal, &a.Country,
		&a.JurisdictionCode, &isVerified, &verifiedAt, &verifiedBy, &a.ChainToken,
	)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("address %w", errNotFound)
	}
	if err != nil {
		return nil, err
	}
	a.VtFrom, _ = dbstore.ParseTimestamp(vtFrom)
	a.StFrom, _ = dbstore.ParseTimestamp(stFrom)
	a.VtTo = dbstore.NullableTimestamp(vtTo)
	a.StTo = dbstore.NullableTimestamp(stTo)
	a.VerifiedAt = dbstore.NullableTimestamp(verifiedAt)
	a.IsVerified = isVerified != 0
	a.Line2 = line2.String
	a.Line3 = line3.String
	a.Region = region.String
	a.PostalCode = postal.String
	a.VerifiedBy = verifiedBy.String
	return &a, nil
}

// ─── Identity ─────────────────────────────────────────────────────────────────

// InsertIdentity inserts an identity core record.
func (s *Store) InsertIdentity(ctx context.Context, id *model.Identity) error {
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return insertIdentity(ctx, tx, id, s.Dialect().Rebind)
	})
}

func insertIdentity(ctx context.Context, tx *sql.Tx, id *model.Identity, rebind func(string) string) error {
	_, err := tx.ExecContext(ctx, rebind(
		`INSERT INTO identity (identity_id,identity_type,created_at,created_by)
		 VALUES (?,?,?,?)`),
		id.IdentityID, string(id.IdentityType), dbstore.NewTimestamp(id.CreatedAt), id.CreatedBy)
	return err
}

// GetIdentity retrieves an identity core record.
func (s *Store) GetIdentity(ctx context.Context, id string) (*model.Identity, error) {
	row := s.QueryRow(ctx,
		`SELECT identity_id,identity_type,created_at,created_by FROM identity WHERE identity_id = ?`, id)
	var iden model.Identity
	var createdAt string
	if err := row.Scan(&iden.IdentityID, &iden.IdentityType, &createdAt, &iden.CreatedBy); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("identity %w", errNotFound)
		}
		return nil, err
	}
	iden.CreatedAt, _ = dbstore.ParseTimestamp(createdAt)
	return &iden, nil
}

// InsertIdentityVersion inserts a new bi-temporal identity version record.
func (s *Store) InsertIdentityVersion(ctx context.Context, v *model.IdentityVersion) error {
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return insertIdentityVersion(ctx, tx, v, s.Dialect().Rebind)
	})
}

func insertIdentityVersion(ctx context.Context, tx *sql.Tx, v *model.IdentityVersion, rebind func(string) string) error {
	_, err := tx.ExecContext(ctx, rebind(`
		INSERT INTO identity_version
		  (version_id,identity_id,vt_from,vt_to,st_from,st_to,recorded_by,record_reason,
		   legal_name,display_name,contact_email,contact_phone,chain_token)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`),
		v.VersionID, v.IdentityID,
		dbstore.NewTimestamp(v.VtFrom), dbstore.TimestampPtr(v.VtTo), dbstore.NewTimestamp(v.StFrom), dbstore.TimestampPtr(v.StTo),
		v.RecordedBy, v.RecordReason,
		v.LegalName, dbstore.NullStr(v.DisplayName),
		dbstore.NullStr(v.Contact.Email), dbstore.NullStr(v.Contact.Phone),
		v.ChainToken,
	)
	return err
}

// CloseIdentityVersion sets vt_to and st_to on the given version record.
func (s *Store) CloseIdentityVersion(ctx context.Context, versionID string, vtTo, stTo time.Time) error {
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return closeIdentityVersion(ctx, tx, versionID, vtTo, stTo, s.Dialect().Rebind)
	})
}

func closeIdentityVersion(ctx context.Context, tx *sql.Tx, versionID string, vtTo, stTo time.Time, rebind func(string) string) error {
	_, err := tx.ExecContext(ctx, rebind(
		`UPDATE identity_version SET vt_to=?, st_to=? WHERE version_id=?`),
		dbstore.NewTimestamp(vtTo), dbstore.NewTimestamp(stTo), versionID)
	return err
}

// CurrentIdentityVersion returns the current system-view version (vt_to IS NULL AND st_to IS NULL).
func (s *Store) CurrentIdentityVersion(ctx context.Context, identityID string) (*model.IdentityVersion, error) {
	row := s.QueryRow(ctx, `
		SELECT version_id,identity_id,vt_from,vt_to,st_from,st_to,recorded_by,record_reason,
		  legal_name,display_name,contact_email,contact_phone,chain_token
		FROM identity_version
		WHERE identity_id=? AND vt_to IS NULL AND st_to IS NULL
		ORDER BY st_from DESC LIMIT 1`, identityID)
	return scanIdentityVersion(row)
}

// LastIdentityVersion returns the most recent version (by st_from) regardless of st_to.
// Used to get the prior chain token when creating a new version.
func (s *Store) LastIdentityVersion(ctx context.Context, identityID string) (*model.IdentityVersion, error) {
	row := s.QueryRow(ctx, `
		SELECT version_id,identity_id,vt_from,vt_to,st_from,st_to,recorded_by,record_reason,
		  legal_name,display_name,contact_email,contact_phone,chain_token
		FROM identity_version
		WHERE identity_id=?
		ORDER BY st_from DESC LIMIT 1`, identityID)
	return scanIdentityVersion(row)
}

// PriorIdentityVersion returns the version with the highest st_from strictly
// before the given st_from value (i.e. the version that preceded this one).
// Returns errNotFound if there is no prior version (genesis).
func (s *Store) PriorIdentityVersion(ctx context.Context, identityID string, beforeStFrom time.Time) (*model.IdentityVersion, error) {
	row := s.QueryRow(ctx, `
		SELECT version_id,identity_id,vt_from,vt_to,st_from,st_to,recorded_by,record_reason,
		  legal_name,display_name,contact_email,contact_phone,chain_token
		FROM identity_version
		WHERE identity_id=? AND st_from < ?
		ORDER BY st_from DESC LIMIT 1`, identityID, dbstore.NewTimestamp(beforeStFrom))
	return scanIdentityVersion(row)
}

func scanIdentityVersion(row *sql.Row) (*model.IdentityVersion, error) {
	var v model.IdentityVersion
	var vtTo, stTo, displayName, email, phone sql.NullString
	var vtFrom, stFrom string
	if err := row.Scan(
		&v.VersionID, &v.IdentityID,
		&vtFrom, &vtTo, &stFrom, &stTo,
		&v.RecordedBy, &v.RecordReason,
		&v.LegalName, &displayName, &email, &phone, &v.ChainToken,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("identity_version %w", errNotFound)
		}
		return nil, err
	}
	v.VtFrom, _ = dbstore.ParseTimestamp(vtFrom)
	v.StFrom, _ = dbstore.ParseTimestamp(stFrom)
	v.VtTo = dbstore.NullableTimestamp(vtTo)
	v.StTo = dbstore.NullableTimestamp(stTo)
	v.DisplayName = displayName.String
	v.Contact.Email = email.String
	v.Contact.Phone = phone.String
	return &v, nil
}

// InsertIdentityAddress inserts an identity-address link.
func (s *Store) InsertIdentityAddress(ctx context.Context, la *model.IdentityAddress) error {
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return insertIdentityAddress(ctx, tx, la, s.Dialect().Rebind)
	})
}

func insertIdentityAddress(ctx context.Context, tx *sql.Tx, la *model.IdentityAddress, rebind func(string) string) error {
	_, err := tx.ExecContext(ctx, rebind(`
		INSERT INTO identity_address
		  (link_id,identity_id,address_id,vt_from,vt_to,st_from,st_to,
		   recorded_by,record_reason,role,is_jurisdiction_active)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`),
		la.LinkID, la.IdentityID, la.AddressID,
		dbstore.NewTimestamp(la.VtFrom), dbstore.TimestampPtr(la.VtTo), dbstore.NewTimestamp(la.StFrom), dbstore.TimestampPtr(la.StTo),
		la.RecordedBy, la.RecordReason,
		string(la.Role), boolInt(la.IsJurisdictionActive),
	)
	return err
}

// CloseIdentityAddress sets vt_to and st_to on an identity-address link.
func (s *Store) CloseIdentityAddress(ctx context.Context, linkID string, vtTo, stTo time.Time) error {
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, s.Dialect().Rebind(
			`UPDATE identity_address SET vt_to=?, st_to=? WHERE link_id=?`),
			dbstore.NewTimestamp(vtTo), dbstore.NewTimestamp(stTo), linkID)
		return err
	})
}

// CurrentPrimaryAddress returns the current primary address link for an identity.
func (s *Store) CurrentPrimaryAddress(ctx context.Context, identityID string) (*model.IdentityAddress, error) {
	row := s.QueryRow(ctx, `
		SELECT link_id,identity_id,address_id,vt_from,vt_to,st_from,st_to,
		  recorded_by,record_reason,role,is_jurisdiction_active
		FROM identity_address
		WHERE identity_id=? AND role='PRIMARY' AND vt_to IS NULL AND st_to IS NULL
		LIMIT 1`, identityID)
	return scanIdentityAddress(row)
}

// CurrentAddresses returns all current identity address links.
func (s *Store) CurrentAddresses(ctx context.Context, identityID string) ([]*model.IdentityAddress, error) {
	rows, err := s.Query(ctx, `
		SELECT link_id,identity_id,address_id,vt_from,vt_to,st_from,st_to,
		  recorded_by,record_reason,role,is_jurisdiction_active
		FROM identity_address
		WHERE identity_id=? AND vt_to IS NULL AND st_to IS NULL`, identityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var links []*model.IdentityAddress
	for rows.Next() {
		la, err := scanIdentityAddressRow(rows)
		if err != nil {
			return nil, err
		}
		links = append(links, la)
	}
	return links, rows.Err()
}

// SecondaryAddressExists reports whether identity has a current secondary address for the given address_id.
func (s *Store) SecondaryAddressExists(ctx context.Context, identityID, addressID string) (bool, error) {
	var count int
	err := s.QueryRow(ctx, `
		SELECT COUNT(*) FROM identity_address
		WHERE identity_id=? AND address_id=? AND role='SECONDARY' AND vt_to IS NULL AND st_to IS NULL`,
		identityID, addressID).Scan(&count)
	return count > 0, err
}

// KYCRecordExistsForJurisdiction reports whether any KYC record exists for the identity/jurisdiction pair.
func (s *Store) KYCRecordExistsForJurisdiction(ctx context.Context, identityID, jurisdictionCode string) (bool, error) {
	var count int
	err := s.QueryRow(ctx, `
		SELECT COUNT(*) FROM kyc_record
		WHERE identity_id=? AND jurisdiction_code=?`,
		identityID, jurisdictionCode).Scan(&count)
	return count > 0, err
}

func scanIdentityAddress(row *sql.Row) (*model.IdentityAddress, error) {
	var la model.IdentityAddress
	var vtTo, stTo sql.NullString
	var vtFrom, stFrom string
	var isJurisdictionActive int
	if err := row.Scan(
		&la.LinkID, &la.IdentityID, &la.AddressID,
		&vtFrom, &vtTo, &stFrom, &stTo,
		&la.RecordedBy, &la.RecordReason,
		&la.Role, &isJurisdictionActive,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("identity_address %w", errNotFound)
		}
		return nil, err
	}
	la.VtFrom, _ = dbstore.ParseTimestamp(vtFrom)
	la.StFrom, _ = dbstore.ParseTimestamp(stFrom)
	la.VtTo = dbstore.NullableTimestamp(vtTo)
	la.StTo = dbstore.NullableTimestamp(stTo)
	la.IsJurisdictionActive = isJurisdictionActive != 0
	return &la, nil
}

func scanIdentityAddressRow(rows *sql.Rows) (*model.IdentityAddress, error) {
	var la model.IdentityAddress
	var vtTo, stTo sql.NullString
	var vtFrom, stFrom string
	var isJurisdictionActive int
	if err := rows.Scan(
		&la.LinkID, &la.IdentityID, &la.AddressID,
		&vtFrom, &vtTo, &stFrom, &stTo,
		&la.RecordedBy, &la.RecordReason,
		&la.Role, &isJurisdictionActive,
	); err != nil {
		return nil, err
	}
	la.VtFrom, _ = dbstore.ParseTimestamp(vtFrom)
	la.StFrom, _ = dbstore.ParseTimestamp(stFrom)
	la.VtTo = dbstore.NullableTimestamp(vtTo)
	la.StTo = dbstore.NullableTimestamp(stTo)
	la.IsJurisdictionActive = isJurisdictionActive != 0
	return &la, nil
}

// InsertIdentityRiskVersion inserts a new risk version.
func (s *Store) InsertIdentityRiskVersion(ctx context.Context, v *model.IdentityRiskVersion) error {
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, s.Dialect().Rebind(`
			INSERT INTO identity_risk_version
			  (risk_version_id,identity_id,vt_from,vt_to,st_from,st_to,
			   recorded_by,record_reason,risk_classification,classification_basis,review_source,chain_token)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`),
			v.RiskVersionID, v.IdentityID,
			dbstore.NewTimestamp(v.VtFrom), dbstore.TimestampPtr(v.VtTo), dbstore.NewTimestamp(v.StFrom), dbstore.TimestampPtr(v.StTo),
			v.RecordedBy, v.RecordReason,
			string(v.RiskClassification), v.ClassificationBasis,
			dbstore.NullStr(v.ReviewSource), v.ChainToken,
		)
		return err
	})
}

// CloseIdentityRiskVersion closes the current risk version.
func (s *Store) CloseIdentityRiskVersion(ctx context.Context, riskVersionID string, stTo time.Time) error {
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, s.Dialect().Rebind(
			`UPDATE identity_risk_version SET st_to=? WHERE risk_version_id=?`),
			dbstore.NewTimestamp(stTo), riskVersionID)
		return err
	})
}

// CurrentIdentityRiskVersion returns the current risk classification for an identity.
func (s *Store) CurrentIdentityRiskVersion(ctx context.Context, identityID string) (*model.IdentityRiskVersion, error) {
	row := s.QueryRow(ctx, `
		SELECT risk_version_id,identity_id,vt_from,vt_to,st_from,st_to,
		  recorded_by,record_reason,risk_classification,classification_basis,review_source,chain_token
		FROM identity_risk_version
		WHERE identity_id=? AND vt_to IS NULL AND st_to IS NULL
		ORDER BY st_from DESC LIMIT 1`, identityID)
	var v model.IdentityRiskVersion
	var vtTo, stTo, reviewSource sql.NullString
	var vtFrom, stFrom string
	if err := row.Scan(
		&v.RiskVersionID, &v.IdentityID,
		&vtFrom, &vtTo, &stFrom, &stTo,
		&v.RecordedBy, &v.RecordReason,
		&v.RiskClassification, &v.ClassificationBasis, &reviewSource, &v.ChainToken,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("identity_risk_version %w", errNotFound)
		}
		return nil, err
	}
	v.VtFrom, _ = dbstore.ParseTimestamp(vtFrom)
	v.StFrom, _ = dbstore.ParseTimestamp(stFrom)
	v.VtTo = dbstore.NullableTimestamp(vtTo)
	v.StTo = dbstore.NullableTimestamp(stTo)
	v.ReviewSource = reviewSource.String
	return &v, nil
}

// InsertKYCRecord inserts a new KYC review record.
func (s *Store) InsertKYCRecord(ctx context.Context, r *model.KYCRecord) error {
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return insertKYCRecord(ctx, tx, r, s.Dialect().Rebind)
	})
}

func insertKYCRecord(ctx context.Context, tx *sql.Tx, r *model.KYCRecord, rebind func(string) string) error {
	_, err := tx.ExecContext(ctx, rebind(`
		INSERT INTO kyc_record
		  (kyc_record_id,identity_id,jurisdiction_code,rule_set_id,review_type,
		   trigger_event_id,initiated_at,completed_at,outcome,outcome_reason,
		   verification_level,review_method,reviewer_id,next_review_due,notes,st_from)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`),
		r.KYCRecordID, r.IdentityID, r.JurisdictionCode, r.RuleSetID, string(r.ReviewType),
		dbstore.NullStr(r.TriggerEventID), dbstore.NewTimestamp(r.InitiatedAt), dbstore.TimestampPtr(r.CompletedAt),
		string(r.Outcome), dbstore.NullStr(r.OutcomeReason), dbstore.NullStr(r.VerificationLevel),
		string(r.ReviewMethod), dbstore.NullStr(r.ReviewerID), dbstore.TimestampPtr(r.NextReviewDue),
		dbstore.NullStr(r.Notes), dbstore.NewTimestamp(r.StFrom),
	)
	return err
}

// CompleteKYCRecord updates the outcome fields when a review completes.
func (s *Store) CompleteKYCRecord(ctx context.Context, id string, outcome model.KYCOutcome,
	reason, level string, completedAt time.Time, nextDue *time.Time) error {
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, s.Dialect().Rebind(`
			UPDATE kyc_record SET outcome=?,outcome_reason=?,verification_level=?,
			  completed_at=?,next_review_due=?
			WHERE kyc_record_id=?`),
			string(outcome), dbstore.NullStr(reason), dbstore.NullStr(level),
			dbstore.NewTimestamp(completedAt), dbstore.TimestampPtr(nextDue), id)
		return err
	})
}

// LatestKYCRecord returns the most recently initiated KYC record for a given
// identity and jurisdiction.
func (s *Store) LatestKYCRecord(ctx context.Context, identityID, jurisdictionCode string) (*model.KYCRecord, error) {
	row := s.QueryRow(ctx, `
		SELECT kyc_record_id,identity_id,jurisdiction_code,rule_set_id,review_type,
		  trigger_event_id,initiated_at,completed_at,outcome,outcome_reason,
		  verification_level,review_method,reviewer_id,next_review_due,notes,st_from
		FROM kyc_record
		WHERE identity_id=? AND jurisdiction_code=?
		ORDER BY initiated_at DESC LIMIT 1`, identityID, jurisdictionCode)
	return scanKYCRecord(row)
}

// LatestKYCRecordsByIdentity returns the latest KYC record per jurisdiction for an identity.
func (s *Store) LatestKYCRecordsByIdentity(ctx context.Context, identityID string) ([]*model.KYCRecord, error) {
	rows, err := s.Query(ctx, `
		SELECT kyc_record_id,identity_id,jurisdiction_code,rule_set_id,review_type,
		  trigger_event_id,initiated_at,completed_at,outcome,outcome_reason,
		  verification_level,review_method,reviewer_id,next_review_due,notes,st_from
		FROM kyc_record r
		WHERE identity_id=?
		  AND NOT EXISTS (
		    SELECT 1 FROM kyc_record r2
		    WHERE r2.identity_id=r.identity_id
		      AND r2.jurisdiction_code=r.jurisdiction_code
		      AND r2.initiated_at>r.initiated_at
		  )
		ORDER BY jurisdiction_code`, identityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.KYCRecord
	for rows.Next() {
		var r model.KYCRecord
		var triggerID, completedAt, outcomeReason, verificationLevel sql.NullString
		var reviewerID, nextReviewDue, notes sql.NullString
		var initiatedAt, stFrom string
		if err := rows.Scan(
			&r.KYCRecordID, &r.IdentityID, &r.JurisdictionCode, &r.RuleSetID, &r.ReviewType,
			&triggerID, &initiatedAt, &completedAt, &r.Outcome, &outcomeReason,
			&verificationLevel, &r.ReviewMethod, &reviewerID, &nextReviewDue, &notes, &stFrom,
		); err != nil {
			return nil, err
		}
		r.InitiatedAt, _ = dbstore.ParseTimestamp(initiatedAt)
		r.StFrom, _ = dbstore.ParseTimestamp(stFrom)
		r.TriggerEventID = triggerID.String
		r.CompletedAt = dbstore.NullableTimestamp(completedAt)
		r.OutcomeReason = outcomeReason.String
		r.VerificationLevel = verificationLevel.String
		r.ReviewerID = reviewerID.String
		r.NextReviewDue = dbstore.NullableTimestamp(nextReviewDue)
		r.Notes = notes.String
		out = append(out, &r)
	}
	return out, rows.Err()
}

func scanKYCRecord(row *sql.Row) (*model.KYCRecord, error) {
	var r model.KYCRecord
	var triggerID, completedAt, outcomeReason, verificationLevel sql.NullString
	var reviewerID, nextReviewDue, notes sql.NullString
	var initiatedAt, stFrom string
	if err := row.Scan(
		&r.KYCRecordID, &r.IdentityID, &r.JurisdictionCode, &r.RuleSetID, &r.ReviewType,
		&triggerID, &initiatedAt, &completedAt, &r.Outcome, &outcomeReason,
		&verificationLevel, &r.ReviewMethod, &reviewerID, &nextReviewDue, &notes, &stFrom,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("kyc_record %w", errNotFound)
		}
		return nil, err
	}
	r.InitiatedAt, _ = dbstore.ParseTimestamp(initiatedAt)
	r.StFrom, _ = dbstore.ParseTimestamp(stFrom)
	r.TriggerEventID = triggerID.String
	r.CompletedAt = dbstore.NullableTimestamp(completedAt)
	r.OutcomeReason = outcomeReason.String
	r.VerificationLevel = verificationLevel.String
	r.ReviewerID = reviewerID.String
	r.NextReviewDue = dbstore.NullableTimestamp(nextReviewDue)
	r.Notes = notes.String
	return &r, nil
}

// InsertKYCCheck inserts a KYC check record.
func (s *Store) InsertKYCCheck(ctx context.Context, c *model.KYCCheck) error {
	return s.WithTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, s.Dialect().Rebind(`
			INSERT INTO kyc_check
			  (check_id,kyc_record_id,requirement_id,check_type,provider,
			   provider_reference,outcome,outcome_detail,performed_at,st_from)
			VALUES (?,?,?,?,?,?,?,?,?,?)`),
			c.CheckID, c.KYCRecordID, c.RequirementID, string(c.CheckType),
			dbstore.NullStr(c.Provider), dbstore.NullStr(c.ProviderReference),
			string(c.Outcome), dbstore.NullStr(c.OutcomeDetail),
			dbstore.TimestampPtr(c.PerformedAt), dbstore.NewTimestamp(c.StFrom),
		)
		return err
	})
}
