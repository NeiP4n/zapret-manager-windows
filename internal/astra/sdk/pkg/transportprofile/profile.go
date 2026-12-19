// Package transportprofile defines the versioned transport requirement profile.
// It maps each row of the stage A network-conditions registry to one transport
// requirement, normative reference, expected wire view, budget and fallback.
// The profile is versioned separately so techniques can be replaced without
// changing the rest of the protocol.
package transportprofile

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

// Module and Version identify this profile independently of the transport
// packages. Specification: docs/transport-profile-0.1.0-draft.md.
const (
	Module  = "astra.transport-profile"
	Version = "0.1.0-draft"
)

// Mode states how the requirement affects the wire.
type Mode string

const (
	// Standard keeps ordinary client/OS behavior with no extra wire bytes.
	Standard Mode = "standard"
	// Optional enables a feature only by explicit caller choice.
	Optional Mode = "optional"
	// Enforce requires a fail-closed or bounded local behavior.
	Enforce Mode = "enforce"
	// Forbid lists a technique that must not be added.
	Forbid Mode = "forbid"
)

// Requirement is one row of registry 1.0 turned into a transport requirement.
type Requirement struct {
	ConditionID string `json:"condition_id"` // A01..A30 in docs/network-conditions-v1.md
	Title       string `json:"title"`
	Mode        Mode   `json:"mode"`
	Requirement string `json:"requirement"` // what the implementation does
	Norm        string `json:"norm"`        // RFC or common implementation practice
	Wire        string `json:"wire"`        // view next to an ordinary client connection
	Budget      string `json:"budget"`      // unusual bytes/operations per connection and limit
	Fallback    string `json:"fallback"`    // behavior when the previous step fails
	Risk        string `json:"risk"`        // fingerprint or applicability risk
}

// Forbidden describes a technique that must not be used to avoid a
// characteristic fingerprint.
type Forbidden struct {
	ID     string `json:"id"`
	Rule   string `json:"rule"`
	Reason string `json:"reason"`
	Norm   string `json:"norm"`
}

// MinRequestRecordBytes is the measured ordinary HTTP request record size. The
// first padded band begins at this ordinary zone, not above it.
const MinRequestRecordBytes = 155

// HelloBand is one allowed request-record size range [Min, Max). Adjacent
// ranges overlap so a request in the ordinary zone can land near 155 bytes or
// above 512 bytes, and consecutive sizes cannot be mistaken for one boundary.
type HelloBand struct {
	Min int
	Max int
}

// HelloBands are the allowed overlapping request-record bands. Their upper
// bounds are the fixed buckets reported by HelloBuckets.
var HelloBands = []HelloBand{
	{Min: 155, Max: 512},
	{Min: 256, Max: 1024},
	{Min: 512, Max: 1600},
	{Min: 1024, Max: 2048},
	{Min: 1600, Max: 4096},
	{Min: 2048, Max: 8192},
	{Min: 4096, Max: 16384},
}

// HelloBuckets is the fixed set of upper bucket boundaries:
// 512, 1024, 1600, 2048, 4096, 8192 and 16384 bytes. A record is padded to a
// random size inside one of the overlapping HelloBands, not to the boundary.
// Padding applies to the HTTP request record after the handshake; the ECH
// ClientHello itself cannot be padded by Go crypto/tls without breaking the
// HPKE AAD/transcript.
var HelloBuckets = []int{512, 1024, 1600, 2048, 4096, 8192, 16384}

// HelloBucket returns the nearest fixed bucket for a measured size, or 0
// when the size exceeds the 16384-byte upper bound.
func HelloBucket(size int) int {
	for _, bucket := range HelloBuckets {
		if size <= bucket {
			return bucket
		}
	}
	return 0
}

// Policy holds the default profile controls. Zero values are never used
// directly; callers start from DefaultPolicy.
type Policy struct {
	ECHMode                    string // "off" or "strict-opt-in"
	AllowPlainFallbackAfterECH bool   // one logged jittered plain retry after ECH rejection
	MaxAttempts                int    // HTTP download attempts
	MaxClientHelloRecordBytes  int    // TLS record payload limit
	ClientHelloBudgetOverBase  int    // allowed bytes over an ordinary client
	AllowPadding               bool   // request record bucket padding only
	AllowBackgroundTraffic     bool   // no keepalive or shaping noise
	HTTP3Automatic             bool   // HTTP/3 is explicit opt-in
	SessionPersistence         bool   // session state is memory-only
	AllowCertificateOverride   bool   // no verification bypass
	RequireVerifiedPublication bool   // output only after SHA-256
}

// DefaultPolicy returns the conservative profile defaults.
// Norms: TLS records: RFC 8446 §5.1; HTTP retry: RFC 9110 §9.2.2;
// ECH strictness and retry: RFC 9849 §6.1.6 (Retry), §8.1.1 (fallback).
func DefaultPolicy() Policy {
	return Policy{
		ECHMode:                    "strict-opt-in",
		AllowPlainFallbackAfterECH: true,
		MaxAttempts:                3,
		MaxClientHelloRecordBytes:  16384,
		ClientHelloBudgetOverBase:  1024,
		AllowPadding:               true,
		AllowBackgroundTraffic:     false,
		HTTP3Automatic:             false,
		SessionPersistence:         false,
		AllowCertificateOverride:   false,
		RequireVerifiedPublication: true,
	}
}

// profileJSON is the external requirement table. Editing a requirement, a
// forbidden rule or the profile version needs no Go source change.
//
//go:embed profile_data.json
var profileJSON []byte

type profileFile struct {
	Module       string        `json:"module"`
	Version      string        `json:"version"`
	Requirements []Requirement `json:"requirements"`
	Forbidden    []Forbidden   `json:"forbidden"`
}

var profileData profileFile

func init() {
	mustLoadProfileData(profileJSON)
}

// mustLoadProfileData panics at startup with the concrete validation reason.
// There is no silent zero value and no lazy fallback.
func mustLoadProfileData(raw []byte) {
	if err := loadProfileData(raw); err != nil {
		panic(fmt.Sprintf("transportprofile: load profile_data.json: %v", err))
	}
}

func parseProfile(raw []byte) (profileFile, error) {
	var f profileFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return profileFile{}, fmt.Errorf("invalid JSON: %w", err)
	}
	if f.Module != Module {
		return profileFile{}, fmt.Errorf("module %q, want %q", f.Module, Module)
	}
	if f.Version != Version {
		return profileFile{}, fmt.Errorf("version %q, want %q", f.Version, Version)
	}
	if len(f.Requirements) != 30 {
		return profileFile{}, fmt.Errorf("requirements=%d, want 30", len(f.Requirements))
	}
	seenReq := make(map[string]bool, len(f.Requirements))
	for i, r := range f.Requirements {
		if r.ConditionID == "" {
			return profileFile{}, fmt.Errorf("requirement[%d]: missing condition_id", i)
		}
		if seenReq[r.ConditionID] {
			return profileFile{}, fmt.Errorf("duplicate requirement id %q", r.ConditionID)
		}
		seenReq[r.ConditionID] = true
		wantID := fmt.Sprintf("A%02d", i+1)
		if r.ConditionID != wantID {
			return profileFile{}, fmt.Errorf("requirement[%d]: missing id %s (got %s)", i, wantID, r.ConditionID)
		}
		for _, field := range []struct{ name, value string }{
			{"title", r.Title}, {"mode", string(r.Mode)}, {"requirement", r.Requirement},
			{"norm", r.Norm}, {"wire", r.Wire}, {"budget", r.Budget},
			{"fallback", r.Fallback}, {"risk", r.Risk},
		} {
			if strings.TrimSpace(field.value) == "" {
				return profileFile{}, fmt.Errorf("requirement %s: empty %s", r.ConditionID, field.name)
			}
		}
		switch r.Mode {
		case Standard, Optional, Enforce, Forbid:
		default:
			return profileFile{}, fmt.Errorf("requirement %s: invalid mode %q", r.ConditionID, r.Mode)
		}
	}
	if len(f.Forbidden) != 10 {
		return profileFile{}, fmt.Errorf("forbidden=%d, want 10", len(f.Forbidden))
	}
	seenForbidden := make(map[string]bool, len(f.Forbidden))
	for i, item := range f.Forbidden {
		if item.ID == "" {
			return profileFile{}, fmt.Errorf("forbidden[%d]: missing id", i)
		}
		if seenForbidden[item.ID] {
			return profileFile{}, fmt.Errorf("duplicate forbidden id %q", item.ID)
		}
		seenForbidden[item.ID] = true
		wantID := fmt.Sprintf("F%02d", i+1)
		if item.ID != wantID {
			return profileFile{}, fmt.Errorf("forbidden[%d]: missing id %s (got %s)", i, wantID, item.ID)
		}
		for _, field := range []struct{ name, value string }{
			{"rule", item.Rule}, {"reason", item.Reason}, {"norm", item.Norm},
		} {
			if strings.TrimSpace(field.value) == "" {
				return profileFile{}, fmt.Errorf("forbidden %s: empty %s", item.ID, field.name)
			}
		}
	}
	return f, nil
}

func loadProfileData(raw []byte) error {
	f, err := parseProfile(raw)
	if err != nil {
		return err
	}
	profileData = f
	return nil
}

// Requirements returns one entry for every registry row A01..A30 loaded from
// profile_data.json at startup.
func Requirements() []Requirement {
	return append([]Requirement(nil), profileData.Requirements...)
}

// ForbiddenTechniques lists what must not be added to avoid a characteristic
// fingerprint, loaded from profile_data.json at startup.
func ForbiddenTechniques() []Forbidden {
	return append([]Forbidden(nil), profileData.Forbidden...)
}
