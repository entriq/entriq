package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestStripIdentityHeaders(t *testing.T) {
	h := http.Header{}
	h.Set("X-Auth-User", "evil")
	h.Set("x-auth-groups", "admin")
	h["X_Auth_Email"] = []string{"evil@x.com"} // underscore variant, non-canonical
	h["X-AUTH-NAME"] = []string{"evil"}        // non-canonical case
	h.Set("X-Forwarded-User", "evil")          // in the extra list
	h.Set("X-Tenant", "other")                 // custom, in the extra list
	h.Set("Authorization", "keep")
	h.Set("X-Request-ID", "keep")
	h.Set("X-Authority", "keep") // not the X-Auth- prefix

	StripIdentityHeaders(h, []string{"X-Forwarded-User", "x_tenant"})

	for _, gone := range []string{"X-Auth-User", "X-Auth-Groups", "X_Auth_Email", "X-AUTH-NAME", "X-Forwarded-User", "X-Tenant"} {
		if _, ok := h[gone]; ok || h.Get(gone) != "" {
			t.Errorf("%s should have been stripped", gone)
		}
	}
	for _, kept := range []string{"Authorization", "X-Request-Id", "X-Authority"} {
		if h.Get(kept) != "keep" {
			t.Errorf("%s should have been kept", kept)
		}
	}
}

func TestCopyAuthHeadersReplacesInsteadOfAppending(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/", nil)
	c.Request.Header.Set("X-Auth-User", "evil")
	c.Request.Header.Set("X-Auth-Email", "evil@x.com")

	authResp := &http.Response{Header: http.Header{}}
	authResp.Header.Set("X-Auth-User", "real")

	copyAuthHeaders(authResp, c, []string{"X-Auth-User", "X-Auth-Email"})

	if got := c.Request.Header.Values("X-Auth-User"); len(got) != 1 || got[0] != "real" {
		t.Fatalf("X-Auth-User = %v, want [real]", got)
	}
	if got := c.Request.Header.Values("X-Auth-Email"); len(got) != 0 {
		t.Fatalf("X-Auth-Email must be dropped when auth didn't assert it, got %v", got)
	}
}
