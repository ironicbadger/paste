package main

import (
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"io"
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
	allowed        map[string]bool
}

func openDB(path string) (*sql.DB, error) {
	// These pragmas are per connection. The pool may replace the connection
	// after a cancelled query, even with a one-connection limit.
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=secure_delete(ON)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
 CREATE TABLE IF NOT EXISTS paste(
   id TEXT PRIMARY KEY, title TEXT NOT NULL, body TEXT NOT NULL, lang TEXT NOT NULL,
   created INTEGER NOT NULL, expires INTEGER NOT NULL, burn INTEGER NOT NULL,
   issuer TEXT NOT NULL, owner TEXT NOT NULL, revision INTEGER NOT NULL DEFAULT 1
 );
 CREATE TABLE IF NOT EXISTS submission(
   issuer TEXT NOT NULL, owner TEXT NOT NULL, request_id TEXT NOT NULL,
   paste_id TEXT NOT NULL, revision INTEGER NOT NULL, ttl INTEGER NOT NULL,
   expires INTEGER NOT NULL, PRIMARY KEY(issuer,owner,request_id)
 );
 CREATE INDEX IF NOT EXISTS paste_owner_created ON paste(issuer,owner,created);
 CREATE TABLE IF NOT EXISTS session(id TEXT PRIMARY KEY,issuer TEXT,sub TEXT,csrf TEXT,expires INTEGER);
 CREATE TABLE IF NOT EXISTS identity_pin(login TEXT PRIMARY KEY,user_id INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS ticket(id TEXT PRIMARY KEY,binding TEXT NOT NULL,login TEXT NOT NULL,expires INTEGER NOT NULL);`)
	// Older databases predate optimistic editing. Keep existing rows at revision 1.
	if err == nil {
		var hasRevision bool
		err = db.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('paste') WHERE name='revision')").Scan(&hasRevision)
		if err == nil && !hasRevision {
			_, err = db.Exec("ALTER TABLE paste ADD COLUMN revision INTEGER NOT NULL DEFAULT 1")
		}
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func (a *app) clean() {
	for _, t := range []string{"session", "ticket", "submission", "paste"} {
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
	for _, pattern := range []string{
		"GET /signin", "GET /{$}", "GET /new", "GET /manage",
		"GET /library", "GET /library/{id}", "POST /library",
		"GET /static/editor.js", "GET /static/palette.js",
		"POST /save", "POST /delete", "POST /logout",
	} {
		m.HandleFunc(pattern, a.authorize)
	}
	m.HandleFunc("GET /p/{id}", a.read)
	m.HandleFunc("GET /raw/{id}", a.read)
	m.HandleFunc("POST /p/{id}", a.read)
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
		if compressed, ok := publicAssets[r.URL.Path]; ok && r.Method == "GET" {
			serveAsset(w, r, compressed)
			return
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
		if r.ParseForm() != nil || len(r.PostForm["reveal"]) != 1 || r.PostForm.Get("reveal") != "yes" {
			fail(w, 403)
			return
		}
		query = "DELETE FROM paste WHERE id=? AND burn=1 AND (expires=0 OR expires>?) RETURNING " + fields
	}
	p, err := scan(a.db.QueryRow(query, id, time.Now().Unix()))
	if !raw && errors.Is(err, sql.ErrNoRows) && strings.Contains(r.Header.Get("Accept"), "text/html") {
		// Do not distinguish expired, consumed or unknown bearer links.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		render(w, "unavailable.html", nil)
		return
	}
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

func (a *app) manage(w http.ResponseWriter, r *http.Request, sub, csrf string) {
	if r.Method == "GET" {
		if id := r.PathValue("id"); id != "" {
			a.libraryItem(w, r, sub, id)
			return
		}
		switch r.URL.Path {
		case "/signin":
			http.Redirect(w, r, "/", 303)
		case "/", "/new", "/manage":
			h := w.Header()
			h.Set("Content-Security-Policy", strings.Replace(h.Get("Content-Security-Policy"), "img-src 'self'", "img-src 'self' "+avatarSources, 1))
			render(w, "editor.html", struct{ CSRF, Public, Probe string }{csrf, a.public, a.allowProbe(w)})
		case "/static/editor.js", "/static/palette.js":
			http.FileServerFS(files).ServeHTTP(w, r)
		case "/library":
			a.library(w, r, sub, r.URL.Query().Get("summary") == "1", "", false)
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
	var in pasteRequest
	data, err := io.ReadAll(r.Body)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		fail(w, 413)
		return
	}
	if err != nil || !utf8.Valid(data) || json.Unmarshal(data, &in) != nil {
		http.Error(w, "Could not read the request.", 400)
		return
	}
	// A slow upload can outlive the short tailnet session or race a logout.
	if owner, token, err := a.session(r); err != nil || owner != sub || token != csrf {
		fail(w, 401)
		return
	}
	switch r.URL.Path {
	case "/library":
		a.library(w, r, sub, true, in.Query, in.IncludeSingle)
	case "/save":
		a.save(w, r, sub, in)
	case "/delete":
		a.deletePaste(w, r, sub, in)
	default:
		fail(w, 404)
	}
}
