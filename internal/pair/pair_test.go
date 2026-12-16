// SPDX-License-Identifier: AGPL-3.0-only

package pair

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

// AC2, AC11: the fingerprint is the first 26 base32 characters of sha256(pk),
// or the first 8 for a client before P114.
func TestFingerprint(t *testing.T) {
	pk := base64.StdEncoding.EncodeToString(make([]byte, 32))
	// sha256 of 32 zero bytes starts 66 68 7a ad f8 → base32 MZUHVLPY.
	if got := Fingerprint(pk, LegacyCodeLen); got != "MZUHVLPY" {
		t.Fatalf("Fingerprint(8) = %q", got)
	}
	for _, n := range []int{CodeLen, 0, 25} {
		if got := Fingerprint(pk, n); len(got) != 26 || !strings.HasPrefix(got, "MZUHVLPY") {
			t.Fatalf("Fingerprint(%d) = %q, want 26 characters", n, got)
		}
	}
	// The extension's vector (testdata/vectors.json, wrap.devicePublic).
	if got := Fingerprint("2CRrMk38buHvHfYbs635usloqec6qjQAjMgEL84HHh8=", CodeLen); got != "5RRFQ4ZRRAPXS6LFFB44KGUQAW" {
		t.Fatalf("Fingerprint of the extension's vector = %q", got)
	}
	if got := Group("5RRFQ4ZRRAPXS6LFFB44KGUQAW"); got != "5RRF Q4ZR RAPX S6LF FB44 KGUQ AW" {
		t.Fatalf("Group = %q", got)
	}
	if got := Group("MZUHVLPY"); got != "MZUH VLPY" {
		t.Fatalf("Group(8) = %q", got)
	}
}

func TestValidPublicKey(t *testing.T) {
	ok := base64.StdEncoding.EncodeToString(make([]byte, 32))
	for v, want := range map[string]bool{
		ok: true, "": false, strings.TrimRight(ok, "="): false,
		base64.StdEncoding.EncodeToString(make([]byte, 31)):                   false,
		base64.URLEncoding.EncodeToString([]byte(strings.Repeat("\xff", 32))): false,
	} {
		if ValidPublicKey(v) != want {
			t.Errorf("ValidPublicKey(%q) = %v", v, !want)
		}
	}
}

// EXTENSION_IDS: only the listed extensions get a code, on either redirect.
func TestTargetExtensionIDs(t *testing.T) {
	const mine = "dfaahelcoonagbafcddepbcnlbpelbao"
	s := New(nil, []string{"https://vault.example.com"})
	s.SetExtensionIDs([]string{mine})
	for redirect, ok := range map[string]bool{
		"chrome-extension://" + mine + "/connected.html":              true,
		"https://" + mine + ".chromiumapp.org/cb":                     true,
		"https://vault.example.com/":                                  true,
		"chrome-extension://abcdefghijklmnopabcdefghijklmnop/c.html":  false,
		"https://abcdefghijklmnopabcdefghijklmnop.chromiumapp.org/cb": false,
		"https://x." + mine + ".chromiumapp.org/cb":                   false,
	} {
		if _, err := s.Target(redirect); (err == nil) != ok {
			t.Errorf("Target(%q) err = %v, want ok %v", redirect, err, ok)
		}
	}
}

// AC2, AC3: chromiumapp.org over https, or a web vault origin.
func TestTarget(t *testing.T) {
	s := New(nil, []string{"https://vault.example.com", "http://localhost:5173"})
	for redirect, kind := range map[string]string{
		"https://abc.chromiumapp.org/cb":                                            KindExtension,
		"https://ABC.chromiumapp.org":                                               KindExtension,
		"https://vault.example.com/":                                                KindWeb,
		"https://Vault.example.com/x?y=1":                                           KindWeb,
		"http://localhost:5173/":                                                    KindWeb,
		"http://abc.chromiumapp.org/cb":                                             "",
		"https://chromiumapp.org.evil.com/":                                         "",
		"https://u:p@abc.chromiumapp.org/cb":                                        "",
		"chrome-extension://abcdefghijklmnopabcdefghijklmnop/connected.html?flow=x": KindExtension,
		"chrome-extension://evil/connected.html":                                    "",
		"chrome-extension://abcdefghijklmnopabcdefghijklmnoz/connected.html":        "",
		"chrome-extension://abcdefghijklmnopabcdefghijklmnop:1/connected.html":      "",
		"https://u@vault.example.com/":                                              "",
		"https://vault.example.com.evil/":                                           "",
		"/relative":                                                                 "",
		// The Melaio Vault app (US-P123.2.1 AC2): its own callback only.
		"com.melaio.vault://pair":         KindExtension,
		"com.melaio.vault://pair/":        KindExtension,
		"COM.Melaio.Vault://PAIR/":        KindExtension,
		"com.melaio.vault://evil/":        "",
		"com.melaio.vault://pair:1/":      "",
		"com.melaio.vault://u@pair/":      "",
		"com.melaio.vault://pair/x":       "",
		"com.melaio.vault://pair/?next=1": "",
		"com.evil.vault://pair/":          "",
	} {
		u, err := s.Target(redirect)
		if kind == "" {
			if err == nil {
				t.Errorf("Target(%q) accepted", redirect)
			}
			continue
		}
		if err != nil || s.Kind(u) != kind {
			t.Errorf("Target(%q) = %v, %v; want kind %s", redirect, u, err, kind)
		}
	}
}

// AC8: 10 failures a minute per IP.
func TestLimiter(t *testing.T) {
	now := time.Unix(0, 0)
	l := NewLimiter(func() time.Time { return now })
	for i := 0; i < TokenTries; i++ {
		if l.Blocked("1.2.3.4") {
			t.Fatalf("blocked after %d failures", i)
		}
		l.Fail("1.2.3.4")
	}
	if !l.Blocked("1.2.3.4") || l.Blocked("5.6.7.8") {
		t.Fatal("the limit is per IP")
	}
	now = now.Add(TokenWindow)
	if l.Blocked("1.2.3.4") {
		t.Fatal("still blocked after a minute")
	}
}

// US-SH1.3.2 AC3, AC6: a wrapped key is standard base64 of at most 8192
// characters and at least 61 bytes.
func TestWrappedKeyOK(t *testing.T) {
	ok := base64.StdEncoding.EncodeToString(make([]byte, 61))
	for v, want := range map[string]bool{
		ok: true, "": false, strings.TrimRight(ok, "="): false,
		base64.StdEncoding.EncodeToString(make([]byte, 60)):                   false,
		base64.StdEncoding.EncodeToString(make([]byte, 6144)):                 true,
		base64.StdEncoding.EncodeToString(make([]byte, 6145)):                 false,
		base64.URLEncoding.EncodeToString([]byte(strings.Repeat("\xff", 61))): false,
	} {
		if WrappedKeyOK(v) != want {
			t.Errorf("WrappedKeyOK(%d chars) = %v", len(v), !want)
		}
	}
}

// US-SH1.3.2 AC3: the shape of an approval's keys.
func TestValidWraps(t *testing.T) {
	k := Wrap{OwnerKind: "user", OwnerID: "me", KeyVersion: 1, WrappedKey: "x"}
	many := make([]Wrap, MaxWraps+1)
	for i := range many {
		many[i] = k
	}
	if !ValidWraps([]Wrap{k}) || !ValidWraps(many[:MaxWraps]) || ValidWraps(nil) || ValidWraps(many) {
		t.Fatal("count of keys")
	}
	for _, bad := range []func(*Wrap){
		func(w *Wrap) { w.OwnerKind = "org" },
		func(w *Wrap) { w.OwnerID = "" },
		func(w *Wrap) { w.OwnerID = strings.Repeat("a", 65) },
		func(w *Wrap) { w.KeyVersion = 0 },
		func(w *Wrap) { w.KeyVersion = MaxKeyVersion + 1 },
		func(w *Wrap) { w.WrappedKey = "" },
		func(w *Wrap) { w.WrappedKey = strings.Repeat("A", 8193) },
	} {
		w := k
		bad(&w)
		if ValidWraps([]Wrap{w}) {
			t.Errorf("ValidWraps(%+v) = true", w)
		}
	}
}

// US-SH1.3.2 AC5, US-P116.4.2 AC1: a verifier is 32 bytes; a blob is 61 bytes
// starting 0x01 (vault key) or 0x02 (keyring), and no other version.
func TestValidRecovery(t *testing.T) {
	blob := make([]byte, 61)
	blob[0] = 1
	if !ValidVerifier(base64.StdEncoding.EncodeToString(make([]byte, 32))) || ValidVerifier(base64.StdEncoding.EncodeToString(make([]byte, 31))) ||
		ValidVerifier(base64.RawStdEncoding.EncodeToString(make([]byte, 32))) || ValidVerifier("") {
		t.Fatal("ValidVerifier")
	}
	if !ValidBlob(base64.StdEncoding.EncodeToString(blob)) || ValidBlob(base64.StdEncoding.EncodeToString(blob[:60])) {
		t.Fatal("ValidBlob length")
	}
	for _, version := range []byte{0, 3, 0x7f, 0xff} {
		blob[0] = version
		if ValidBlob(base64.StdEncoding.EncodeToString(blob)) {
			t.Fatalf("ValidBlob took version %d", version)
		}
	}
	blob[0] = 2
	if !ValidBlob(base64.StdEncoding.EncodeToString(blob)) || ValidBlob(base64.StdEncoding.EncodeToString(blob[:60])) ||
		ValidBlob(base64.StdEncoding.EncodeToString(append(blob, 0))) {
		t.Fatal("ValidBlob refused version 2, or took it at another length")
	}
	if !ValidKeyVersion(1) || !ValidKeyVersion(MaxKeyVersion) || ValidKeyVersion(0) || ValidKeyVersion(MaxKeyVersion+1) {
		t.Fatal("ValidKeyVersion")
	}
}

// US-SH1.3.2 AC7 (the entry routes call it in US-SH1.4.1): a waiting browser
// gets ErrNotPaired.
func TestRequirePaired(t *testing.T) {
	if err := (&Caller{UserID: "u", DeviceID: "d", Pending: true}).RequirePaired(); err != ErrNotPaired ||
		err.Error() != "this browser isn't paired yet — unlock the Melaio app to approve it" || err.(*Error).Status != 403 {
		t.Fatalf("pending: %v", err)
	}
	if (&Caller{UserID: "u", DeviceID: "d"}).RequirePaired() != nil || (&Caller{UserID: "u"}).RequirePaired() != nil {
		t.Fatal("an approved browser or the app was refused")
	}
}
