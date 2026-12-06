package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"math"
	"net/http"
	"net/netip"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

// MachineAuth configures the routes that only machines call: the webhooks and
// the operator API. An empty token leaves its routes unregistered, so they
// answer 404 (D-047).
type MachineAuth struct {
	WebhookToken  string
	InternalToken string
	// TrustedProxyHeader names the header the host's proxy writes the client IP
	// into; empty means RemoteAddr is the client (D-094).
	TrustedProxyHeader string
}

const (
	machineRate  = rate.Limit(1) // requests per second per client IP (D-050)
	machineBurst = 10
	// A bucket refills completely in machineBurst/machineRate, so an entry idle
	// that long equals a new one: sweeping then forgets nothing.
	limiterSweepInterval = 10 * time.Second
	// Hard bound on remembered IPs between two sweeps; new IPs beyond it share
	// one bucket until the next sweep frees entries.
	maxLimiterEntries = 10_000

	headerXForwardedFor = "X-Forwarded-For"
)

type machineRoute struct {
	pattern string
	handler http.Handler
}

// machineGroup is one token's routes; disabledMsg is the INFO line logged at
// start-up when the token is not set.
type machineGroup struct {
	token       string
	disabledMsg string
	routes      []machineRoute
}

// registerMachine adds the group's routes behind the guard, or, without a
// token, adds nothing and says so once.
func registerMachine(mux *http.ServeMux, logger *slog.Logger, guard *machineGuard, g machineGroup) {
	if g.token == "" {
		logger.Info(g.disabledMsg)
		return
	}
	for _, rt := range g.routes {
		mux.Handle(rt.pattern, guard.protect(g.token, rt.handler))
	}
}

// machineGuard is the machine-route middleware: per-IP rate limit, then bearer
// auth. The limit comes first so unauthenticated guessing is throttled too.
type machineGuard struct {
	limiter     *ipLimiter
	proxyHeader string
}

func newMachineGuard(proxyHeader string, now func() time.Time) *machineGuard {
	if proxyHeader != "" {
		proxyHeader = textproto.CanonicalMIMEHeaderKey(proxyHeader)
	}
	return &machineGuard{limiter: newIPLimiter(now), proxyHeader: proxyHeader}
}

func (g *machineGuard) protect(token string, next http.Handler) http.Handler {
	// Comparing digests keeps the comparison constant-time in the token length
	// too: ConstantTimeCompare returns early when the lengths differ.
	want := sha256.Sum256([]byte(token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r, g.proxyHeader)
		if ok, wait := g.limiter.allow(ip); !ok {
			logx.From(r.Context()).Info("rate limited", logx.KeyClientIP, ip.String())
			w.Header().Set("Retry-After", retryAfterSeconds(wait))
			writeError(w, r, http.StatusTooManyRequests, "Too Many Requests")
			return
		}
		got, ok := bearerToken(r.Header.Values("Authorization"))
		if !ok {
			unauthorized(w, r, "auth rejected: no bearer token", ip)
			return
		}
		sum := sha256.Sum256([]byte(got))
		if subtle.ConstantTimeCompare(sum[:], want[:]) != 1 {
			unauthorized(w, r, "auth rejected: wrong token", ip)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// unauthorized never logs the presented credential, right or wrong.
func unauthorized(w http.ResponseWriter, r *http.Request, msg string, ip netip.Addr) {
	logx.From(r.Context()).Info(msg, logx.KeyClientIP, ip.String())
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeError(w, r, http.StatusUnauthorized, "Unauthorized")
}

// bearerToken reads exactly one "Authorization: Bearer <token>" header; the
// scheme is case-insensitive (RFC 9110), everything after the first space is the token.
func bearerToken(values []string) (string, bool) {
	if len(values) != 1 {
		return "", false
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return "", false
	}
	return token, true
}

// retryAfterSeconds rounds up: a client that waits the advertised time always
// finds a token.
func retryAfterSeconds(wait time.Duration) string {
	return strconv.Itoa(max(1, int(math.Ceil(wait.Seconds()))))
}

// clientIP picks the rate-limit key (D-094). With a trusted proxy header the
// value the nearest proxy wrote is used: the last line of a single-value header,
// or the right-most entry of X-Forwarded-For (entries to its left were sent by
// the client and can be forged). A missing or unparseable value falls back to
// the host of RemoteAddr; no other entry is tried.
func clientIP(r *http.Request, proxyHeader string) netip.Addr {
	if proxyHeader != "" {
		if values := r.Header.Values(proxyHeader); len(values) > 0 {
			v := values[len(values)-1]
			if proxyHeader == headerXForwardedFor {
				if i := strings.LastIndexByte(v, ','); i >= 0 {
					v = v[i+1:]
				}
			}
			if ip, ok := parseIP(strings.TrimSpace(v)); ok {
				return ip
			}
		}
	}
	if ap, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		return normalizeIP(ap.Addr())
	}
	if ip, ok := parseIP(r.RemoteAddr); ok {
		return ip
	}
	// Unparseable RemoteAddr (not seen from net/http): all such requests share
	// the zero address's bucket.
	return netip.Addr{}
}

func parseIP(s string) (netip.Addr, bool) {
	ip, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, false
	}
	return normalizeIP(ip), true
}

// normalizeIP makes one client one key: "::ffff:1.2.3.4" is 1.2.3.4, and an
// IPv6 zone names a local interface, not a client.
func normalizeIP(ip netip.Addr) netip.Addr {
	return ip.WithZone("").Unmap()
}

// ipLimiter holds one token bucket per client IP. Entries are swept inline (no
// background goroutine) at most every limiterSweepInterval, and only those
// whose bucket is full again are dropped.
type ipLimiter struct {
	now       func() time.Time
	mu        sync.Mutex
	entries   map[netip.Addr]*rate.Limiter
	overflow  *rate.Limiter
	lastSweep time.Time
}

func newIPLimiter(now func() time.Time) *ipLimiter {
	return &ipLimiter{
		now:       now,
		entries:   make(map[netip.Addr]*rate.Limiter),
		overflow:  rate.NewLimiter(machineRate, machineBurst),
		lastSweep: now(),
	}
}

// allow takes one token for ip, or reports how long until one is available
// (the refused request does not consume it).
func (l *ipLimiter) allow(ip netip.Addr) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// Read the clock under the lock: a time read before it could reach the
	// bucket after a later one and move the bucket back, refilling it twice.
	now := l.now()
	if now.Sub(l.lastSweep) >= limiterSweepInterval {
		l.sweep(now)
	}
	lim, ok := l.entries[ip]
	if !ok {
		if len(l.entries) >= maxLimiterEntries {
			lim = l.overflow
		} else {
			lim = rate.NewLimiter(machineRate, machineBurst)
			l.entries[ip] = lim
		}
	}
	res := lim.ReserveN(now, 1)
	if wait := res.DelayFrom(now); wait > 0 {
		res.CancelAt(now)
		return false, wait
	}
	return true, 0
}

func (l *ipLimiter) sweep(now time.Time) {
	l.lastSweep = now
	for ip, lim := range l.entries {
		if lim.TokensAt(now) >= machineBurst {
			delete(l.entries, ip)
		}
	}
}

func (l *ipLimiter) size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}
