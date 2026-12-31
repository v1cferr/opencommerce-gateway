package httpapi

import (
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
)

// The gateway usually runs on the user's machine without a token, so any
// page open in their browser could try to use it. These middlewares refuse
// that. They look only at the request, never at the socket address: inside
// a container every connection arrives from the bridge network.

// refuseRebinding answers only to names that cannot belong to an attacker:
// localhost, IP literals and the configured hosts. In DNS rebinding the
// page's own domain resolves to this machine, so the browser sees the same
// origin, but Host still carries that domain.
func refuseRebinding(allowed []string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// A proxy may replace Host with this machine's address, and
			// then only Origin still has the name the browser used.
			if !hostAllowed(r.Host, allowed) || !originAllowed(r, allowed) {
				writeJSON(w, http.StatusForbidden, apiError{"unknown Host; add it to OCG_ALLOWED_HOSTS if it is yours"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func originAllowed(r *http.Request, allowed []string) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	return err == nil && hostAllowed(u.Host, allowed)
}

func hostAllowed(host string, allowed []string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if host == "localhost" || slices.Contains(allowed, host) {
		return true
	}
	// 0.0.0.0 also reaches this machine, and browsers do not say which site
	// a request to it comes from.
	ip, err := netip.ParseAddr(host)
	return err == nil && !ip.Unmap().IsUnspecified()
}

// refuseCrossSite refuses requests that a browser makes for another site's
// page. Reads are refused too: they spend the user's provider quota even
// when the page cannot see the answer. Clients that are not browsers send
// neither Sec-Fetch-Site nor Origin and are unaffected.
func refuseCrossSite(next http.Handler) http.Handler {
	protected := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		site := r.Header.Get("Sec-Fetch-Site")
		if site == "cross-site" || site == "same-site" || site == "" && foreignOrigin(r) || protected.Check(r) != nil {
			writeJSON(w, http.StatusForbidden, apiError{"cross-origin browser requests are refused"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// foreignOrigin covers reads by browsers that do not send Sec-Fetch-Site;
// the standard library looks at Origin only for writes.
func foreignOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	return err != nil || !strings.EqualFold(u.Host, r.Host)
}

// isJSON reports whether the body is declared as JSON. A page can send
// other types across origins without asking first; JSON it cannot.
func isJSON(r *http.Request) bool {
	t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && t == "application/json"
}
