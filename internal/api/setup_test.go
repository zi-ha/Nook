package api_test

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"nook/internal/api"
	"nook/internal/scanner"
	"nook/internal/store"
)

// TestFirstRunSetupFlow verifies that a fresh instance has no built-in admin:
// the first visitor creates the administrator through /api/v1/auth/setup, and
// the endpoint is permanently closed afterwards.
func TestFirstRunSetupFlow(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	st, err := store.Open(filepath.Join(dataDir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	sc := scanner.New(st)
	s := api.New(st, sc, api.Config{DataDir: dataDir, Version: "test"})
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	e := &testEnv{t: t, srv: ts, st: st}

	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}

	// 1. Fresh instance advertises that setup is still needed.
	status, body, _ := e.do(browser, "GET", "/api/v1/server/info", nil)
	if status != 200 || !strings.Contains(string(body), `"hasAdmin":false`) {
		t.Fatalf("fresh server info: %d %s", status, body)
	}

	// 2. Invalid input is rejected and does not create any user.
	status, _, _ = e.do(browser, "POST", "/api/v1/auth/setup", map[string]any{"email": "not-an-email", "password": "secret123"})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid email setup = %d, want 400", status)
	}
	status, _, _ = e.do(browser, "POST", "/api/v1/auth/setup", map[string]any{"email": "owner@example.com", "password": "123"})
	if status != http.StatusBadRequest {
		t.Fatalf("short password setup = %d, want 400", status)
	}
	if n, _ := st.CountUsers(); n != 0 {
		t.Fatalf("rejected setup created %d users", n)
	}

	// 3. Valid setup creates the first admin and signs the browser in.
	status, body, _ = e.do(browser, "POST", "/api/v1/auth/setup", map[string]any{"email": "Owner@Example.com", "password": "secret123"})
	if status != http.StatusCreated {
		t.Fatalf("setup = %d %s, want 201", status, body)
	}
	var out struct {
		Token string `json:"token"`
		User  struct {
			Email string   `json:"email"`
			Roles []string `json:"roles"`
		} `json:"user"`
	}
	checkJSON(t, body, &out)
	if out.Token == "" || out.User.Email != "owner@example.com" || len(out.User.Roles) != 2 {
		t.Fatalf("unexpected setup response: %+v", out)
	}

	// 4. Setup is closed now, even for the very first admin request.
	status, _, _ = e.do(&http.Client{}, "POST", "/api/v1/auth/setup", map[string]any{"email": "second@example.com", "password": "secret123"})
	if status != http.StatusConflict {
		t.Fatalf("second setup = %d, want 409", status)
	}
	if n, _ := st.CountUsers(); n != 1 {
		t.Fatalf("users after second setup = %d, want 1", n)
	}
	status, body, _ = e.do(browser, "GET", "/api/v1/server/info", nil)
	if status != 200 || !strings.Contains(string(body), `"hasAdmin":true`) {
		t.Fatalf("initialized server info: %d %s", status, body)
	}

	// 5. The session created by setup already has admin access (cookie auth).
	status, body, _ = e.do(browser, "GET", "/api/v2/users", nil)
	if status != 200 || !strings.Contains(string(body), "owner@example.com") {
		t.Fatalf("admin users list with setup session = %d %s", status, body)
	}

	// 6. Logout, then the new admin can sign in again (web) and via Basic auth (clients).
	if status, _, _ = e.do(browser, "POST", "/api/v1/auth/logout", nil); status != http.StatusNoContent {
		t.Fatalf("logout = %d, want 204", status)
	}
	status, _, _ = e.do(browser, "GET", "/api/v2/users", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("users after logout = %d, want 401", status)
	}
	status, body, _ = e.do(browser, "POST", "/api/v1/auth/login", map[string]any{"email": "owner@example.com", "password": "secret123"})
	if status != 200 {
		t.Fatalf("login with created admin = %d %s", status, body)
	}
	status, _, _ = e.do(browser, "GET", "/api/v1/libraries", nil)
	if status != 200 {
		t.Fatalf("libraries with login session = %d, want 200", status)
	}
	status, _, _ = e.do(basicClient("owner@example.com", "secret123"), "GET", "/api/v1/libraries", nil)
	if status != 200 {
		t.Fatalf("libraries with basic auth = %d, want 200", status)
	}
}
