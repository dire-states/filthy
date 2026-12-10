package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// fakeNode records what reached it and answers every call with result "ok".
func fakeNode(t *testing.T) (*httptest.Server, *[]string, *string) {
	t.Helper()
	var methods []string
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req rpcRequest
		json.NewDecoder(r.Body).Decode(&req)
		methods = append(methods, req.Method)
		auth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":"ok"}`)
	}))
	t.Cleanup(srv.Close)
	return srv, &methods, &auth
}

func call(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/rpc", strings.NewReader(body)))
	return rec
}

func TestAllowedMethodIsForwarded(t *testing.T) {
	node, methods, _ := fakeNode(t)
	p, err := newProxy(node.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	rec := call(t, p.routes(), `{"jsonrpc":"2.0","id":7,"method":"Filecoin.ChainHead","params":[]}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok"`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	if len(*methods) != 1 || (*methods)[0] != "Filecoin.ChainHead" {
		t.Fatalf("node saw %v", *methods)
	}
}

func TestDisallowedMethodsNeverReachNode(t *testing.T) {
	node, methods, _ := fakeNode(t)
	p, _ := newProxy(node.URL, "")
	for _, body := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"Filecoin.MpoolPush","params":[]}`,
		`{"jsonrpc":"2.0","id":1,"method":"Filecoin.WalletSign","params":[]}`,
		`{"jsonrpc":"2.0","id":1,"method":"Filecoin.Shutdown","params":[]}`,
		`{"jsonrpc":"2.0","id":1,"method":"Filecoin.chainhead","params":[]}`,
		`[{"jsonrpc":"2.0","id":1,"method":"Filecoin.ChainHead","params":[]}]`,
		`not json`,
		``,
	} {
		rec := call(t, p.routes(), body)
		if rec.Code == 200 {
			t.Errorf("%q: got 200", body)
		}
		var resp struct {
			Error *struct{ Code int } `json:"error"`
		}
		if json.Unmarshal(rec.Body.Bytes(), &resp) != nil || resp.Error == nil {
			t.Errorf("%q: want a JSON-RPC error body, got %s", body, rec.Body)
		}
	}
	if len(*methods) != 0 {
		t.Fatalf("node saw %v", *methods)
	}
}

func TestOversizedRequest(t *testing.T) {
	node, _, _ := fakeNode(t)
	p, _ := newProxy(node.URL, "")
	big := `{"method":"Filecoin.ChainHead","params":["` + strings.Repeat("x", maxRequest) + `"]}`
	if rec := call(t, p.routes(), big); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestTokenFile(t *testing.T) {
	node, _, auth := fakeNode(t)
	dir := t.TempDir()
	f := filepath.Join(dir, "tok")
	os.WriteFile(f, []byte("secret\n"), 0o644)
	if _, err := newProxy(node.URL, f); err == nil {
		t.Fatal("group-readable token file accepted")
	}
	os.Chmod(f, 0o600)
	p, err := newProxy(node.URL, f)
	if err != nil {
		t.Fatal(err)
	}
	call(t, p.routes(), `{"jsonrpc":"2.0","id":1,"method":"Filecoin.ChainHead","params":[]}`)
	if *auth != "Bearer secret" {
		t.Fatalf("auth header %q", *auth)
	}
	rec := httptest.NewRecorder()
	p.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/filthy.json", nil))
	if strings.Contains(rec.Body.String(), "secret") {
		t.Fatal("token leaked in filthy.json")
	}
}

func TestBadNodeURL(t *testing.T) {
	for _, u := range []string{"", "127.0.0.1:1234", "ws://x/rpc/v1", "http://"} {
		if _, err := newProxy(u, ""); err == nil {
			t.Errorf("%q accepted", u)
		}
	}
}

// Every method the page calls must be on the allowlist, or the page breaks behind the proxy.
func TestPageMethodsAllowed(t *testing.T) {
	re := regexp.MustCompile(`(?:rpc|tryRpc)\("([A-Za-z]+)"`)
	found := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(string(page), -1) {
		found[m[1]] = true
	}
	if len(found) < 20 {
		t.Fatalf("found only %d methods in the page; regexp stale?", len(found))
	}
	for m := range found {
		if !allowed["Filecoin."+m] {
			t.Errorf("page calls %s, which the proxy refuses", m)
		}
	}
}

func TestServesPage(t *testing.T) {
	p, _ := newProxy("http://127.0.0.1:1/rpc/v1", "")
	for _, path := range []string{"/", "/index.html"} {
		rec := httptest.NewRecorder()
		p.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "<title>filthy</title>") {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
}
