package model

import "time"

// Address is shared reference infrastructure that provides both a physical
// location and the mechanism by which a jurisdiction is assigned. It is
// bi-temporal: changes are versioned, never overwritten.
type Address struct {
	AddressID        ID          `json:"address_id"`
	BiTemporalRecord             // vt_from, vt_to, st_from, st_to, recorded_by, record_reason
	AddressType      AddressType `json:"address_type"`
	Line1            string      `json:"line_1"`                   // first line of the street address
	Line2            string      `json:"line_2,omitempty"`          // second line (optional)
	Line3            string      `json:"line_3,omitempty"`          // third line (optional)
	City             string      `json:"city"`                      // city or town
	Region           string      `json:"region,omitempty"`          // state, county, or province (optional)
	PostalCode       string      `json:"postal_code,omitempty"`     // postal or ZIP code (optional)
	Country          string      `json:"country"`          // ISO-3166-1 Alpha-2
	JurisdictionCode string      `json:"jurisdiction_code"` // e.g. "GB", "GB:SCT"
	IsVerified       bool        `json:"is_verified"`               // true if the address has been verified
	VerifiedAt       *time.Time  `json:"verified_at,omitempty"`     // when verification was completed
	VerifiedBy       string      `json:"verified_by,omitempty"`     // identifier of the verifier
	ChainToken       string      `json:"chain_token,omitempty"` // signed chain hash
}

// ContactDetails holds communication information for an identity version.
type ContactDetails struct {
	Email string `json:"email,omitempty"` // primary contact email address
	Phone string `json:"phone,omitempty"` // primary contact phone number, E.164 format
}

// Identity is the immutable core record of a legal person or entity.
// All mutable attributes are in IdentityVersion and related bi-temporal records.
type Identity struct {
	IdentityID   ID           `json:"identity_id"`
	IdentityType IdentityType `json:"identity_type"` // immutable
	CreatedAt    time.Time    `json:"created_at"`
	CreatedBy    ID           `json:"created_by"`
}

// IdentityVersion is a bi-temporal record of mutable identity attributes.
// Every change to legal_name or contact details creates a new version.
//
// Any change to legal_name MUST trigger a KYC review via the Trigger Engine.
type IdentityVersion struct {
	VersionID   ID             `json:"version_id"`
	IdentityID  ID             `json:"identity_id"`
	BiTemporalRecord            // vt/st time axes + audit
	LegalName   string         `json:"legal_name"`
	DisplayName string         `json:"display_name,omitempty"`
	Contact     ContactDetails `json:"contact_details"`
	ChainToken  string         `json:"chain_token"` // tamper-evident chain
}

// IdentityRiskVersion is a bi-temporal record of an identity's AML risk
// classification. Independently versioned from name/address changes.
type IdentityRiskVersion struct {
	RiskVersionID      ID                 `json:"risk_version_id"`
	IdentityID         ID                 `json:"identity_id"`
	BiTemporalRecord                      // vt/st time axes + audit
	RiskClassification  RiskClassification `json:"risk_classification"`        // AML risk rating assigned at this version
	ClassificationBasis string             `json:"classification_basis"`        // free-text basis for the classification (e.g. "Account opening default")
	ReviewSource        string             `json:"review_source,omitempty"`     // source of the review that produced this classification (optional)
	ChainToken         string             `json:"chain_token"`
}

// TaxIdentifier is a bi-temporal record of a per-jurisdiction tax identifier
// for an identity (e.g. NI number, UTR, EIN, LEI).
type TaxIdentifier struct {
	TaxID            ID                `json:"tax_id"`
	IdentityID       ID                `json:"identity_id"`
	BiTemporalRecord                   // vt/st time axes + audit
	JurisdictionCode string            `json:"jurisdiction_code"` // jurisdiction for which this identifier is valid (e.g. "GB")
	IdentifierType   TaxIdentifierType `json:"identifier_type"`   // NI, UTR, EIN, LEI, etc.
	IdentifierValue  string            `json:"identifier_value"`  // raw identifier value in the issuer's format
	IsPrimary        bool              `json:"is_primary"`        // true if this is the primary tax identifier for the jurisdiction
}

// IdentityAddress is a bi-temporal link between an identity and an address,
// recording the role (PRIMARY / SECONDARY) and whether the jurisdiction is active.
//
// Invariants:
//   - Exactly one current IdentityAddress per identity with role = PRIMARY.
//   - An address must first exist as SECONDARY before being promoted to PRIMARY.
//   - CORRESPONDENCE type addresses always have IsJurisdictionActive = false.
type IdentityAddress struct {
	LinkID               ID          `json:"link_id"`
	IdentityID           ID          `json:"identity_id"`
	AddressID            ID          `json:"address_id"`
	BiTemporalRecord                 // vt/st time axes + audit
	Role                 AddressRole `json:"role"`
	IsJurisdictionActive bool        `json:"is_jurisdiction_active"`
}
