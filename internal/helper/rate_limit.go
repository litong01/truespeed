package helper

import (
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	rateLimitRequestsPerMinute = 5
	rateLimitBurst             = 2
	maxConcurrentPerClient     = 2
	maxConcurrentTransfers     = 16
	maxTrackedClients          = 10000
	clientStateTTL             = 10 * time.Minute
	clientCleanupInterval      = time.Minute
)

type clientRate struct {
	tokens   float64
	refilled time.Time
	lastSeen time.Time
	inFlight int
}

type rateLimiter struct {
	mu             sync.Mutex
	clients        map[string]*clientRate
	globalInFlight int
	nextCleanup    time.Time
	requestsPerSec float64
	burst          float64
	perClientLimit int
	globalLimit    int
	clientLimit    int
}

func newRateLimiter(requestsPerMinute, burst float64, perClientLimit, globalLimit, clientLimit int) *rateLimiter {
	return &rateLimiter{
		clients:        make(map[string]*clientRate),
		requestsPerSec: requestsPerMinute / 60,
		burst:          burst,
		perClientLimit: perClientLimit,
		globalLimit:    globalLimit,
		clientLimit:    clientLimit,
	}
}

func newDefaultRateLimiter() *rateLimiter {
	return newRateLimiter(
		rateLimitRequestsPerMinute,
		rateLimitBurst,
		maxConcurrentPerClient,
		maxConcurrentTransfers,
		maxTrackedClients,
	)
}

func (l *rateLimiter) acquire(client string, now time.Time) (bool, time.Duration) {
	return l.acquireCost(client, 1, now)
}

func (l *rateLimiter) acquireCost(client string, cost int, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if cost < 1 || float64(cost) > l.burst {
		return false, time.Second
	}
	if now.After(l.nextCleanup) {
		l.cleanup(now)
		l.nextCleanup = now.Add(clientCleanupInterval)
	}
	if client == "" {
		client = "unknown"
	}

	state, exists := l.clients[client]
	if !exists {
		if len(l.clients) >= l.clientLimit {
			return false, time.Second
		}
		state = &clientRate{tokens: l.burst, refilled: now}
		l.clients[client] = state
	}

	state.lastSeen = now
	elapsed := now.Sub(state.refilled).Seconds()
	if elapsed > 0 {
		state.tokens = math.Min(l.burst, state.tokens+elapsed*l.requestsPerSec)
		state.refilled = now
	}

	if l.globalInFlight+cost > l.globalLimit || state.inFlight+cost > l.perClientLimit {
		return false, time.Second
	}
	if state.tokens < float64(cost) {
		wait := time.Duration(math.Ceil((float64(cost)-state.tokens)/l.requestsPerSec)) * time.Second
		if wait < time.Second {
			wait = time.Second
		}
		return false, wait
	}

	state.tokens -= float64(cost)
	state.inFlight += cost
	l.globalInFlight += cost
	return true, 0
}

func (l *rateLimiter) release(client string) {
	l.releaseCost(client, 1)
}

func (l *rateLimiter) releaseCost(client string, cost int) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if state, exists := l.clients[client]; exists && state.inFlight >= cost {
		state.inFlight -= cost
		l.globalInFlight -= cost
	}
}

func (l *rateLimiter) cleanup(now time.Time) {
	for client, state := range l.clients {
		if state.inFlight == 0 && now.Sub(state.lastSeen) > clientStateTTL {
			delete(l.clients, client)
		}
	}
}

func limitTransfers(next http.Handler, limiter *rateLimiter, trustedProxyCount int) http.Handler {
	return limitTransfersWithCost(next, limiter, trustedProxyCount, 1)
}

func limitTransferPair(next http.Handler, limiter *rateLimiter, trustedProxyCount int) http.Handler {
	return limitTransfersWithCost(next, limiter, trustedProxyCount, 2)
}

func limitTransfersWithCost(next http.Handler, limiter *rateLimiter, trustedProxyCount, cost int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		client := clientAddress(r, trustedProxyCount)
		allowed, retryAfter := limiter.acquireCost(client, cost, time.Now())
		if !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retryAfter.Seconds()))))
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "too many speed-test requests; retry later", http.StatusTooManyRequests)
			return
		}
		defer limiter.releaseCost(client, cost)
		next.ServeHTTP(w, r)
	})
}

func clientAddress(r *http.Request, trustedProxyCount int) string {
	if trustedProxyCount > 0 {
		forwarded := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		clientIndex := len(forwarded) - trustedProxyCount - 1
		if clientIndex < 0 {
			return "unknown"
		}
		ip := net.ParseIP(strings.TrimSpace(forwarded[clientIndex]))
		if ip == nil {
			return "unknown"
		}
		return ip.String()
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return "unknown"
	}
	return ip.String()
}

func TrustedProxyCountFromEnv() (int, error) {
	value, configured := os.LookupEnv("TRUSTED_PROXY_COUNT")
	if !configured {
		return 0, nil
	}
	count, err := strconv.Atoi(value)
	if err != nil || count < 0 || count > 16 {
		return 0, fmt.Errorf("TRUSTED_PROXY_COUNT must be an integer from 0 to 16, got %q", value)
	}
	return count, nil
}
