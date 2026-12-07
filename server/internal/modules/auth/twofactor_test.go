package auth

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestTOTP(t *testing.T) {
	secret := []byte("12345678901234567890") // RFC 6238 Appendix B (SHA-1), 6 digit terakhir
	for ts, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		if got := totpAt(secret, ts/totpStep); got != want {
			t.Fatalf("T=%d: got %s want %s", ts, got, want)
		}
	}
	now := time.Unix(1111111109, 0)
	if _, ok := matchTOTP(secret, "081 804", now); !ok {
		t.Fatal("current step with space should match")
	}
	if _, ok := matchTOTP(secret, totpAt(secret, now.Unix()/totpStep-1), now); !ok {
		t.Fatal("previous step should match (clock drift)")
	}
	if _, ok := matchTOTP(secret, totpAt(secret, now.Unix()/totpStep-2), now); ok {
		t.Fatal("two steps old must not match")
	}
	if _, ok := matchTOTP(secret, "12345", now); ok {
		t.Fatal("short code must not match")
	}
}

func TestEncryptRoundTrip(t *testing.T) {
	t.Setenv("APP_KEY", "")
	if _, err := encrypt("x"); err == nil {
		t.Fatal("missing APP_KEY must error")
	}
	t.Setenv("APP_KEY", "base64:"+base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))
	enc, err := encrypt("JBSWY3DPEHPK3PXP")
	if err != nil || strings.Contains(enc, "JBSWY3DP") {
		t.Fatalf("encrypt: %v %s", err, enc)
	}
	if dec, err := decrypt(enc); err != nil || dec != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("decrypt: %v %s", err, dec)
	}
	if _, err := decrypt(enc[:len(enc)-4] + "AAAA"); err == nil {
		t.Fatal("tampered ciphertext must fail")
	}
}

func TestRecoveryCodes(t *testing.T) {
	plain, stored := newRecoveryCodes()
	var hashes []string
	json.Unmarshal([]byte(stored), &hashes)
	if len(plain) != 8 || len(hashes) != 8 || strings.Contains(stored, plain[0]) {
		t.Fatalf("codes: %v %s", plain, stored)
	}
	if hashCode(" "+strings.ToUpper(plain[3])+" ") != hashes[3] {
		t.Fatal("hash must ignore case/whitespace")
	}
}
