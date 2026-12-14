package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func editorFixture(t *testing.T) *app {
	t.Helper()
	a := fixture(t)
	for _, user := range []string{"alex", "bob", "stranger"} {
		if _, err := a.db.Exec("INSERT INTO session VALUES(?,?,?,?,?)", user, a.issuer, user, "token", time.Now().Unix()+120); err != nil {
			t.Fatal(err)
		}
	}
	return a
}

func requireStatus(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("HTTP %d, want %d: %.120s", w.Code, want, w.Body.String())
	}
}

func decodePaste(t *testing.T, w *httptest.ResponseRecorder) Paste {
	t.Helper()
	requireStatus(t, w, 200)
	var p Paste
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || p.ID == "" {
		t.Fatalf("invalid paste: %v, %.120s", err, w.Body.String())
	}
	return p
}

func TestLibraryAuthorization(t *testing.T) {
	a := editorFixture(t)
	for _, path := range []string{"/static/palette.js", "/library?summary=1", "/library/unknown"} {
		requireStatus(t, a.call("GET", path, "", ""), 401)
		requireStatus(t, a.call("GET", path, "", "stranger"), 403)
	}
	requireStatus(t, a.call("POST", "/library", "{}", ""), 401)
	requireStatus(t, a.call("POST", "/library", "{}", "stranger"), 403)
	if _, err := a.db.Exec("UPDATE session SET csrf='other' WHERE id='bob'"); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, a.call("POST", "/library", "{}", "bob"), 403)
}

func TestLibrary(t *testing.T) {
	a := editorFixture(t)
	_, err := a.db.Exec(`INSERT INTO paste(id,title,body,lang,created,expires,burn,issuer,owner) VALUES
		('a','An example','first SECRET','go',10,0,0,'tailscale','alex'),
		('b','ÉTÉ','İSTANBUL ΟΣ 🌍 100%_ secret','',10,0,1,'tailscale','alex'),
		('c','Other','secret','',12,0,0,'tailscale','bob'),
		('d','Expired','secret','',13,1,1,'tailscale','alex'),
		('e','Legacy','secret','',14,0,0,'legacy','alex')`)
	if err != nil {
		t.Fatal(err)
	}

	list := func(w *httptest.ResponseRecorder, want string) {
		t.Helper()
		requireStatus(t, w, 200)
		if strings.Contains(w.Body.String(), `"Body"`) {
			t.Fatal("summary exposed body")
		}
		var pastes []Paste
		if err := json.Unmarshal(w.Body.Bytes(), &pastes); err != nil || pastes == nil {
			t.Fatalf("expected an array: %v", err)
		}
		var ids string
		for _, p := range pastes {
			if p.Revision != 1 || p.Created != 10 || p.Title == "" {
				t.Fatal("missing metadata", p)
			}
			ids += p.ID
		}
		if ids != want {
			t.Fatalf("got IDs %q, want %q", ids, want)
		}
	}
	list(a.call("GET", "/library?summary=1", "", "alex"), "ba")
	for query, want := range map[string]string{
		"": "ba", "SEcRet": "ba", "Example First": "a", "été": "b", "i\u0307stanbul": "b",
		"ος": "b", "🌍": "b", "%_": "b", "missing": "", "other": "", "expired": "", "legacy": "",
	} {
		body, err := json.Marshal(map[string]string{"Query": query})
		if err != nil {
			t.Fatal(err)
		}
		list(a.call("POST", "/library", string(body), "alex"), want)
	}
	w := a.call("GET", "/library", "", "alex")
	requireStatus(t, w, 200)
	if !strings.Contains(w.Body.String(), "first SECRET") {
		t.Fatal("missing body in legacy library")
	}
	for _, id := range []string{"c", "d", "e", "missing"} {
		requireStatus(t, a.call("GET", "/library/"+id, "", "alex"), 404)
	}
	p := decodePaste(t, a.call("GET", "/library/b", "", "alex"))
	if !p.Burn || !strings.Contains(p.Body, "secret") {
		t.Fatal("owner cannot read one-time paste")
	}
	requireStatus(t, a.call("POST", "/p/b", "reveal=yes", ""), 200)
	requireStatus(t, a.call("GET", "/library/b", "", "alex"), 404)
}

func TestSingleSearchResult(t *testing.T) {
	a := editorFixture(t)
	for _, p := range []Paste{
		{Title: "small", Body: "sample text"},
		{Title: "big", Body: strings.Repeat("x", 32769)},
		{Title: "burn", Body: "one time", Burn: true},
	} {
		data, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		requireStatus(t, a.call("POST", "/save", string(data), "alex"), 200)
	}
	for _, query := range []string{"small", "big", "burn", "", "e"} {
		w := a.call("POST", "/library", `{"Query":"`+query+`","IncludeSingle":true}`, "alex")
		requireStatus(t, w, 200)
		var results []Paste
		if err := json.Unmarshal(w.Body.Bytes(), &results); err != nil || len(results) == 0 {
			t.Fatal(err, query)
		}
		for _, p := range results {
			if query == "small" && p.Body != "sample text" || query != "small" && p.Body != "" {
				t.Errorf("unexpected body for %q", query)
			}
		}
	}
}
