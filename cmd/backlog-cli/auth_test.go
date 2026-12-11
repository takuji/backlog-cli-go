package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSavedAPIKeyLifecycle(t *testing.T) {
	dir := t.TempDir()
	env := func(key string) string {
		if key == "XDG_CONFIG_HOME" {
			return dir
		}
		return ""
	}
	client := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Backlog-API-Key")
		if r.URL.Path != "/api/v2/users/myself" || key != r.URL.Host+"-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		fmt.Fprintf(w, `{"name":%q,"userId":"tester"}`, r.URL.Host)
	})
	invoke := func(input string, args ...string) (string, error) {
		var out bytes.Buffer
		err := run(t.Context(), args, env, strings.NewReader(input), &out, client)
		return out.String(), err
	}
	check := func(input, want string, args ...string) {
		t.Helper()
		out, err := invoke(input, args...)
		if err != nil || !strings.Contains(out, want) {
			t.Fatalf("%v: got %q, %v; want %q", args, out, err, want)
		}
	}
	check("first.backlog.jp-key\n", "Logged in", "auth", "login", "-s", "first.backlog.jp", "--with-token")
	check("second.backlog.jp-key\n", "Logged in", "auth", "login", "-s", "second.backlog.jp", "--with-token")
	check("", "first.backlog.jp", "user", "me")
	check("", "Switched", "auth", "switch", "-s", "second.backlog.jp")
	check("", "second.backlog.jp", "user", "me")
	out, err := invoke("", "auth", "token")
	if err != nil || out != "second.backlog.jp-key" {
		t.Fatalf("token output = %q, %v", out, err)
	}
	out, err = invoke("", "auth", "status")
	if err != nil || !strings.Contains(out, "second.backlog.jp (default)") || strings.Contains(out, ".jp-key") {
		t.Fatalf("status output = %q, %v", out, err)
	}
	if _, err := invoke("invalid-key", "auth", "login", "-s", "first.backlog.jp", "--with-token"); err == nil {
		t.Fatal("invalid login succeeded")
	}
	check("", "Logged out", "auth", "logout", "-s", "second.backlog.jp")
	check("", "first.backlog.jp", "user", "me")
	info, err := os.Stat(filepath.Join(dir, "backlog-cli", "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("auth file permissions = %o", info.Mode().Perm())
	}
}

func TestExpiredOAuthTokenIsRefreshedAndPersisted(t *testing.T) {
	dir := t.TempDir()
	env := func(key string) string {
		if key == "XDG_CONFIG_HOME" {
			return dir
		}
		return ""
	}
	const host = "example.backlog.jp"
	client := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/oauth2/token":
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "old-refresh" ||
				r.Form.Get("client_id") != "client" || r.Form.Get("client_secret") != "secret" {
				t.Error("unexpected OAuth refresh form")
			}
			fmt.Fprint(w, `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`)
		case "/api/v2/users/myself":
			if r.Header.Get("Authorization") != "Bearer new-access" {
				t.Error("expected the refreshed access token")
			}
			fmt.Fprint(w, `{"name":"User"}`)
		default:
			http.NotFound(w, r)
		}
	})
	path := filepath.Join(dir, "backlog-cli", "auth.json")
	if err := updateAuthStore(path, func(store *authStore) error {
		store.Active = host
		store.Spaces[host] = credential{
			AccessToken: "old-access", RefreshToken: "old-refresh",
			ClientID: "client", ClientSecret: "secret", ExpiresAt: time.Now().Add(-time.Hour),
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run(t.Context(), []string{"user", "me"}, env, strings.NewReader(""), &out, client); err != nil {
		t.Fatal(err)
	}
	store, err := readAuthStore(path)
	if err != nil {
		t.Fatal(err)
	}
	c := store.Spaces[host]
	if c.AccessToken != "new-access" || c.RefreshToken != "new-refresh" || c.expiring() {
		t.Fatal("refreshed token was not stored")
	}
}

func TestOAuthCallbackValidatesState(t *testing.T) {
	result := make(chan oauthCallback, 1)
	handler := oauthCallbackHandler("expected", result)
	for _, tc := range []struct {
		query  string
		status int
	}{
		{"state=wrong&code=bad", http.StatusBadRequest},
		{"state=expected&code=good", http.StatusOK},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "/callback?"+tc.query, nil))
		if w.Code != tc.status {
			t.Errorf("callback status = %d, want %d", w.Code, tc.status)
		}
	}
	select {
	case callback := <-result:
		if callback.code != "good" || callback.err != nil {
			t.Fatalf("unexpected callback: %+v", callback)
		}
	default:
		t.Fatal("callback did not deliver authorization code")
	}
}
