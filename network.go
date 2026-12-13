package main

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"tailscale.com/tsnet"
)

// The listener is tailnet-only. It never serves paste data or sets a session.
func (a *app) serveProbe(ts *tsnet.Server) {
	for {
		ln, err := ts.ListenTLS("tcp", ":443")
		if err == nil {
			domains := ts.CertDomains()
			lc, e := ts.LocalClient()
			if len(domains) > 0 && e == nil {
				a.probe.Store("https://" + strings.TrimSuffix(domains[0], "."))
				err = server(a.probeHandler(func(ctx context.Context, addr string) (string, bool) {
					peer, err := lc.WhoIs(ctx, addr)
					if err != nil || peer == nil || peer.Node == nil {
						return "", false
					}
					if len(peer.Node.Tags) == 0 && peer.UserProfile != nil {
						parts := strings.Fields(peer.UserProfile.DisplayName)
						if len(parts) > 0 && !strings.Contains(parts[0], "@") {
							return parts[0], true
						}
					}
					return "", true
				})).Serve(ln)
				a.probe.Store("")
			}
			ln.Close()
		}
		log.Printf("Tailscale status check unavailable (%v), retrying in one minute", err)
		time.Sleep(time.Minute)
	}
}

func (a *app) probeHandler(known func(context.Context, string) (string, bool)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/presence" || r.Header.Get("Origin") != a.public {
			fail(w, 404)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Access-Control-Allow-Origin", a.public)
		if r.Method == "OPTIONS" {
			w.Header().Set("Access-Control-Allow-Methods", "GET")
			w.Header().Set("Access-Control-Allow-Private-Network", "true")
			w.WriteHeader(204)
			return
		}
		if r.Method != "GET" {
			fail(w, 405)
			return
		}
		name, ok := known(r.Context(), r.RemoteAddr)
		if !ok {
			fail(w, 403)
			return
		}
		send(w, map[string]string{"name": name})
	})
}

func (a *app) landing(w http.ResponseWriter, status int, subject string) {
	probe, _ := a.probe.Load().(string)
	h := w.Header()
	if probe != "" {
		h.Set("Content-Security-Policy", strings.Replace(h.Get("Content-Security-Policy"), "connect-src 'self'", "connect-src 'self' "+probe, 1))
	}
	h.Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	render(w, "landing.html", struct {
		Probe, Subject string
		Status         int
	}{probe, subject, status})
}
