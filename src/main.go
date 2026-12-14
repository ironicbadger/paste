package main

import (
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite"
	"tailscale.com/tsnet"
)

//go:embed static/* *.html
var files embed.FS
var pages = template.Must(template.ParseFS(files, "*.html"))

type app struct {
	probe          atomic.Value
	db             *sql.DB
	public, issuer string

	allowed map[string]bool
}
type Paste struct {
	ID, Title, Body, Lang string
	Created, Expires      int64
	Burn                  bool
}

const fields = "id,title,body,lang,created,expires,burn"

func scan(row interface{ Scan(...any) error }) (p Paste, err error) {
	err = row.Scan(&p.ID, &p.Title, &p.Body, &p.Lang, &p.Created, &p.Expires, &p.Burn)
	return
}
func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA busy_timeout=5000; PRAGMA secure_delete=ON;
 CREATE TABLE IF NOT EXISTS paste(id TEXT PRIMARY KEY,title TEXT NOT NULL,body TEXT NOT NULL,lang TEXT NOT NULL,created INTEGER NOT NULL,expires INTEGER NOT NULL,burn INTEGER NOT NULL,issuer TEXT NOT NULL,owner TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS session(id TEXT PRIMARY KEY,issuer TEXT,sub TEXT,csrf TEXT,expires INTEGER);
 CREATE TABLE IF NOT EXISTS identity_pin(login TEXT PRIMARY KEY,user_id INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS ticket(id TEXT PRIMARY KEY,binding TEXT NOT NULL,login TEXT NOT NULL,expires INTEGER NOT NULL);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
func (a *app) clean() {
	for _, t := range []string{"session", "ticket", "paste"} {
		if _, err := a.db.Exec("DELETE FROM "+t+" WHERE expires>0 AND expires<=?", time.Now().Unix()); err != nil {
			log.Print("expiry cleanup failed")
		}
	}
}
func main() {
	dir := os.Getenv("DATA_DIR")
	if dir == "" {
		dir = "/data"
	}
	must(os.MkdirAll(dir, 0700))
	db, err := openDB(filepath.Join(dir, "paste.db"))
	must(err)
	defer db.Close()
	a := &app{db: db, public: origin("PUBLIC_URL"), issuer: "tailscale", allowed: allow(os.Getenv("PASTE_ALLOWED_USERS"))}
	if len(a.allowed) == 0 {
		log.Print("Editor access denied to all users until PASTE_ALLOWED_USERS is configured")
	}
	// Retire sessions created before continuous tailnet verification.
	_, err = db.Exec("DELETE FROM session WHERE expires>?", time.Now().Unix()+sessionSeconds)
	must(err)
	a.clean()
	go func() {
		for range time.Tick(time.Minute) {
			a.clean()
		}
	}()

	ts := &tsnet.Server{Dir: filepath.Join(dir, "tailscale"), Hostname: required("TS_HOSTNAME"), AuthKey: os.Getenv("TS_AUTHKEY")}
	defer ts.Close()

	go a.serveProbe(ts)
	must(server(a.handler()).ListenAndServe())
}
func server(h http.Handler) *http.Server {
	return &http.Server{Addr: ":8080", Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 40 * time.Second, IdleTimeout: 60 * time.Second}
}
func required(k string) string {
	v := os.Getenv(k)
	if v == "" {
		log.Fatal("Missing ", k)
	}
	return v
}
func origin(k string) string {
	s := strings.TrimSuffix(required(k), "/")
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || s != "https://"+u.Host {
		log.Fatal("Expected HTTPS origin for ", k)
	}
	return s
}
func must(e error) {
	if e != nil {
		log.Fatal(e)
	}
}
func fail(w http.ResponseWriter, n int) { http.Error(w, http.StatusText(n), n) }
func send(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
func render(w http.ResponseWriter, name string, v any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if pages.ExecuteTemplate(w, name, v) != nil {
		log.Print("render failed")
	}
}
func (a *app) handler() http.Handler {
	m := http.NewServeMux()
	expected := a.public

	m.HandleFunc("POST /login/start", startLogin)
	m.HandleFunc("POST /login", a.login)
	m.HandleFunc("GET /signed-out", func(w http.ResponseWriter, r *http.Request) { a.landing(w) })
	for _, pattern := range []string{"GET /signin", "GET /{$}", "GET /new", "GET /manage", "GET /library", "GET /static/editor.js", "POST /save", "POST /delete", "POST /logout"} {
		m.HandleFunc(pattern, a.authorize)
	}
	m.HandleFunc("GET /p/{id}", a.read)
	m.HandleFunc("GET /raw/{id}", a.read)
	m.HandleFunc("POST /p/{id}", a.read)
	assets := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "private, no-store")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
		h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; script-src 'self'; style-src 'self'; font-src 'self'; worker-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if r.Host != strings.SplitN(expected, "://", 2)[1] {
			fail(w, 421)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/static/") && r.Method == "GET" {
			switch r.URL.Path {
			case "/static/paper.js", "/static/theme.js", "/static/themes.css", "/static/presence.js", "/static/bucket.svg", "/static/style.css", "/static/view.js", "/static/worker.js", "/static/highlight.js", "/static/github.min.css", "/static/github-dark.min.css", "/static/inter.woff2", "/static/mono.woff2":
				h.Set("Cache-Control", "public, max-age=3600")
				assets.ServeHTTP(w, r)
				return
			}
		}
		if r.Method == "POST" && r.Header.Get("Origin") != expected {
			fail(w, 403)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
		m.ServeHTTP(w, r)
	})
}
func (a *app) read(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	raw := strings.HasPrefix(r.URL.Path, "/raw/")
	query := "SELECT " + fields + " FROM paste WHERE id=? AND (expires=0 OR expires>?)"
	if r.Method == "POST" {
		if r.PostFormValue("reveal") != "yes" {
			fail(w, 403)
			return
		}
		query = "DELETE FROM paste WHERE id=? AND burn=1 AND (expires=0 OR expires>?) RETURNING " + fields
	}
	p, err := scan(a.db.QueryRow(query, id, time.Now().Unix()))
	if err != nil {
		dbError(w, err)
		return
	}
	if p.Burn && r.Method != "POST" {
		if raw {
			fail(w, 404)
			return
		}
		render(w, "gate.html", nil)
		return
	}
	if raw {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte(p.Body))
		return
	}
	render(w, "view.html", p)
}
func dbError(w http.ResponseWriter, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404)
	} else {
		fail(w, 500)
	}
}

const owned = " issuer=? AND owner=? AND (expires=0 OR expires>?)"

func (a *app) manage(w http.ResponseWriter, r *http.Request, sub, csrf string) {
	now := time.Now().Unix()
	if r.Method == "GET" {
		switch r.URL.Path {
		case "/signin":
			http.Redirect(w, r, "/", 303)
		case "/", "/new", "/manage":
			h := w.Header()
			h.Set("Content-Security-Policy", strings.Replace(h.Get("Content-Security-Policy"), "img-src 'self'", "img-src 'self' "+avatarSources, 1))
			render(w, "editor.html", struct{ CSRF, Public, Probe string }{csrf, a.public, a.allowProbe(w)})
		case "/static/editor.js":
			http.FileServerFS(files).ServeHTTP(w, r)
		case "/library":
			rows, e := a.db.QueryContext(r.Context(), "SELECT "+fields+" FROM paste WHERE "+owned+" ORDER BY created DESC,rowid DESC", a.issuer, sub, now)
			if e != nil {
				fail(w, 500)
				return
			}
			defer rows.Close()
			list := []Paste{}
			for rows.Next() {
				p, e := scan(rows)
				if e != nil {
					fail(w, 500)
					return
				}
				list = append(list, p)
			}
			if rows.Err() != nil {
				fail(w, 500)
				return
			}
			send(w, list)
		default:
			fail(w, 404)
		}
		return
	}
	if r.Method != "POST" || r.Header.Get("X-CSRF-Token") != csrf {
		fail(w, 403)
		return
	}
	if r.URL.Path == "/logout" {
		_, err := a.db.Exec("DELETE FROM session WHERE id=?", cookie(r, "sid"))
		if err != nil {
			fail(w, 500)
			return
		}
		set(w, "sid", "", -1)
		w.WriteHeader(204)
		return
	}
	if r.URL.Path != "/save" && r.URL.Path != "/delete" {
		fail(w, 404)
		return
	}
	var in struct {
		ID, Title, Body, Lang string
		TTL                   int64
		Burn                  bool
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		http.Error(w, "Could not read the request. Your draft is still here.", 400)
		return
	}
	if r.URL.Path == "/delete" {
		res, err := a.db.Exec("DELETE FROM paste WHERE id=? AND "+owned, in.ID, a.issuer, sub, now)
		if err != nil {
			fail(w, 500)
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			fail(w, 404)
			return
		}
		w.WriteHeader(204)
		return
	}
	if len(in.Body) > 256*1024 {
		fail(w, 413)
		return
	}
	switch {
	case in.Body == "":
		http.Error(w, "Enter some text first.", 400)
		return
	case strings.ContainsRune(in.Body, 0):
		http.Error(w, "Remove null characters from the paste before saving.", 400)
		return
	case utf8.RuneCountInString(in.Title) > 100:
		http.Error(w, "Shorten the title to 100 characters or fewer.", 400)
		return
	case len(in.Lang) > 64:
		http.Error(w, "Choose a language from the language picker.", 400)
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		in.Title = "Untitled"
	}
	var expires int64
	switch in.TTL {
	case 0:
	case 3600, 86400, 604800, 2592000:
		expires = now + in.TTL
	case -1:
		if in.ID == "" {
			http.Error(w, "Choose an expiry for the new paste. Only saved pastes can keep an existing expiry.", 400)
			return
		}
	default:
		http.Error(w, "Choose a listed expiry period or Never.", 400)
		return
	}
	var row *sql.Row
	if in.ID == "" {
		row = a.db.QueryRow("INSERT INTO paste ("+fields+",issuer,owner) VALUES(?,?,?,?,?,?,?,?,?) RETURNING "+fields, rand.Text(), in.Title, in.Body, in.Lang, now, expires, in.Burn, a.issuer, sub)
	} else {
		row = a.db.QueryRow("UPDATE paste SET title=?,body=?,lang=?,expires=CASE WHEN ?=-1 THEN expires ELSE ? END,burn=? WHERE id=? AND "+owned+" RETURNING "+fields, in.Title, in.Body, in.Lang, in.TTL, expires, in.Burn, in.ID, a.issuer, sub, now)
	}
	p, err := scan(row)
	if err != nil {
		dbError(w, err)
		return
	}
	send(w, p)
}
