package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) *app {
	db, e := openDB(filepath.Join(t.TempDir(), "test.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	return &app{db: db, public: "https://paste.ktz.cloud", issuer: "tailscale", allowed: allow(" alex, bob ")}
}
func (a *app) call(method, path, data, sid string) *httptest.ResponseRecorder {
	base := a.public

	r := httptest.NewRequest(method, base+path, strings.NewReader(data))
	r.Header.Set("Origin", base)
	r.Header.Set("X-CSRF-Token", "token")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if sid != "" {
		r.AddCookie(&http.Cookie{Name: "__Host-sid", Value: sid})
	}
	w := httptest.NewRecorder()
	a.handler().ServeHTTP(w, r)
	return w
}
func TestAccess(t *testing.T) {
	a := fixture(t)
	for _, bad := range []string{"", "alex,", "*", "alex, bob x", "alex,,bob"} {
		if len(allow(bad)) > 0 {
			t.Fatal(bad)
		}
	}
	for _, sub := range []string{"alex", "bob", "stranger"} {
		_, e := a.db.Exec("INSERT INTO session VALUES(?,?,?,?,?)", sub, a.issuer, sub, "token", time.Now().Unix()+500)
		if e != nil {
			t.Fatal(e)
		}
	}
	check := func(w *httptest.ResponseRecorder, n int) {
		t.Helper()
		if w.Code != n {
			t.Fatal(w.Code, n, w.Body.String())
		}
	}
	for _, path := range []string{"/", "/new", "/manage", "/static/editor.js", "/library"} {
		check(a.call("GET", path, "", "stranger"), 403)
		if path == "/static/editor.js" || path == "/library" {
			check(a.call("GET", path, "", ""), 401)
		}
	}
	check(a.call("POST", "/save", "{}", ""), 401)
	check(a.call("POST", "/save", "{}", "stranger"), 403)
	check(a.call("POST", "/delete", "{}", ""), 401)
	check(a.call("GET", "/unknown", "", ""), 404)
	_, _ = a.db.Exec("UPDATE session SET csrf='different' WHERE id='bob'")
	check(a.call("POST", "/save", "{}", "bob"), 403)
	_, _ = a.db.Exec("UPDATE session SET csrf='token' WHERE id='bob'")
	w := a.call("POST", "/save", `{"Title":"secret title","Body":"<script>unsafe()</script>","TTL":3600}`, "alex")
	check(w, 200)
	var p Paste
	json.Unmarshal(w.Body.Bytes(), &p)
	if strings.Contains(a.call("GET", "/library", "", "bob").Body.String(), "secret title") {
		t.Fatal("cross-owner read")
	}
	for _, path := range []string{"/save", "/delete"} {
		check(a.call("POST", path, w.Body.String(), "bob"), 404)
	}
	delete(a.allowed, "alex")
	check(a.call("GET", "/library", "", "alex"), 403)
	check(a.call("POST", "/delete", w.Body.String(), "alex"), 403)
	a.allowed = allow("alex")
	if strings.Contains(a.call("GET", "/p/"+p.ID, "", "").Body.String(), p.Body) {
		t.Fatal("unescaped")
	}
	raw := a.call("GET", "/raw/"+p.ID, "", "")
	if raw.Body.String() != p.Body || !strings.HasPrefix(raw.Header().Get("Content-Type"), "text/plain") {
		t.Fatal("raw")
	}
	_, _ = a.db.Exec("UPDATE paste SET expires=1")
	check(a.call("GET", "/raw/"+p.ID, "", ""), 404)
	check(a.call("GET", "/p/"+p.ID, "", ""), 404)
	a.clean()
	w = a.call("POST", "/save", `{"Body":"delete me"}`, "alex")
	check(w, 200)
	check(a.call("POST", "/delete", w.Body.String(), "alex"), 204)
	check(a.call("POST", "/delete", w.Body.String(), "alex"), 404)
}
func TestBurn(t *testing.T) {
	a := fixture(t)
	_, err := a.db.Exec("INSERT INTO paste(id,title,body,lang,created,expires,burn,issuer,owner) VALUES('id','private title','private body','go',0,0,1,'issuer','owner')")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/p/id", "/raw/id"} {
		w := a.call("GET", path, "", "")
		if strings.Contains(w.Body.String(), "private") || path == "/raw/id" && w.Code != 404 {
			t.Fatal(path)
		}
	}
	results := make(chan int, 10)
	for range 10 {
		go func() { results <- a.call("POST", "/p/id", "reveal=yes", "").Code }()
	}
	ok := 0
	for range 10 {
		switch <-results {
		case 200:
			ok++
		case 404:
		default:
			t.Fatal("bad response")
		}
	}
	if ok != 1 {
		t.Fatal(ok)
	}
}
func TestRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "paste.db")
	db, e := openDB(path)
	if e != nil {
		t.Fatal(e)
	}
	_, e = db.Exec("INSERT INTO paste(id,title,body,lang,created,expires,burn,issuer,owner) VALUES('id','t','restored','go',0,0,0,'issuer','owner')")
	if e != nil {
		t.Fatal(e)
	}
	db.Close()
	snapshot, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	restored := path + ".restore"
	if e = os.WriteFile(restored, snapshot, 0600); e != nil {
		t.Fatal(e)
	}
	db, e = openDB(restored)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	a := &app{db: db, public: "https://public.test"}
	if a.call("GET", "/raw/id", "", "").Body.String() != "restored" {
		t.Fatal("restore")
	}
}

// Two independent TLS listeners, with a simulated WhoIs response.
func TestBrowser(t *testing.T) {
	if os.Getenv("BROWSER_TEST") != "1" {
		t.Skip("set BROWSER_TEST=1 with playwright installed")
	}
	a := fixture(t)
	site := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { a.handler().ServeHTTP(w, r) }))
	a.public = "https://" + site.Listener.Addr().String()
	site.StartTLS()
	probe := httptest.NewTLSServer(a.probeHandler(func(context.Context, string) (identity, bool) {
		return identity{login: "alex", name: "Alex", id: 1}, true
	}))
	defer probe.Close()
	a.probe.Store(probe.URL)
	defer site.Close()
	cmd := exec.Command("node", "browser.cjs", a.public)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(fmt.Errorf("browser: %w", err))
	}
}

func TestExpiryOnCreateAndEdit(t *testing.T) {
	a := fixture(t)
	_, err := a.db.Exec("INSERT INTO session VALUES(?,?,?,?,?)", "s", a.issuer, "alex", "token", time.Now().Unix()+500)
	if err != nil {
		t.Fatal(err)
	}
	save := func(data string) *httptest.ResponseRecorder { return a.call("POST", "/save", data, "s") }
	invalid := save(`{"Body":"draft","TTL":-1}`)
	if invalid.Code != 400 || !strings.Contains(invalid.Body.String(), "Choose an expiry") {
		t.Fatal(invalid)
	}
	var p Paste
	created := save(`{"Body":"draft","TTL":2592000}`)
	if json.Unmarshal(created.Body.Bytes(), &p) != nil || p.Expires <= time.Now().Unix() {
		t.Fatal(created)
	}
	edited := save(fmt.Sprintf(`{"ID":%q,"Body":"changed","TTL":-1}`, p.ID))
	var after Paste
	if json.Unmarshal(edited.Body.Bytes(), &after) != nil || after.Expires != p.Expires || after.Body != "changed" {
		t.Fatal(edited)
	}
}

func TestOneOrigin(t *testing.T) {
	a := fixture(t)
	_, err := a.db.Exec("INSERT INTO session VALUES(?,?,?,?,?)", "s", a.issuer, "alex", "token", time.Now().Unix()+300)
	if err != nil {
		t.Fatal(err)
	}
	w := a.call("GET", "/", "", "s")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `data-public="https://paste.ktz.cloud"`) {
		t.Fatal("wrong share origin")
	}
	r := httptest.NewRequest("POST", a.public+"/save", strings.NewReader(`{"Body":"draft"}`))
	r.Header.Set("Origin", "https://other.test")
	r.Header.Set("X-CSRF-Token", "token")
	r.AddCookie(&http.Cookie{Name: "__Host-sid", Value: "s"})
	w = httptest.NewRecorder()
	a.handler().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("cross-origin write", w.Code)
	}
	r = httptest.NewRequest("GET", "https://other.test/", nil)
	w = httptest.NewRecorder()
	a.handler().ServeHTTP(w, r)
	if w.Code != 421 {
		t.Fatal("unexpected hostname", w.Code)
	}
}

func TestPresence(t *testing.T) {
	a := fixture(t)
	h := a.probeHandler(func(_ context.Context, addr string) (identity, bool) {
		return identity{login: "alex", name: "Alex", id: 1}, addr == "100.64.0.10:9000"
	})
	for _, tc := range []struct {
		origin, path, addr string
		want               int
	}{
		{a.public, "/presence", "100.64.0.10:9000", 200},
		{a.public, "/presence", "100.64.0.11:9000", 401},
		{"https://other.test", "/presence", "100.64.0.10:9000", 404},
		{a.public, "/library", "100.64.0.10:9000", 404},
	} {
		r := httptest.NewRequest("GET", tc.path, nil)
		r.Header.Set("Origin", tc.origin)
		r.RemoteAddr = tc.addr
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want || w.Header().Get("Set-Cookie") != "" {
			t.Fatalf("%v: %d", tc, w.Code)
		}
	}
	if a.call("GET", "/presence", "", "").Code != 404 {
		t.Fatal("probe exposed on public listener")
	}
}

func TestProfilePhoto(t *testing.T) {
	for _, raw := range []string{"http://lh3.googleusercontent.com/p", "https://example.org/p", "https://avatars.githubusercontent.com.evil.example/p", "https://x@lh3.googleusercontent.com/p", "data:image/svg+xml,x"} {
		if profilePhoto(raw) != "" {
			t.Fatal(raw)
		}
	}
	const valid = "https://lh3.googleusercontent.com/a/photo"
	if profilePhoto(valid) != valid {
		t.Fatal("missing profile photo")
	}
}

func TestTailnetLogin(t *testing.T) {
	a := fixture(t)
	a.allowed = allow("alex@example.com")
	user := identity{login: "alex@example.com", name: "Alex", id: 101}
	private := a.probeHandler(func(_ context.Context, addr string) (identity, bool) { return user, addr == "100.64.0.10:1234" })
	post := func(handler http.Handler, path, data, secret, addr string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(data))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", a.public)
		r.Header.Set("X-Forwarded-For", "100.64.0.10")
		r.Header.Set("Tailscale-User-Login", "alex@example.com")
		r.RemoteAddr = addr
		r.AddCookie(&http.Cookie{Name: "__Host-login", Value: secret})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	issue := func(addr string, want int) string {
		t.Helper()
		w := post(private, "/ticket", "binding="+binding("secret"), "", addr)
		if w.Code != want {
			t.Fatalf("ticket: got %d want %d", w.Code, want)
		}
		var v struct{ Ticket string }
		if want == 200 && (json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Ticket == "") {
			t.Fatal("missing ticket")
		}
		return v.Ticket
	}
	redeem := func(code, secret string, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := post(a.handler(), a.public+"/login", "ticket="+code, secret, "192.0.2.1:1234")
		if w.Code != want {
			t.Fatalf("login: got %d want %d", w.Code, want)
		}
		return w
	}
	const peer = "100.64.0.10:1234"
	if post(a.handler(), a.public+"/ticket", "binding="+binding("secret"), "", peer).Code != 404 {
		t.Fatal("public ticket issuer")
	}
	issue("192.0.2.1:1234", 401)
	user.login = "eve@example.com"
	issue(peer, 403)
	user.login = "alex@example.com"
	code := issue(peer, 200)
	redeem(code, "wrong", 403)
	w := redeem(code, "secret", 204)
	redeem(code, "secret", 403)
	var sid string
	for _, c := range w.Result().Cookies() {
		if c.Name == "__Host-sid" {
			sid = c.Value
		}
	}
	if sid == "" || a.call("GET", "/library", "", sid).Code != 200 {
		t.Fatal("missing session")
	}
	var token string
	if err := a.db.QueryRow("SELECT csrf FROM session WHERE id=?", sid).Scan(&token); err != nil {
		t.Fatal(err)
	}
	renew := func(want int) {
		t.Helper()
		if got := post(private, "/renew", "token="+token, "", peer).Code; got != want {
			t.Fatalf("renew: got %d want %d", got, want)
		}
	}
	if post(a.handler(), a.public+"/renew", "token="+token, "", peer).Code != 404 {
		t.Fatal("public renewal")
	}
	renew(204)
	user.id = 102
	renew(403)
	issue(peer, 403)
	user.id = 101
	code = issue(peer, 200)
	if _, err := a.db.Exec("UPDATE ticket SET expires=1"); err != nil {
		t.Fatal(err)
	}
	redeem(code, "secret", 403)
	code = issue(peer, 200)
	a.allowed = nil
	redeem(code, "secret", 403)
	issue(peer, 403)
	if a.call("GET", "/library", "", sid).Code != 403 {
		t.Fatal("removed user retained access")
	}
	a.allowed = allow(user.login)
	if _, err := a.db.Exec("UPDATE session SET expires=1 WHERE id=?", sid); err != nil {
		t.Fatal(err)
	}
	renew(403)
	if a.call("GET", "/library", "", sid).Code != 401 || a.call("POST", "/save", "{}", sid).Code != 401 {
		t.Fatal("expired access")
	}
}
