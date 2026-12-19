package ech

import (
	"encoding/binary"
	"errors"
	"strings"

	"golang.org/x/crypto/cryptobyte"
)

var ErrConfigList = errors.New("invalid ECH configuration list")

// ForPublicName returns a private copy of the RFC 9849 entries for the
// operator's expected public name, in server preference order. A valid list
// with no match yields nil, nil. Malformed known entries invalidate the list.
// TLS retains responsibility for cryptographic suitability and acceptance.
func ForPublicName(list []byte, expected string) ([]byte, error) {
	var entries cryptobyte.String
	raw := cryptobyte.String(list)
	if !validDNSName(expected) || strings.HasSuffix(expected, ".") ||
		!raw.ReadUint16LengthPrefixed(&entries) || !raw.Empty() || entries.Empty() {
		return nil, ErrConfigList
	}
	selected := make([]byte, 2, len(list))
	for !entries.Empty() {
		original := entries
		var version uint16
		var body cryptobyte.String
		if !entries.ReadUint16(&version) || !entries.ReadUint16LengthPrefixed(&body) {
			return nil, ErrConfigList
		}
		if version != 0xfe0d {
			continue
		}
		name, ok := configName(body)
		if !ok {
			return nil, ErrConfigList
		}
		if validDNSName(name) && strings.EqualFold(name, expected) {
			selected = append(selected, original[:len(original)-len(entries)]...)
		}
	}
	if len(selected) == 2 {
		return nil, nil
	}
	binary.BigEndian.PutUint16(selected, uint16(len(selected)-2))
	return selected, nil
}

// Parse only the vectors needed for name selection, without decoding keys.
// Retain each matching entry verbatim, including unknown extensions.
func configName(body cryptobyte.String) (string, bool) {
	var key, suites, name, extensions cryptobyte.String
	if !body.Skip(3) || !body.ReadUint16LengthPrefixed(&key) || key.Empty() ||
		!body.ReadUint16LengthPrefixed(&suites) || len(suites) == 0 || len(suites)%4 != 0 ||
		!body.Skip(1) || !body.ReadUint8LengthPrefixed(&name) || name.Empty() ||
		!body.ReadUint16LengthPrefixed(&extensions) || !body.Empty() {
		return "", false
	}
	seen := make(map[uint16]bool)
	for !extensions.Empty() {
		var kind uint16
		var value cryptobyte.String
		if !extensions.ReadUint16(&kind) || seen[kind] || !extensions.ReadUint16LengthPrefixed(&value) {
			return "", false
		}
		seen[kind] = true
	}
	return string(name), true
}
