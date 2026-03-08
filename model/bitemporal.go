package model

import "time"

// BiTemporalRecord is embedded in every mutable reference-data entity.
// It records both when the fact was true in the real world (valid time)
// and when the system stored it (system time), enabling point-in-time queries
// across both axes.
//
// vt_to = nil means the record is currently valid in the real world.
// st_to = nil means this is the current system view (not yet superseded).
type BiTemporalRecord struct {
	// Valid time — when the fact was true in the real world.
	VtFrom time.Time  `json:"vt_from"`
	VtTo   *time.Time `json:"vt_to,omitempty"`

	// System time — when the system recorded or corrected this view.
	// StFrom is set by the system at insert and is immutable.
	// StTo is set by the system when a new version supersedes this one.
	StFrom time.Time  `json:"st_from"`
	StTo   *time.Time `json:"st_to,omitempty"`

	// Audit fields.
	RecordedBy   ID     `json:"recorded_by"`
	RecordReason string `json:"record_reason"`
}

// IsCurrent reports whether this record is the current real-world, current
// system view — i.e. vt_to IS NULL AND st_to IS NULL.
func (b BiTemporalRecord) IsCurrent() bool {
	return b.VtTo == nil && b.StTo == nil
}

// IsValidAt reports whether this record was valid in the real world at the
// given valid-time instant, as recorded in the current system view.
//
// Filter: vt_from ≤ asOf AND (vt_to IS NULL OR vt_to > asOf) AND st_to IS NULL
func (b BiTemporalRecord) IsValidAt(asOf time.Time) bool {
	if b.StTo != nil {
		return false
	}
	if b.VtFrom.After(asOf) {
		return false
	}
	return b.VtTo == nil || b.VtTo.After(asOf)
}

// AsOfSystem reports whether this record was believed by the system as of the
// given system-time instant (showing the current real-world state at that point).
//
// Filter: st_from ≤ systemAsOf AND (st_to IS NULL OR st_to > systemAsOf) AND vt_to IS NULL
func (b BiTemporalRecord) AsOfSystem(systemAsOf time.Time) bool {
	if b.VtTo != nil {
		return false
	}
	if b.StFrom.After(systemAsOf) {
		return false
	}
	return b.StTo == nil || b.StTo.After(systemAsOf)
}
