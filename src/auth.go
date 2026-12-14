package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"
)

// Only the private listener can extend a session after sign-in.
const sessionSeconds = 15

func allow(list string) map[string]bool {
	out := map[string]bool{}
	for _, s := range strings.Split(list, ",") {
		s = strings.TrimSpace(s)
		if !validSub(s) {
			return nil
		}
		out[s] = true
	}
	return out
}
func validSub(s string) bool {
	if s == "" || len(s) > 255 || s == "*" {
		return false
	}
	for _, c := range s {
		if c < 33 || c > 126 || c == ',' {
			return false
		}
	}
	return true
}
func cookie(r *http.Request, k string) string {
	c, err := r.Cookie("__Host-" + k)
	if err != nil {
		return ""
	}
	return c.Value
}
func set(w http.ResponseWriter, k, v string, age int) {
	http.SetCookie(w, &http.Cookie{Name: "__Host-" + k, Value: v, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: age})
}
func (a *app) session(r *http.Request) (sub, csrf string, err error) {
	err = a.db.QueryRowContext(r.Context(), "SELECT sub,csrf FROM session WHERE id=? AND issuer=? AND expires>unixepoch()", cookie(r, "sid"), a.issuer).Scan(&sub, &csrf)
	return
}

func (a *app) authorize(w http.ResponseWriter, r *http.Request) {
	sub, csrf, err := a.session(r)
	if err != nil {
		if r.Method != "GET" || r.URL.Path == "/library" || strings.HasPrefix(r.URL.Path, "/library/") || strings.HasPrefix(r.URL.Path, "/static/") {
			fail(w, 401)
			return
		}
		if r.URL.Path == "/signin" {
			a.landing(w)
		} else {
			http.Redirect(w, r, "/signin", 303)
		}
		return
	}
	if !a.allowed[sub] {
		fail(w, 403)
		return
	}
	a.manage(w, r, sub, csrf)
}

// The public origin keeps the secret in an HttpOnly cookie. Only its digest
// crosses to the private listener, which binds the ticket to this browser.
func binding(secret string) string {
	digest := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(digest[:])
}
func startLogin(w http.ResponseWriter, r *http.Request) {
	secret := rand.Text()
	set(w, "login", secret, 60)
	send(w, map[string]string{"binding": binding(secret)})
}
func (a *app) login(w http.ResponseWriter, r *http.Request) {
	secret := cookie(r, "login")
	if secret == "" || r.ParseForm() != nil || len(r.PostForm["ticket"]) != 1 {
		fail(w, 403)
		return
	}
	var login string
	now := time.Now().Unix()
	err := a.db.QueryRow("DELETE FROM ticket WHERE id=? AND binding=? AND expires>? RETURNING login", r.PostForm.Get("ticket"), binding(secret), now).Scan(&login)
	if err != nil || !a.allowed[login] {
		fail(w, 403)
		return
	}
	id := rand.Text()
	if _, err = a.db.Exec("INSERT INTO session VALUES(?,?,?,?,?)", id, a.issuer, login, rand.Text(), now+sessionSeconds); err != nil {
		fail(w, 500)
		return
	}
	set(w, "login", "", -1)
	set(w, "sid", id, 28800)
	w.WriteHeader(http.StatusNoContent)
}
