// SPDX-License-Identifier: AGPL-3.0-only

package teams

import "testing"

// The pending list's fingerprint is P114's: 26 base32 characters of
// sha256(publicKey), the vector every client and pair.Fingerprint share.
func TestFingerprintVector(t *testing.T) {
	if got := fingerprint("2CRrMk38buHvHfYbs635usloqec6qjQAjMgEL84HHh8="); got != "5RRFQ4ZRRAPXS6LFFB44KGUQAW" {
		t.Fatalf("fingerprint = %q, want 5RRFQ4ZRRAPXS6LFFB44KGUQAW", got)
	}
}

func TestEndorsementOK(t *testing.T) {
	sig := make([]byte, 0, 88)
	for i := 0; i < 86; i++ {
		sig = append(sig, 'A')
	}
	sig = append(sig, '=', '=')
	if !endorsementOK(string(sig)) {
		t.Error("64 zero bytes in base64 refused")
	}
	for _, bad := range []string{"", "AAAA", "not base64!", string(sig) + "AAAA"} {
		if endorsementOK(bad) {
			t.Errorf("endorsement %q accepted", bad)
		}
	}
}
