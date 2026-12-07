package auth

// Two-factor (TOTP, RFC 6238) = Fortify twoFactorAuthentication(confirm: true, confirmPassword: true).
// Secret disimpan terenkripsi AES-256-GCM dengan APP_KEY; recovery code disimpan sebagai hash SHA-256 (sekali pakai).

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"draftcms-lite/internal/web"

	"rsc.io/qr"
)

const totpStep = 30

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

/* ---------- TOTP ---------- */

func totpAt(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	h := hmac.New(sha1.New, secret)
	h.Write(msg[:])
	sum := h.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1_000_000)
}

// matchTOTP: window ±1 step (toleransi jam HP), dibandingkan constant-time. Mengembalikan step yang cocok.
func matchTOTP(secret []byte, code string, now time.Time) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != 6 {
		return 0, false
	}
	cur := now.Unix() / totpStep
	for d := int64(-1); d <= 1; d++ {
		if subtle.ConstantTimeCompare([]byte(totpAt(secret, cur+d)), []byte(code)) == 1 {
			return cur + d, true
		}
	}
	return 0, false
}

func randBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

/* ---------- enkripsi secret (APP_KEY) ---------- */

func appKey() ([]byte, error) {
	k, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(os.Getenv("APP_KEY"), "base64:"))
	if err != nil || len(k) != 32 {
		return nil, errors.New("APP_KEY must be set to 32 random bytes, base64 encoded (generate with: openssl rand -base64 32)")
	}
	return k, nil
}

func encrypt(plain string) (string, error) {
	k, err := appKey()
	if err != nil {
		return "", err
	}
	blk, _ := aes.NewCipher(k)
	gcm, _ := cipher.NewGCM(blk)
	nonce := make([]byte, gcm.NonceSize())
	rand.Read(nonce)
	return base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(plain), nil)), nil
}

func decrypt(enc string) (string, error) {
	k, err := appKey()
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	blk, _ := aes.NewCipher(k)
	gcm, _ := cipher.NewGCM(blk)
	if err != nil || len(raw) < gcm.NonceSize() {
		return "", errors.New("invalid two-factor secret")
	}
	out, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	return string(out), err
}

/* ---------- recovery codes ---------- */

func hashCode(c string) string {
	s := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(c))))
	return hex.EncodeToString(s[:])
}

// newRecoveryCodes: 8 kode "xxxxx-xxxxx"; plaintext ditampilkan sekali, yang disimpan hanya hash-nya.
func newRecoveryCodes() (plain []string, stored string) {
	hashes := []string{}
	for range 8 {
		b := make([]byte, 5)
		rand.Read(b)
		h := hex.EncodeToString(b)
		c := h[:5] + "-" + h[5:]
		plain, hashes = append(plain, c), append(hashes, hashCode(c))
	}
	j, _ := json.Marshal(hashes)
	return plain, string(j)
}

/* ---------- cache table (pending login, anti-replay, ceremony WebAuthn) ---------- */

func cacheSet(a *web.App, key, val string, ttl time.Duration) {
	a.DB.Exec(`REPLACE INTO cache(cache.key,value,expiration) VALUES(?,?,?)`, key, val, time.Now().Add(ttl).Unix())
}

func cacheGet(a *web.App, key string) (string, bool) {
	var v string
	err := a.DB.QueryRow(`SELECT value FROM cache WHERE cache.key=? AND expiration>?`, key, time.Now().Unix()).Scan(&v)
	return v, err == nil
}

func cacheDel(a *web.App, key string) { a.DB.Exec(`DELETE FROM cache WHERE cache.key=?`, key) }

// cachePull = get + delete (nilai sekali pakai).
func cachePull(a *web.App, key string) (string, bool) {
	v, ok := cacheGet(a, key)
	if ok {
		cacheDel(a, key)
	}
	return v, ok
}

/* ---------- state user ---------- */

type twoFactor struct {
	Secret    sql.NullString
	Codes     sql.NullString
	Confirmed sql.NullString
}

func loadTwoFactor(a *web.App, userID string) twoFactor {
	var t twoFactor
	a.DB.QueryRow(`SELECT two_factor_secret,two_factor_recovery_codes,two_factor_confirmed_at FROM users WHERE id=?`, userID).Scan(&t.Secret, &t.Codes, &t.Confirmed)
	return t
}

func (t twoFactor) secret() ([]byte, error) {
	s, err := decrypt(t.Secret.String)
	if err != nil {
		return nil, err
	}
	return b32.DecodeString(s)
}

// verifyTOTP: kode valid + belum pernah dipakai (anti-replay: step harus lebih baru dari step terakhir yang diterima).
func verifyTOTP(a *web.App, userID string, t twoFactor, code string) bool {
	sec, err := t.secret()
	if err != nil {
		return false
	}
	step, ok := matchTOTP(sec, code, time.Now())
	if !ok {
		return false
	}
	if last, found := cacheGet(a, "totp:last:"+userID); found {
		if n, _ := strconv.ParseInt(last, 10, 64); step <= n {
			return false
		}
	}
	cacheSet(a, "totp:last:"+userID, strconv.FormatInt(step, 10), 3*totpStep*time.Second)
	return true
}

// useRecoveryCode: cocokkan hash, hapus kode yang dipakai.
func useRecoveryCode(a *web.App, userID string, t twoFactor, code string) bool {
	var hashes []string
	json.Unmarshal([]byte(t.Codes.String), &hashes)
	h := hashCode(code)
	for i, x := range hashes {
		if subtle.ConstantTimeCompare([]byte(x), []byte(h)) == 1 {
			rest, _ := json.Marshal(append(hashes[:i:i], hashes[i+1:]...))
			a.DB.Exec(`UPDATE users SET two_factor_recovery_codes=?,updated_at=? WHERE id=?`, string(rest), web.Now(), userID)
			return true
		}
	}
	return false
}

// otpauthQR: URI untuk aplikasi authenticator + QR PNG (data URI) untuk halaman setup.
func otpauthQR(email, secretB32 string) (uri, img string) {
	issuer := os.Getenv("APP_NAME")
	if issuer == "" {
		issuer = "Draft CMS"
	}
	uri = "otpauth://totp/" + url.PathEscape(issuer+":"+email) + "?" + url.Values{"secret": {secretB32}, "issuer": {issuer}}.Encode()
	code, err := qr.Encode(uri, qr.M)
	if err != nil {
		return uri, ""
	}
	code.Scale = 8 // PNG() memperbesar per modul + quiet zone; Image() milik rsc.io/qr mengabaikan Scale (QR jadi kecil di pojok)
	return uri, "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG())
}
