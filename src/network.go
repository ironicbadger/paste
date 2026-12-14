package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"tailscale.com/tsnet"
)

// Only this tsnet listener can mint sign-in tickets. Never trust proxy headers.
func (a *app) serveProbe(ts *tsnet.Server) {
	for {
		ln, err := ts.ListenTLS("tcp", ":443")
		if err == nil {
			domains := ts.CertDomains()
			lc, e := ts.LocalClient()
			if len(domains) > 0 && e == nil {
				a.probe.Store("https://" + strings.TrimSuffix(domains[0], "."))
				err = server(a.probeHandler(func(ctx context.Context, addr string) (identity, bool) {
					peer, err := lc.WhoIs(ctx, addr)
					if err != nil || peer == nil || peer.Node == nil {
						return identity{}, false
					}
					if peer.Node.IsTagged() || peer.Node.Sharer != 0 || peer.UserProfile == nil || peer.UserProfile.ID == 0 || peer.UserProfile.ID != peer.Node.User || !validSub(peer.UserProfile.LoginName) {
						return identity{}, false
					}
					user := identity{photo: peer.UserProfile.ProfilePicURL, login: peer.UserProfile.LoginName, id: int64(peer.UserProfile.ID)}
					if parts := strings.Fields(peer.UserProfile.DisplayName); len(parts) > 0 && !strings.Contains(parts[0], "@") {
						user.name = parts[0]
					}
					return user, true
				})).Serve(ln)
				a.probe.Store("")
			}
			ln.Close()
		}
		log.Printf("Tailscale status check unavailable (%v), retrying in one minute", err)
		time.Sleep(time.Minute)
	}
}

type identity struct {
	login, name, photo string
	id                 int64
}

// Only the authenticated editor can load pictures, from known avatar hosts.
const avatarSources = "https://lh3.googleusercontent.com https://avatars.githubusercontent.com https://www.gravatar.com https://secure.gravatar.com https://gravatar.com"

func profilePhoto(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Scheme != "https" {
		return ""
	}
	for _, origin := range strings.Fields(avatarSources) {
		if "https://"+u.Host == origin {
			return u.String()
		}
	}
	return ""
}

func (a *app) probeHandler(known func(context.Context, string) (identity, bool)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.URL.Path != "/presence" && r.URL.Path != "/ticket" && r.URL.Path != "/renew") || r.Header.Get("Origin") != a.public {
			fail(w, 404)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Access-Control-Allow-Origin", a.public)
		if r.Method == "OPTIONS" {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
			w.Header().Set("Access-Control-Allow-Private-Network", "true")
			w.WriteHeader(204)
			return
		}
		user, ok := known(r.Context(), r.RemoteAddr)
		if !ok || user.id == 0 {
			fail(w, http.StatusUnauthorized)
			return
		}
		if !a.allowed[user.login] {
			fail(w, 403)
			return
		}
		if r.Method == "GET" && r.URL.Path == "/presence" {
			var mismatch bool
			err := a.db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM identity_pin WHERE login=? AND user_id<>?)", user.login, user.id).Scan(&mismatch)
			if err != nil || mismatch {
				fail(w, 403)
				return
			}
			send(w, map[string]string{"name": user.name})
			return
		}
		if r.Method != "POST" || r.URL.Path == "/presence" {
			fail(w, 405)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 256)
		if r.ParseForm() != nil {
			fail(w, 400)
			return
		}
		if r.URL.Path == "/renew" {
			// A random session-specific token identifies the session but cannot
			// read or change pastes without the public origin's HttpOnly cookie.
			now := time.Now().Unix()
			result, err := a.db.Exec(`UPDATE session SET expires=? WHERE issuer=? AND sub=? AND csrf=? AND expires>?
                AND EXISTS(SELECT 1 FROM identity_pin WHERE login=? AND user_id=?)`,
				now+sessionSeconds, a.issuer, user.login, r.PostForm.Get("token"), now, user.login, user.id)
			if err != nil {
				fail(w, 500)
				return
			}
			if n, err := result.RowsAffected(); err != nil || n != 1 {
				fail(w, 403)
				return
			}
			if r.PostForm.Get("profile") == "1" {
				send(w, map[string]string{"name": user.name, "photo": profilePhoto(user.photo)})
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		binding := r.PostForm.Get("binding")
		if b, err := hex.DecodeString(binding); err != nil || len(b) != 32 {
			fail(w, 400)
			return
		}
		// A recycled login name must never inherit someone else's library.
		if _, err := a.db.Exec("INSERT INTO identity_pin VALUES(?,?) ON CONFLICT(login) DO NOTHING", user.login, user.id); err != nil {
			fail(w, 500)
			return
		}
		var pinned int64
		if err := a.db.QueryRow("SELECT user_id FROM identity_pin WHERE login=?", user.login).Scan(&pinned); err != nil || pinned != user.id {
			fail(w, 403)
			return
		}
		ticket := rand.Text()
		if _, err := a.db.Exec("INSERT INTO ticket VALUES(?,?,?,?)", ticket, binding, user.login, time.Now().Unix()+30); err != nil {
			fail(w, 500)
			return
		}
		send(w, map[string]string{"ticket": ticket})
	})
}
func (a *app) allowProbe(w http.ResponseWriter) string {
	probe, _ := a.probe.Load().(string)
	h := w.Header()
	if probe != "" {
		h.Set("Content-Security-Policy", strings.Replace(h.Get("Content-Security-Policy"), "connect-src 'self'", "connect-src 'self' "+probe, 1))
	}
	return probe
}
func (a *app) landing(w http.ResponseWriter) {
	probe := a.allowProbe(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	render(w, "landing.html", struct{ Probe string }{probe})
}
