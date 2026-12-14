package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPasteValidation(t *testing.T) {
	a := editorFixture(t)
	for _, tc := range []struct {
		data   string
		status int
	}{
		{`{"Body":"draft"}trailing`, 400},
		{`{"Body":"draft"}{}`, 400},
		{"{\"Body\":\"\xff\"}", 400},
		{`{"Body":"draft","Title":"a\u0000b"}`, 400},
		{`{"Body":"draft","Lang":"go\u0000html"}`, 400},
		{`{"Body":"\u0000"}`, 400},
		{`{"Body":""}`, 400},
		{`{"Body":"draft","TTL":10}`, 400},
		{fmt.Sprintf(`{"Body":"draft","Title":%q}`, strings.Repeat("✔", 101)), 400},
		{fmt.Sprintf(`{"Body":%q}`, strings.Repeat("x", 256*1024+1)), 413},
		{`{"Body":"ok"}` + strings.Repeat(" ", 2<<20), 413},
	} {
		requireStatus(t, a.call("POST", "/save", tc.data, "alex"), tc.status)
	}
	if w := a.call("GET", "/library", "", "alex"); strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatal("a rejected request created a paste")
	}
	maxBody := strings.Repeat("ø", 128*1024)
	payload := fmt.Sprintf(`{"Title":%q,"Body":%q}`, strings.Repeat("✔", 100), maxBody)
	if p := decodePaste(t, a.call("POST", "/save", payload, "alex")); p.Body != maxBody {
		t.Fatal("accepted content was truncated")
	}
}

func TestBurnRequiresValidConfirmation(t *testing.T) {
	a := editorFixture(t)
	p := decodePaste(t, a.call("POST", "/save", `{"Body":"secret","Burn":true}`, "alex"))
	path := "/p/" + p.ID
	for _, data := range []string{"", "reveal=no", "reveal=yes&x=%GG", "reveal=yes&reveal=no"} {
		requireStatus(t, a.call("POST", path, data, ""), 403)
	}
	requireStatus(t, a.call("POST", path+"?reveal=yes", "", ""), 403)
	requireStatus(t, a.call("HEAD", path, "", ""), 200)
	requireStatus(t, a.call("HEAD", "/raw/"+p.ID, "", ""), 404)
	requireStatus(t, a.call("POST", path, "reveal=yes", ""), 200)
	requireStatus(t, a.call("POST", path, "reveal=yes", ""), 404)
}

type onRead func([]byte) (int, error)

func (read onRead) Read(p []byte) (int, error) { return read(p) }

func TestLogoutDuringUpload(t *testing.T) {
	a := editorFixture(t)
	r := httptest.NewRequest("POST", a.public+"/save", nil)
	r.Body = io.NopCloser(onRead(func(p []byte) (int, error) {
		requireStatus(t, a.call("POST", "/logout", "", "alex"), 204)
		return copy(p, `{"Body":"too late"}`), io.EOF
	}))
	r.Header.Set("Origin", a.public)
	r.Header.Set("X-CSRF-Token", "token")
	r.AddCookie(&http.Cookie{Name: "__Host-sid", Value: "alex"})
	w := httptest.NewRecorder()
	a.handler().ServeHTTP(w, r)
	requireStatus(t, w, 401)
	var n int
	if err := a.db.QueryRow("SELECT count(*) FROM paste").Scan(&n); err != nil || n != 0 {
		t.Fatal("write after logout", err, n)
	}
}

func TestPresenceRejectsReusedLogin(t *testing.T) {
	a := fixture(t)
	if _, err := a.db.Exec("INSERT INTO identity_pin VALUES('alex',1)"); err != nil {
		t.Fatal(err)
	}
	probe := a.probeHandler(func(context.Context, string) (identity, bool) {
		return identity{login: "alex", name: "Replacement", id: 2}, true
	})
	r := httptest.NewRequest("GET", "/presence", nil)
	r.Header.Set("Origin", a.public)
	w := httptest.NewRecorder()
	probe.ServeHTTP(w, r)
	requireStatus(t, w, 403)
	if strings.Contains(w.Body.String(), "Replacement") {
		t.Fatal("unverified identity disclosed")
	}
}

func TestLoginBinding(t *testing.T) {
	a := fixture(t)
	w := a.call("POST", "/login/start", "", "")
	requireStatus(t, w, 200)
	var reply struct{ Binding string }
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("missing login cookie")
	}
	c := cookies[0]
	if c.Name != "__Host-login" || !c.Secure || !c.HttpOnly || c.Path != "/" || c.Domain != "" || c.MaxAge <= 0 || c.Value == "" || binding(c.Value) != reply.Binding || strings.Contains(w.Body.String(), c.Value) {
		t.Fatal("invalid login binding or cookie")
	}
}
