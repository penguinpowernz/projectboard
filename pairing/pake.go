// Package pairing holds the phone pairing PAKE.
//
// PAKE library choice: filippo.io/cpace (CPace over ristretto255, BSD-3-Clause).
// It is unreleased (pseudo-version from 2021) and marked experimental, and
// follows an old CPace draft, which is fine while both ends are this codebase.
// It has no key confirmation: callers must exchange HMAC tags over the derived
// key and bind the TLS certificate fingerprint through the context's ad field.
// Fallback if it ever has to go: github.com/schollz/pake/v3 (MIT, maintained).
package pairing

import "filippo.io/cpace"

// AssociatedDataPrefix starts the associated data both ends feed the PAKE.
const AssociatedDataPrefix = "projectboard-pair-v1"

// AssociatedData is "projectboard-pair-v1" || fingerprint, where fingerprint
// is the lowercase hex SHA-256 of the desktop's TLS leaf certificate.
func AssociatedData(certFingerprint string) string {
	return AssociatedDataPrefix + certFingerprint
}

// Context builds the CPace context for a pairing run. The phone is party A,
// the desktop party B, and certFingerprint binds the exchange to the TLS cert.
func Context(certFingerprint string) *cpace.ContextInfo {
	return cpace.NewContextInfo("phone", "desktop", []byte(certFingerprint))
}
