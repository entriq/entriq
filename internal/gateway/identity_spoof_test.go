package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"entriq/internal/config"

	"github.com/gin-gonic/gin"
)

// spoofHeaders are sent by a malicious client on every request below.
func spoof(r *http.Request) {
	r.Header.Set("X-Auth-User", "evil")
	r.Header.Set("X-Auth-Groups", "admin")
	r.Header["X_Auth_Email"] = []string{"evil@x.com"}
	r.Header.Set("X-Forwarded-User", "evil")
	r.Header.Set("X-Tenant", "other-tenant")
}

func newGatewayEngine(t *testing.T, authURL, backendURL string) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	off := false
	cfg := &config.GatewayConfig{
		Global: config.GlobalSettings{
			DefaultTimeout: 5 * time.Second,
			ForwardAuth: &config.ForwardAuth{
				Enabled:         true,
				URL:             authURL,
				Timeout:         2 * time.Second,
				ResponseHeaders: []string{"X-Auth-User", "X-Tenant"},
			},
		},
		Services: []config.Service{{
			Name: "svc", URL: backendURL,
			Routes: []config.Route{
				{Path: "/private", Methods: []string{"GET"}, MatchType: "prefix"},
				{Path: "/public", Methods: []string{"GET"}, MatchType: "prefix", ForwardAuth: &config.RouteForwardAuth{Enabled: &off}},
			},
		}},
	}
	gw, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	e := gin.New()
	e.NoRoute(gw.ProxyHandler())
	return e
}

// echoBackend replies with the request headers it received.
func echoBackend(t *testing.T, calls *atomic.Int32) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(r.Header)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func do(e *gin.Engine, path string) (int, http.Header) {
	r := httptest.NewRequest("GET", path, nil)
	spoof(r)
	w := httptest.NewRecorder()
	e.ServeHTTP(w, r)
	var got http.Header
	json.Unmarshal(w.Body.Bytes(), &got)
	return w.Code, got
}

func TestSpoofedIdentityHeadersNeverReachBackend(t *testing.T) {
	var authCalls, backendCalls atomic.Int32
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authCalls.Add(1)
		for _, h := range []string{"X-Auth-User", "X-Auth-Groups", "X_Auth_Email", "X-Forwarded-User", "X-Tenant"} {
			if r.Header.Get(h) != "" {
				t.Errorf("auth service received spoofed %s", h)
			}
		}
		w.Header().Set("X-Auth-User", "real-user")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer auth.Close()
	backend := echoBackend(t, &backendCalls)
	e := newGatewayEngine(t, auth.URL, backend.URL)

	t.Run("protected route: only the auth service's value arrives", func(t *testing.T) {
		code, got := do(e, "/private/x")
		if code != 200 {
			t.Fatalf("status %d", code)
		}
		if v := got.Values("X-Auth-User"); len(v) != 1 || v[0] != "real-user" {
			t.Errorf("X-Auth-User = %v, want [real-user]", v)
		}
		for _, h := range []string{"X-Auth-Groups", "X_Auth_Email", "X-Forwarded-User", "X-Tenant"} {
			if v := got.Values(h); len(v) != 0 {
				t.Errorf("%s leaked to backend: %v", h, v)
			}
		}
	})

	t.Run("public route with forward auth disabled: nothing identity-like arrives", func(t *testing.T) {
		before := authCalls.Load()
		code, got := do(e, "/public/login")
		if code != 200 {
			t.Fatalf("status %d", code)
		}
		if authCalls.Load() != before {
			t.Error("auth service should not be called on a public route")
		}
		for _, h := range []string{"X-Auth-User", "X-Auth-Groups", "X_Auth_Email", "X-Forwarded-User", "X-Tenant"} {
			if v := got.Values(h); len(v) != 0 {
				t.Errorf("%s leaked to backend on public route: %v", h, v)
			}
		}
	})
}

func TestAuthFailureStillBlocksRequest(t *testing.T) {
	var backendCalls atomic.Int32
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer auth.Close()
	e := newGatewayEngine(t, auth.URL, echoBackend(t, &backendCalls).URL)

	if code, _ := do(e, "/private/x"); code != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401", code)
	}
	if backendCalls.Load() != 0 {
		t.Fatal("backend must not be reached when auth fails")
	}
}
