package main

import (
	"context"
	"crypto/rand"
	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"net/http"
	"strings"
	"time"
)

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
func (a *app) config(ctx context.Context) (*oidc.Provider, *oauth2.Config, error) {
	p, e := oidc.NewProvider(ctx, a.issuer)
	if e != nil {
		return nil, nil, e
	}
	return p, &oauth2.Config{ClientID: a.clientID, ClientSecret: a.secret, RedirectURL: a.public + "/callback", Scopes: []string{"openid"}, Endpoint: p.Endpoint()}, nil
}
func (a *app) authorize(w http.ResponseWriter, r *http.Request) {
	var sub, csrf string
	err := a.db.QueryRow("SELECT sub,csrf FROM session WHERE id=? AND issuer=? AND expires>?", cookie(r, "sid"), a.issuer, time.Now().Unix()).Scan(&sub, &csrf)
	if err != nil {
		if r.Method != "GET" || r.URL.Path == "/library" || strings.HasPrefix(r.URL.Path, "/static/") {
			fail(w, 401)
			return
		}
		if r.URL.Path == "/signin" {
			a.landing(w, 200, "")
			return
		}
		if r.URL.Path != "/login" {
			http.Redirect(w, r, "/signin", 303)
			return
		}
		ctx := oidc.ClientContext(r.Context(), a.client)
		_, c, e := a.config(ctx)
		if e != nil {
			a.landing(w, 503, "")
			return
		}
		id, state, nonce, v := rand.Text(), rand.Text(), rand.Text(), oauth2.GenerateVerifier()
		if _, e = a.db.Exec("INSERT INTO login VALUES(?,?,?,?,?)", id, state, nonce, v, time.Now().Unix()+300); e != nil {
			fail(w, 500)
			return
		}
		set(w, "login", id, 300)
		http.Redirect(w, r, c.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(v)), 302)
		return
	}
	if !a.allowed[sub] {
		a.landing(w, 403, sub)
		return
	}
	a.manage(w, r, sub, csrf)
}
func (a *app) callback(w http.ResponseWriter, r *http.Request) {
	var nonce, v string
	q := r.URL.Query()
	err := a.db.QueryRow("DELETE FROM login WHERE id=? AND state=? AND expires>? RETURNING nonce,verifier", cookie(r, "login"), q.Get("state"), time.Now().Unix()).Scan(&nonce, &v)
	if err != nil || q.Get("code") == "" {
		fail(w, 403)
		return
	}
	set(w, "login", "", -1)
	ctx := oidc.ClientContext(r.Context(), a.client)
	p, c, e := a.config(ctx)
	if e != nil {
		a.landing(w, 503, "")
		return
	}
	token, e := c.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(v))
	if e != nil {
		fail(w, 403)
		return
	}
	raw, _ := token.Extra("id_token").(string)
	t, e := p.VerifierContext(ctx, &oidc.Config{ClientID: a.clientID}).Verify(ctx, raw)
	if e != nil || t.Nonce != nonce || !validSub(t.Subject) {
		fail(w, 403)
		return
	}
	id := rand.Text()
	if _, e = a.db.Exec("INSERT INTO session VALUES(?,?,?,?,?)", id, a.issuer, t.Subject, rand.Text(), time.Now().Unix()+28800); e != nil {
		fail(w, 500)
		return
	}
	set(w, "sid", id, 28800)
	http.Redirect(w, r, "/", 303)
}
