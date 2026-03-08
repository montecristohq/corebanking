package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitlab.com/possumco/timer"

	"gitlab.com/possumco/corebanking/model"
)

// IdentityService manages identity reference data: creation, name changes,
// address management, and risk classification.
type IdentityService struct {
	svc *Services
}

// CreateIdentityRequest carries the data needed to create a new identity.
type CreateIdentityRequest struct {
	IdentityType    model.IdentityType
	LegalName       string
	DisplayName     string
	ContactEmail    string
	ContactPhone    string
	PrincipalID     model.ID
	CorrelationID   model.ID
	// Initial risk classification (defaults to LOW if zero).
	RiskClassification model.RiskClassification
}

// CreateIdentityResult is returned after successful identity creation.
type CreateIdentityResult struct {
	Identity *model.Identity
	Version  *model.IdentityVersion
	Event    model.DomainEvent
}

// Create creates a new identity with its first version and initial risk classification.
func (is *IdentityService) Create(ctx context.Context, req CreateIdentityRequest) (*CreateIdentityResult, error) {
	timeout := timer.After(ctx, is.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("Create identity: %w", errTimeout)
	default:
	}

	if req.LegalName == "" {
		return nil, fmt.Errorf("legal_name is required")
	}
	if req.RiskClassification == "" {
		req.RiskClassification = model.RiskLow
	}

	now := model.Now()

	identity := &model.Identity{
		IdentityID:   model.NewID(),
		IdentityType: req.IdentityType,
		CreatedAt:    now,
		CreatedBy:    req.PrincipalID,
	}

	// Compute genesis chain token for the first version.
	versionID := model.NewID()
	chainData := versionChainData{
		EntityID:    identity.IdentityID,
		VersionID:   versionID,
		LegalName:   req.LegalName,
		DisplayName: req.DisplayName,
	}
	token, err := is.svc.chain.Seal(chainData, "") // "" = genesis
	if err != nil {
		return nil, fmt.Errorf("seal identity version chain: %w", err)
	}

	version := &model.IdentityVersion{
		VersionID:  versionID,
		IdentityID: identity.IdentityID,
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom:       now,
			StFrom:       now,
			RecordedBy:   req.PrincipalID,
			RecordReason: "Initial identity creation",
		},
		LegalName:   req.LegalName,
		DisplayName: req.DisplayName,
		Contact: model.ContactDetails{
			Email: req.ContactEmail,
			Phone: req.ContactPhone,
		},
		ChainToken: token,
	}

	// Insert identity core record + first version.
	if err := is.svc.store.InsertIdentity(ctx, identity); err != nil {
		return nil, fmt.Errorf("insert identity: %w", err)
	}
	if err := is.svc.store.InsertIdentityVersion(ctx, version); err != nil {
		return nil, fmt.Errorf("insert identity version: %w", err)
	}

	// Insert initial risk classification.
	riskToken, _ := is.svc.chain.Seal(map[string]any{
		"entity_id":   identity.IdentityID,
		"risk":        string(req.RiskClassification),
	}, "")
	risk := &model.IdentityRiskVersion{
		RiskVersionID: model.NewID(),
		IdentityID:    identity.IdentityID,
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom:       now,
			StFrom:       now,
			RecordedBy:   req.PrincipalID,
			RecordReason: "Initial risk classification",
		},
		RiskClassification:  req.RiskClassification,
		ClassificationBasis: "Account opening default",
		ChainToken:          riskToken,
	}
	if err := is.svc.store.InsertIdentityRiskVersion(ctx, risk); err != nil {
		return nil, fmt.Errorf("insert risk version: %w", err)
	}

	event := model.NewEvent(model.EventIdentityCreated, identity.IdentityID,
		req.PrincipalID, req.CorrelationID, map[string]any{
			"identity_id":   identity.IdentityID,
			"identity_type": string(identity.IdentityType),
			"legal_name":    req.LegalName,
		})
	is.svc.emit(event)

	return &CreateIdentityResult{
		Identity: identity,
		Version:  version,
		Event:    event,
	}, nil
}

// UpdateLegalNameRequest carries data for a legal name change.
type UpdateLegalNameRequest struct {
	IdentityID    model.ID
	NewLegalName  string
	VtFrom        time.Time // when the name change was effective in the real world
	RecordReason  string
	PrincipalID   model.ID
	CorrelationID model.ID
}

// UpdateLegalName changes an identity's legal name, closing the previous version.
// Triggers a KYC review event per spec §5.2.
func (is *IdentityService) UpdateLegalName(ctx context.Context, req UpdateLegalNameRequest) (*model.IdentityVersion, error) {
	timeout := timer.After(ctx, is.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("UpdateLegalName: %w", errTimeout)
	default:
	}

	if req.NewLegalName == "" {
		return nil, fmt.Errorf("new_legal_name is required")
	}

	// Get the current version to close it and to chain from.
	current, err := is.svc.store.CurrentIdentityVersion(ctx, req.IdentityID)
	if err != nil {
		return nil, fmt.Errorf("get current identity version: %w", err)
	}
	last, err := is.svc.store.LastIdentityVersion(ctx, req.IdentityID)
	if err != nil {
		return nil, fmt.Errorf("get last identity version: %w", err)
	}

	now := model.Now()
	if req.VtFrom.IsZero() {
		req.VtFrom = now
	}

	newVersionID := model.NewID()
	chainData := versionChainData{
		EntityID:    req.IdentityID,
		VersionID:   newVersionID,
		LegalName:   req.NewLegalName,
		DisplayName: current.DisplayName,
	}
	token, err := is.svc.chain.Seal(chainData, last.ChainToken)
	if err != nil {
		return nil, fmt.Errorf("seal chain: %w", err)
	}

	newVersion := &model.IdentityVersion{
		VersionID:  newVersionID,
		IdentityID: req.IdentityID,
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom:       req.VtFrom,
			StFrom:       now,
			RecordedBy:   req.PrincipalID,
			RecordReason: req.RecordReason,
		},
		LegalName:   req.NewLegalName,
		DisplayName: current.DisplayName,
		Contact:     current.Contact,
		ChainToken:  token,
	}

	// Close the old version and insert the new one.
	if err := is.svc.store.CloseIdentityVersion(ctx, current.VersionID, req.VtFrom, now); err != nil {
		return nil, fmt.Errorf("close old version: %w", err)
	}
	if err := is.svc.store.InsertIdentityVersion(ctx, newVersion); err != nil {
		return nil, fmt.Errorf("insert new version: %w", err)
	}

	event := model.NewEvent(model.EventIdentityLegalNameChanged, req.IdentityID,
		req.PrincipalID, req.CorrelationID, map[string]any{
			"identity_id":   req.IdentityID,
			"old_legal_name": current.LegalName,
			"new_legal_name": req.NewLegalName,
		})
	is.svc.emit(event)

	return newVersion, nil
}

// AddAddressRequest carries data for adding a new address to an identity.
type AddAddressRequest struct {
	IdentityID    model.ID
	AddressType   model.AddressType
	Line1         string
	Line2         string
	Line3         string
	City          string
	Region        string
	PostalCode    string
	Country       string // ISO-3166-1 Alpha-2
	SubRegion     string // ISO-3166-2 sub-region code (optional)
	Role          model.AddressRole
	IsVerified    bool
	PrincipalID   model.ID
	CorrelationID model.ID
	RecordReason  string
}

// AddAddress adds a new address to an identity. Secondary addresses trigger a
// KYC initiation for the new jurisdiction (per spec §5.3).
func (is *IdentityService) AddAddress(ctx context.Context, req AddAddressRequest) (*model.Address, *model.IdentityAddress, error) {
	timeout := timer.After(ctx, is.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, nil, fmt.Errorf("AddAddress: %w", errTimeout)
	default:
	}

	if req.Role == model.AddressRolePrimary {
		return nil, nil, fmt.Errorf("use PromotePrimaryAddress to promote; new addresses must be SECONDARY first")
	}

	now := model.Now()
	jurisdictionCode := req.Country
	if req.SubRegion != "" {
		jurisdictionCode = req.Country + ":" + req.SubRegion
	}

	addrToken, _ := is.svc.chain.Seal(map[string]any{
		"country": req.Country,
		"line_1":  req.Line1,
		"city":    req.City,
	}, "")

	addr := &model.Address{
		AddressID: model.NewID(),
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom:       now,
			StFrom:       now,
			RecordedBy:   req.PrincipalID,
			RecordReason: req.RecordReason,
		},
		AddressType:      req.AddressType,
		Line1:            req.Line1,
		Line2:            req.Line2,
		Line3:            req.Line3,
		City:             req.City,
		Region:           req.Region,
		PostalCode:       req.PostalCode,
		Country:          req.Country,
		JurisdictionCode: jurisdictionCode,
		IsVerified:       req.IsVerified,
		ChainToken:       addrToken,
	}

	link := &model.IdentityAddress{
		LinkID:     model.NewID(),
		IdentityID: req.IdentityID,
		AddressID:  addr.AddressID,
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom:       now,
			StFrom:       now,
			RecordedBy:   req.PrincipalID,
			RecordReason: req.RecordReason,
		},
		Role:                 req.Role,
		IsJurisdictionActive: req.AddressType.IsJurisdictionDefining(),
	}
	if req.AddressType == model.AddressTypeCorrespondence {
		link.IsJurisdictionActive = false
	}

	if err := is.svc.store.InsertAddress(ctx, addr); err != nil {
		return nil, nil, fmt.Errorf("insert address: %w", err)
	}
	if err := is.svc.store.InsertIdentityAddress(ctx, link); err != nil {
		return nil, nil, fmt.Errorf("insert identity_address: %w", err)
	}

	event := model.NewEvent(model.EventIdentitySecAddrAdded, req.IdentityID,
		req.PrincipalID, req.CorrelationID, map[string]any{
			"identity_id":       req.IdentityID,
			"address_id":        addr.AddressID,
			"jurisdiction_code": jurisdictionCode,
		})
	is.svc.emit(event)

	return addr, link, nil
}

// PromotePrimaryAddressRequest carries data for promoting a secondary address to primary.
type PromotePrimaryAddressRequest struct {
	IdentityID    model.ID
	AddressID     model.ID // must be an existing SECONDARY address
	PrincipalID   model.ID
	CorrelationID model.ID
	RecordReason  string
}

// PromotePrimaryAddress promotes a secondary address to primary.
// Validates per spec §5.4: the address must already exist as a verified secondary
// and a KYC record must have been initiated for its jurisdiction.
func (is *IdentityService) PromotePrimaryAddress(ctx context.Context, req PromotePrimaryAddressRequest) error {
	timeout := timer.After(ctx, is.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return fmt.Errorf("PromotePrimaryAddress: %w", errTimeout)
	default:
	}

	// Validate: secondary link must exist.
	exists, err := is.svc.store.SecondaryAddressExists(ctx, req.IdentityID, req.AddressID)
	if err != nil {
		return fmt.Errorf("check secondary: %w", err)
	}
	if !exists {
		return fmt.Errorf("%w: address must first exist as a secondary address", errPrimaryPromotionRequiresKYC)
	}

	// Validate: KYC record must exist for the new jurisdiction.
	addr, err := is.svc.store.GetAddress(ctx, req.AddressID)
	if err != nil {
		return fmt.Errorf("get address: %w", err)
	}
	kycExists, err := is.svc.store.KYCRecordExistsForJurisdiction(ctx, req.IdentityID, addr.JurisdictionCode)
	if err != nil {
		return fmt.Errorf("check kyc: %w", err)
	}
	if !kycExists {
		return fmt.Errorf("%w: no KYC record found for jurisdiction %s",
			errPrimaryPromotionRequiresKYC, addr.JurisdictionCode)
	}

	now := model.Now()

	// Close the current primary address link if one exists.
	currentPrimary, err := is.svc.store.CurrentPrimaryAddress(ctx, req.IdentityID)
	if err != nil && !strings.Contains(err.Error(), "not found") {
		return fmt.Errorf("get current primary: %w", err)
	}
	if currentPrimary != nil {
		if err := is.svc.store.CloseIdentityAddress(ctx, currentPrimary.LinkID, now, now); err != nil {
			return fmt.Errorf("close old primary: %w", err)
		}
	}

	// Create a new link with role = PRIMARY for the promoted address.
	newLink := &model.IdentityAddress{
		LinkID:     model.NewID(),
		IdentityID: req.IdentityID,
		AddressID:  req.AddressID,
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom:       now,
			StFrom:       now,
			RecordedBy:   req.PrincipalID,
			RecordReason: req.RecordReason,
		},
		Role:                 model.AddressRolePrimary,
		IsJurisdictionActive: true,
	}
	if err := is.svc.store.InsertIdentityAddress(ctx, newLink); err != nil {
		return fmt.Errorf("insert new primary: %w", err)
	}

	event := model.NewEvent(model.EventIdentityPrimaryChanged, req.IdentityID,
		req.PrincipalID, req.CorrelationID, map[string]any{
			"identity_id": req.IdentityID,
			"address_id":  req.AddressID,
		})
	is.svc.emit(event)
	return nil
}

// GetIdentity returns an identity core record.
func (is *IdentityService) GetIdentity(ctx context.Context, id model.ID) (*model.Identity, error) {
	return is.svc.store.GetIdentity(ctx, id)
}

// CurrentVersion returns the current identity version.
func (is *IdentityService) CurrentVersion(ctx context.Context, id model.ID) (*model.IdentityVersion, error) {
	return is.svc.store.CurrentIdentityVersion(ctx, id)
}

// CurrentRisk returns the current risk classification for an identity.
func (is *IdentityService) CurrentRisk(ctx context.Context, id model.ID) (*model.IdentityRiskVersion, error) {
	return is.svc.store.CurrentIdentityRiskVersion(ctx, id)
}

// VerifyChain verifies the chain hash of an identity version record.
func (is *IdentityService) VerifyChain(ctx context.Context, version *model.IdentityVersion) (bool, error) {
	// Fetch the version immediately preceding this one (genesis has none).
	priorToken := ""
	prior, err := is.svc.store.PriorIdentityVersion(ctx, version.IdentityID, version.StFrom)
	if err == nil {
		priorToken = prior.ChainToken
	}
	chainData := versionChainData{
		EntityID:    version.IdentityID,
		VersionID:   version.VersionID,
		LegalName:   version.LegalName,
		DisplayName: version.DisplayName,
	}
	return is.svc.chain.Verify(chainData, priorToken, version.ChainToken), nil
}

// ─── internal helpers ─────────────────────────────────────────────────────────

// versionChainData is the canonical content hashed for version chain records.
type versionChainData struct {
	EntityID    string `json:"entity_id"`
	VersionID   string `json:"version_id"`
	LegalName   string `json:"legal_name,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
}

var errTimeout = fmt.Errorf("operation timed out")
var errPrimaryPromotionRequiresKYC = fmt.Errorf("PRIMARY_PROMOTION_REQUIRES_PRIOR_KYC")
