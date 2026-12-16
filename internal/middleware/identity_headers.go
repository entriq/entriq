package middleware

import (
	"net/http"
	"strings"
)

// identityHeaderPrefix is reserved for identity headers set by the gateway
// from the auth service's response. Clients may never supply headers with it.
const identityHeaderPrefix = "x-auth-"

// normalizeHeaderName lowercases a header name and maps "_" to "-", because
// many backend stacks (CGI/WSGI/PHP) treat X_Auth_User and X-Auth-User as the
// same header.
func normalizeHeaderName(name string) string {
	return strings.ToLower(strings.ReplaceAll(name, "_", "-"))
}

// StripIdentityHeaders removes every client-supplied header that could be
// mistaken for gateway-asserted identity: anything starting with "X-Auth-",
// plus the extra names (the forward-auth response headers). It must run on
// every proxied request, including routes with forward auth disabled, before
// the auth service's response headers are applied.
func StripIdentityHeaders(h http.Header, extra []string) {
	deny := make(map[string]struct{}, len(extra))
	for _, name := range extra {
		deny[normalizeHeaderName(name)] = struct{}{}
	}
	for name := range h {
		n := normalizeHeaderName(name)
		if _, ok := deny[n]; ok || strings.HasPrefix(n, identityHeaderPrefix) {
			delete(h, name)
		}
	}
}
