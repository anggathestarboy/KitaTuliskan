package auth

// Route 2FA + passkeys: challenge saat login, setup di Settings › Security, login passkey, notifikasi perubahan keamanan.

import (
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"draftcms-lite/internal/mail"
	"draftcms-lite/internal/modules/activitylog"
	"draftcms-lite/internal/web"
)

const (
	pendingCookie  = "2fa_pending"
	maxChallenge   = 5
	securityPath   = "/settings/security"
	recoveryCodesK = "rc:" // + session id: recovery code plaintext, ditampilkan sekali
)

// pending = login yang sudah lolos password dan menunggu kode 2FA. Value cache: "userID:attempts".
func pending(a *web.App, r *http.Request) (tok, userID string, attempts int, ok bool) {
	c, err := r.Cookie(pendingCookie)
	if err != nil {
		return
	}
	v, found := cacheGet(a, "2fa:"+c.Value)
	if !found {
		return
	}
	uid, n, _ := strings.Cut(v, ":")
	attempts, _ = strconv.Atoi(n)
	return c.Value, uid, attempts, true
}

func clearPending(a *web.App, w http.ResponseWriter, tok string) {
	cacheDel(a, "2fa:"+tok)
	http.SetCookie(w, &http.Cookie{Name: pendingCookie, Path: "/", MaxAge: -1})
}

// notify: email ke pemilik akun + activity log untuk setiap perubahan keamanan.
func notify(a *web.App, actorID, userID, action, what string) {
	var name, email string
	a.DB.QueryRow(`SELECT name,email FROM users WHERE id=?`, userID).Scan(&name, &email)
	activitylog.Record(a, actorID, action, "user", userID, what+" for '"+name+"'", nil)
	if email != "" {
		go mail.Send(email, "Security change on your account", "Hi "+name+",\n\n"+what+" on your account.\nIf this wasn't you, reset your password immediately and contact an administrator.")
	}
}

func sessionID(r *http.Request) string {
	if c, err := r.Cookie("session"); err == nil {
		return c.Value
	}
	return ""
}

func registerTwoFactor(mux *http.ServeMux, a *web.App) {
	cp := a.CP
	sec := func(h http.HandlerFunc) http.HandlerFunc { return a.Auth(a.ConfirmPassword(h)) }
	back := func(w http.ResponseWriter, r *http.Request, msg string) {
		if msg != "" {
			web.Flash(w, msg)
		}
		http.Redirect(w, r, securityPath, http.StatusFound)
	}

	/* ---- challenge setelah password ---- */
	mux.HandleFunc("GET "+cp("/two-factor-challenge"), a.Guest(func(w http.ResponseWriter, r *http.Request) {
		if _, _, _, ok := pending(a, r); !ok {
			http.Redirect(w, r, cp("/login"), http.StatusFound)
			return
		}
		a.Render(w, r, "auth/two-factor-challenge.html", map[string]any{"Recovery": r.URL.Query().Has("recovery")})
	}))
	mux.HandleFunc("POST "+cp("/two-factor-challenge"), a.Guest(func(w http.ResponseWriter, r *http.Request) {
		tok, uid, attempts, ok := pending(a, r)
		if !ok {
			web.Flash(w, "Your login session expired. Please log in again.")
			http.Redirect(w, r, cp("/login"), http.StatusFound)
			return
		}
		t := loadTwoFactor(a, uid)
		method := ""
		if code := r.FormValue("code"); code != "" && verifyTOTP(a, uid, t, code) {
			method = "totp"
		} else if rc := r.FormValue("recovery_code"); rc != "" && useRecoveryCode(a, uid, t, rc) {
			method = "recovery"
		}
		if method == "" {
			attempts++
			if attempts >= maxChallenge { // brute force 6 digit: paksa ulang dari password
				clearPending(a, w, tok)
				activitylog.RecordProps(a, "", "login_failed", "user", uid, "Too many two-factor attempts", nil, map[string]any{"ip": activitylog.IP(r)})
				web.Flash(w, "Too many attempts. Please log in again.")
				http.Redirect(w, r, cp("/login"), http.StatusFound)
				return
			}
			cacheSet(a, "2fa:"+tok, uid+":"+strconv.Itoa(attempts), 5*time.Minute)
			w.WriteHeader(http.StatusUnprocessableEntity)
			a.Render(w, r, "auth/two-factor-challenge.html", map[string]any{"Recovery": r.FormValue("recovery_code") != "", "Error": "The provided code was invalid."})
			return
		}
		clearPending(a, w, tok)
		var name string
		a.DB.QueryRow(`SELECT name FROM users WHERE id=?`, uid).Scan(&name)
		a.Login(w, r, uid)
		activitylog.RecordProps(a, uid, "logged_in", "user", uid, name+" logged in", nil, map[string]any{"ip": activitylog.IP(r), "method": method})
		http.Redirect(w, r, cp("/dashboard"), http.StatusFound)
	}))

	/* ---- setup TOTP ---- */
	mux.HandleFunc("POST "+securityPath+"/2fa/enable", sec(func(w http.ResponseWriter, r *http.Request) {
		u := web.CurrentUser(r)
		enc, err := encrypt(b32.EncodeToString(randBytes(20)))
		if err != nil {
			back(w, r, err.Error())
			return
		}
		a.DB.Exec(`UPDATE users SET two_factor_secret=?,two_factor_recovery_codes=NULL,two_factor_confirmed_at=NULL,updated_at=? WHERE id=?`, enc, web.Now(), u.ID)
		back(w, r, "")
	}))
	mux.HandleFunc("POST "+securityPath+"/2fa/confirm", sec(func(w http.ResponseWriter, r *http.Request) {
		u := web.CurrentUser(r)
		t := loadTwoFactor(a, u.ID)
		if !t.Secret.Valid || t.Confirmed.Valid {
			back(w, r, "")
			return
		}
		if !verifyTOTP(a, u.ID, t, r.FormValue("code")) {
			w.WriteHeader(http.StatusUnprocessableEntity)
			securityPage(a, w, r, "The provided two-factor authentication code was invalid.")
			return
		}
		plain, stored := newRecoveryCodes()
		a.DB.Exec(`UPDATE users SET two_factor_recovery_codes=?,two_factor_confirmed_at=?,updated_at=? WHERE id=?`, stored, web.Now(), web.Now(), u.ID)
		cacheSet(a, recoveryCodesK+sessionID(r), strings.Join(plain, "\n"), 10*time.Minute)
		notify(a, u.ID, u.ID, "two_factor_enabled", "Two-factor authentication was enabled")
		back(w, r, "Two-factor authentication enabled.")
	}))
	mux.HandleFunc("POST "+securityPath+"/2fa/recovery-codes", sec(func(w http.ResponseWriter, r *http.Request) {
		u := web.CurrentUser(r)
		if !loadTwoFactor(a, u.ID).Confirmed.Valid {
			back(w, r, "")
			return
		}
		plain, stored := newRecoveryCodes()
		a.DB.Exec(`UPDATE users SET two_factor_recovery_codes=?,updated_at=? WHERE id=?`, stored, web.Now(), u.ID)
		cacheSet(a, recoveryCodesK+sessionID(r), strings.Join(plain, "\n"), 10*time.Minute)
		notify(a, u.ID, u.ID, "two_factor_recovery_regenerated", "Two-factor recovery codes were regenerated")
		back(w, r, "New recovery codes generated. The old codes no longer work.")
	}))
	mux.HandleFunc("POST "+securityPath+"/2fa/disable", sec(func(w http.ResponseWriter, r *http.Request) {
		u := web.CurrentUser(r)
		wasOn := loadTwoFactor(a, u.ID).Confirmed.Valid
		ResetTwoFactor(a, u.ID, false)
		if wasOn {
			notify(a, u.ID, u.ID, "two_factor_disabled", "Two-factor authentication was disabled")
		}
		back(w, r, "Two-factor authentication disabled.")
	}))

	/* ---- passkeys: kelola ---- */
	mux.HandleFunc("POST "+securityPath+"/passkeys/options", sec(func(w http.ResponseWriter, r *http.Request) {
		beginRegistration(a, w, web.CurrentUser(r).ID)
	}))
	mux.HandleFunc("POST "+securityPath+"/passkeys", sec(func(w http.ResponseWriter, r *http.Request) {
		u := web.CurrentUser(r)
		name, err := finishRegistration(a, w, r, u.ID)
		if err != nil {
			jsonErr(w, 422, err.Error())
			return
		}
		notify(a, u.ID, u.ID, "passkey_added", "Passkey '"+name+"' was added")
		web.Flash(w, "Passkey added.")
		writeJSON(w, 200, map[string]string{"redirect": securityPath})
	}))
	mux.HandleFunc("POST "+securityPath+"/passkeys/{id}/rename", sec(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimSpace(r.FormValue("name"))
		if name != "" && len(name) <= 255 {
			a.DB.Exec(`UPDATE passkeys SET name=?,updated_at=? WHERE id=? AND user_id=?`, name, web.Now(), r.PathValue("id"), web.CurrentUser(r).ID)
		}
		back(w, r, "Passkey renamed.")
	}))
	mux.HandleFunc("POST "+securityPath+"/passkeys/{id}/delete", sec(func(w http.ResponseWriter, r *http.Request) {
		u := web.CurrentUser(r)
		var name string
		if a.DB.QueryRow(`SELECT name FROM passkeys WHERE id=? AND user_id=?`, r.PathValue("id"), u.ID).Scan(&name) == nil {
			a.DB.Exec(`DELETE FROM passkeys WHERE id=? AND user_id=?`, r.PathValue("id"), u.ID)
			notify(a, u.ID, u.ID, "passkey_removed", "Passkey '"+name+"' was removed")
		}
		back(w, r, "Passkey removed.")
	}))

	/* ---- passkeys: login tanpa password ---- */
	mux.HandleFunc("POST "+cp("/passkeys/login/options"), a.Guest(func(w http.ResponseWriter, r *http.Request) { beginLogin(a, w) }))
	mux.HandleFunc("POST "+cp("/passkeys/login"), a.Guest(func(w http.ResponseWriter, r *http.Request) {
		uid, err := finishLogin(a, w, r)
		if err != nil {
			activitylog.RecordProps(a, "", "login_failed", "", "", "Failed passkey login", nil, map[string]any{"ip": activitylog.IP(r)})
			jsonErr(w, 422, err.Error())
			return
		}
		var name string
		var banned *string
		a.DB.QueryRow(`SELECT name,banned_at FROM users WHERE id=?`, uid).Scan(&name, &banned)
		if banned != nil {
			jsonErr(w, 403, "Your account has been banned.")
			return
		}
		a.Login(w, r, uid)
		activitylog.RecordProps(a, uid, "logged_in", "user", uid, name+" logged in", nil, map[string]any{"ip": activitylog.IP(r), "method": "passkey"})
		writeJSON(w, 200, map[string]string{"redirect": cp("/dashboard")})
	}))
}

// ResetTwoFactor: matikan TOTP; withPasskeys juga menghapus semua passkey (dipakai reset oleh admin).
func ResetTwoFactor(a *web.App, userID string, withPasskeys bool) {
	a.DB.Exec(`UPDATE users SET two_factor_secret=NULL,two_factor_recovery_codes=NULL,two_factor_confirmed_at=NULL,updated_at=? WHERE id=?`, web.Now(), userID)
	if withPasskeys {
		a.DB.Exec(`DELETE FROM passkeys WHERE user_id=?`, userID)
	}
}

// AdminResetTwoFactor: untuk user yang kehilangan perangkat dan recovery code.
func AdminResetTwoFactor(a *web.App, actorID, userID string) {
	ResetTwoFactor(a, userID, true)
	notify(a, actorID, userID, "two_factor_reset", "Two-factor authentication and passkeys were reset by an administrator")
}

type passkeyRow struct {
	ID, Name, Created, LastUsed string
}

// securityPage = GET /settings/security: status 2FA (off / menunggu konfirmasi / aktif), QR setup, recovery code sekali tampil, daftar passkey.
func securityPage(a *web.App, w http.ResponseWriter, r *http.Request, errMsg string) {
	u := web.CurrentUser(r)
	t := loadTwoFactor(a, u.ID)
	data := map[string]any{"TwoFactor": "off", "PasskeyURL": securityPath + "/passkeys"}
	if errMsg != "" {
		data["Error"] = errMsg
	}
	if t.Secret.Valid {
		data["TwoFactor"] = "on"
		if !t.Confirmed.Valid {
			data["TwoFactor"] = "pending"
			if s, err := decrypt(t.Secret.String); err == nil {
				_, img := otpauthQR(u.Email, s)
				data["SetupKey"], data["QR"] = s, template.URL(img) // data: URI dari kode kita sendiri
			}
		}
	}
	if codes, ok := cachePull(a, recoveryCodesK+sessionID(r)); ok {
		data["RecoveryCodes"] = strings.Split(codes, "\n")
	}
	if _, err := appKey(); err != nil {
		data["KeyError"] = err.Error()
	}
	rows, _ := web.Rows(a.DB, `SELECT id,name,created_at,last_used_at FROM passkeys WHERE user_id=? ORDER BY created_at`, u.ID)
	pks := []passkeyRow{}
	for _, p := range rows {
		s := func(k string) string { v, _ := p[k].(string); return v }
		pks = append(pks, passkeyRow{ID: web.Itoa(web.Int64(p["id"])), Name: s("name"), Created: s("created_at"), LastUsed: s("last_used_at")})
	}
	data["Passkeys"] = pks
	a.Render(w, r, "auth/security.html", data)
}
