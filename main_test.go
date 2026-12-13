package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"golang.org/x/oauth2"
)

func fixture(t *testing.T) *app {
	db, e := openDB(filepath.Join(t.TempDir(), "test.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	return &app{db: db, public: "https://paste.ktz.cloud", issuer: "https://issuer.test", allowed: allow(" alex, bob ")}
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
	_, err := a.db.Exec("INSERT INTO paste VALUES('id','private title','private body','go',0,0,1,'issuer','owner')")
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
	_, e = db.Exec("INSERT INTO paste VALUES('id','t','restored','go',0,0,0,'issuer','owner')")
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

// Local test issuer. Never included in the shipped binary.
func TestBrowser(t *testing.T) {
	if os.Getenv("BROWSER_TEST") != "1" {
		t.Skip("set BROWSER_TEST=1 with playwright installed")
	}
	a := fixture(t)
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	jwk := jose.JSONWebKey{Key: &key.PublicKey, KeyID: "local", Algorithm: "RS256", Use: "sig"}
	signer, e := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "local"))
	if e != nil {
		t.Fatal(e)
	}
	var grants sync.Map
	mux := http.NewServeMux()
	idp := httptest.NewServer(mux)
	defer idp.Close()
	a.issuer = idp.URL
	a.clientID = "test"
	a.secret = "local"
	a.client = idp.Client()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		send(w, map[string]string{"issuer": idp.URL, "authorization_endpoint": idp.URL + "/auth", "token_endpoint": idp.URL + "/token", "jwks_uri": idp.URL + "/keys"})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		send(w, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{jwk}})
	})
	mux.HandleFunc("/auth", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		c := rand.Text()
		if r.FormValue("sub") == "" {
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<form method="post"><button name="sub" value="alex">Alex</button><button name="sub" value="eve">Eve</button></form>`)
			return
		}
		if q.Get("redirect_uri") != a.public+"/callback" {
			fail(w, 400)
			return
		}
		q.Set("sub", r.FormValue("sub"))
		grants.Store(c, q)
		http.Redirect(w, r, a.public+"/callback?code="+c+"&state="+q.Get("state"), 303)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		v, ok := grants.LoadAndDelete(r.FormValue("code"))
		if !ok {
			fail(w, 403)
			return
		}
		q := v.(url.Values)
		if oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != q.Get("code_challenge") {
			fail(w, 403)
			return
		}
		claims, _ := json.Marshal(map[string]any{"sub": q.Get("sub"), "aud": "test", "iss": idp.URL, "exp": time.Now().Unix() + 300, "iat": time.Now().Unix(), "nonce": q.Get("nonce")})
		obj, _ := signer.Sign(claims)
		tok, _ := obj.CompactSerialize()
		send(w, map[string]string{"access_token": "test", "token_type": "Bearer", "id_token": tok})
	})
	site := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { a.handler().ServeHTTP(w, r) }))
	a.public = "https://" + site.Listener.Addr().String()
	site.StartTLS()
	probe := httptest.NewTLSServer(a.probeHandler(func(context.Context, string) (string, bool) { return "Alex", true }))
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
	h := a.probeHandler(func(_ context.Context, addr string) (string, bool) { return "Alex", addr == "100.64.0.10:9000" })
	for _, tc := range []struct {
		origin, path, addr string
		want               int
	}{
		{a.public, "/presence", "100.64.0.10:9000", 200},
		{a.public, "/presence", "100.64.0.11:9000", 403},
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
