package auth

// Passkeys (WebAuthn) = Fortify passkeys: daftar di Settings › Security, login tanpa password di halaman login.
// Passkey dengan user verification sudah multi-faktor, jadi login passkey melewati challenge TOTP.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"draftcms-lite/internal/web"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

// waUser = adapter webauthn.User. User handle = UUID user (stabil; email bisa berubah).
type waUser struct {
	id, email, name string
	creds           []webauthn.Credential
}

func (u *waUser) WebAuthnID() []byte                         { return []byte(u.id) }
func (u *waUser) WebAuthnName() string                       { return u.email }
func (u *waUser) WebAuthnDisplayName() string                { return u.name }
func (u *waUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

func loadWAUser(a *web.App, id string) (*waUser, error) {
	u := &waUser{id: id}
	if err := a.DB.QueryRow(`SELECT email,name FROM users WHERE id=?`, id).Scan(&u.email, &u.name); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(`SELECT credential FROM passkeys WHERE user_id=?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		var c webauthn.Credential
		if rows.Scan(&raw) == nil && json.Unmarshal([]byte(raw), &c) == nil {
			u.creds = append(u.creds, c)
		}
	}
	return u, rows.Err()
}

// relyingParty: RP ID = host APP_URL, origin harus persis APP_URL (http://localhost diizinkan browser sebagai secure context).
func relyingParty() (*webauthn.WebAuthn, error) {
	origin := strings.TrimRight(os.Getenv("APP_URL"), "/")
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" {
		return nil, errors.New("APP_URL must be set (e.g. https://cms.example.com) to use passkeys")
	}
	name := os.Getenv("APP_NAME")
	if name == "" {
		name = "Draft CMS"
	}
	return webauthn.New(&webauthn.Config{RPID: u.Hostname(), RPDisplayName: name, RPOrigins: []string{origin}})
}

// Session ceremony: challenge disimpan server-side (cache, 5 menit), browser hanya memegang token acak di cookie.
const waCookie = "wa_session"

func saveCeremony(a *web.App, w http.ResponseWriter, s *webauthn.SessionData) {
	tok := web.Token()
	j, _ := json.Marshal(s)
	cacheSet(a, "wa:"+tok, string(j), 5*time.Minute)
	http.SetCookie(w, &http.Cookie{Name: waCookie, Value: tok, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 300, Secure: secure()})
}

func takeCeremony(a *web.App, w http.ResponseWriter, r *http.Request) (webauthn.SessionData, error) {
	var s webauthn.SessionData
	c, err := r.Cookie(waCookie)
	if err != nil {
		return s, errors.New("Passkey request expired, please try again.")
	}
	http.SetCookie(w, &http.Cookie{Name: waCookie, Path: "/", MaxAge: -1})
	v, ok := cachePull(a, "wa:"+c.Value) // sekali pakai: challenge tidak bisa di-replay
	if !ok || json.Unmarshal([]byte(v), &s) != nil {
		return s, errors.New("Passkey request expired, please try again.")
	}
	return s, nil
}

func secure() bool { return strings.HasPrefix(os.Getenv("APP_URL"), "https") }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func jsonErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// beginRegistration: discoverable credential (resident key) + user verification wajib; passkey yang sudah ada dikecualikan.
func beginRegistration(a *web.App, w http.ResponseWriter, userID string) {
	rp, err := relyingParty()
	if err != nil {
		jsonErr(w, 500, err.Error())
		return
	}
	u, err := loadWAUser(a, userID)
	if err != nil {
		jsonErr(w, 500, err.Error())
		return
	}
	excl := []protocol.CredentialDescriptor{}
	for _, c := range u.creds {
		excl = append(excl, c.Descriptor())
	}
	opts, sess, err := rp.BeginRegistration(u,
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{ResidentKey: protocol.ResidentKeyRequirementRequired, RequireResidentKey: protocol.ResidentKeyRequired(), UserVerification: protocol.VerificationRequired}),
		webauthn.WithExclusions(excl))
	if err != nil {
		jsonErr(w, 500, err.Error())
		return
	}
	saveCeremony(a, w, sess)
	writeJSON(w, 200, opts)
}

// finishRegistration: body = credential.toJSON() dari browser; nama passkey lewat query ?name=.
func finishRegistration(a *web.App, w http.ResponseWriter, r *http.Request, userID string) (string, error) {
	sess, err := takeCeremony(a, w, r)
	if err != nil {
		return "", err
	}
	rp, err := relyingParty()
	if err != nil {
		return "", err
	}
	u, err := loadWAUser(a, userID)
	if err != nil {
		return "", err
	}
	cred, err := rp.FinishRegistration(u, sess, r)
	if err != nil {
		return "", errors.New("Passkey could not be verified.")
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		name = "Passkey"
	}
	if len(name) > 255 {
		name = name[:255]
	}
	j, _ := json.Marshal(cred)
	_, err = a.DB.Exec(`INSERT INTO passkeys(user_id,name,credential_id,credential,created_at,updated_at) VALUES(?,?,?,?,?,?)`,
		userID, name, base64.RawURLEncoding.EncodeToString(cred.ID), string(j), web.Now(), web.Now())
	return name, err
}

func beginLogin(a *web.App, w http.ResponseWriter) {
	rp, err := relyingParty()
	if err != nil {
		jsonErr(w, 500, err.Error())
		return
	}
	opts, sess, err := rp.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		jsonErr(w, 500, err.Error())
		return
	}
	saveCeremony(a, w, sess)
	writeJSON(w, 200, opts)
}

// finishLogin: verifikasi assertion, perbarui sign count/flags, tolak authenticator yang terindikasi kloning.
func finishLogin(a *web.App, w http.ResponseWriter, r *http.Request) (string, error) {
	fail := errors.New("Passkey sign-in failed.")
	sess, err := takeCeremony(a, w, r)
	if err != nil {
		return "", err
	}
	rp, err := relyingParty()
	if err != nil {
		return "", err
	}
	user, cred, err := rp.FinishPasskeyLogin(func(_, userHandle []byte) (webauthn.User, error) {
		return loadWAUser(a, string(userHandle))
	}, sess, r)
	if err != nil {
		return "", fail
	}
	if cred.Authenticator.CloneWarning {
		return "", errors.New("This passkey looks cloned and was rejected. Remove it and register it again.")
	}
	id := base64.RawURLEncoding.EncodeToString(cred.ID)
	j, _ := json.Marshal(cred)
	a.DB.Exec(`UPDATE passkeys SET credential=?,last_used_at=?,updated_at=? WHERE credential_id=?`, string(j), web.Now(), web.Now(), id)
	return user.(*waUser).id, nil
}
