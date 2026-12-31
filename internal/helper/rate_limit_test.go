package helper

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestRateLimiterAppliesBurstAndRefill(t *testing.T) {
	limiter := newRateLimiter(5, 2, 2, 16, 10)
	now := time.Now()

	for range 2 {
		allowed, _ := limiter.acquire("192.0.2.1", now)
		if !allowed {
			t.Fatal("request within burst was rejected")
		}
		limiter.release("192.0.2.1")
	}

	allowed, retryAfter := limiter.acquire("192.0.2.1", now)
	if allowed {
		t.Fatal("request over burst was allowed")
	}
	if retryAfter <= 0 {
		t.Fatalf("retryAfter = %s, want positive duration", retryAfter)
	}

	allowed, _ = limiter.acquire("192.0.2.1", now.Add(12*time.Second))
	if !allowed {
		t.Fatal("request after token refill was rejected")
	}
}

func TestRateLimiterReservesTransferPairAtomically(t *testing.T) {
	limiter := newRateLimiter(5, 2, 2, 16, 10)
	now := time.Now()

	if allowed, _ := limiter.acquireCost("192.0.2.1", 2, now); !allowed {
		t.Fatal("request with the full pair budget was rejected")
	}
	limiter.releaseCost("192.0.2.1", 2)

	if allowed, retryAfter := limiter.acquireCost("192.0.2.1", 2, now.Add(12*time.Second)); allowed {
		t.Fatal("request with only one refilled token was allowed")
	} else if retryAfter <= 0 {
		t.Fatalf("retryAfter = %s, want positive duration", retryAfter)
	}

	if allowed, _ := limiter.acquireCost("192.0.2.1", 2, now.Add(24*time.Second)); !allowed {
		t.Fatal("request after the full pair budget refilled was rejected")
	}
}

func TestRateLimiterLimitsConcurrentRequests(t *testing.T) {
	limiter := newRateLimiter(5, 2, 1, 1, 10)
	now := time.Now()
	allowed, _ := limiter.acquire("192.0.2.1", now)
	if !allowed {
		t.Fatal("first request was rejected")
	}
	if allowed, _ := limiter.acquire("192.0.2.1", now); allowed {
		t.Fatal("second in-flight request from the same client was allowed")
	}
	if allowed, _ := limiter.acquire("192.0.2.2", now); allowed {
		t.Fatal("request over the global concurrency limit was allowed")
	}

	limiter.release("192.0.2.1")
	if allowed, _ := limiter.acquire("192.0.2.2", now.Add(time.Second)); !allowed {
		t.Fatal("request after a concurrent slot was released was rejected")
	}
}

func TestClientAddressUsesConfiguredTrustedProxyChain(t *testing.T) {
	request := httptest.NewRequest("GET", "/v1/download", nil)
	request.RemoteAddr = "192.0.2.10:1234"
	request.Header.Set("X-Forwarded-For", "203.0.113.99, 198.51.100.20, 192.0.2.30")

	if got := clientAddress(request, 0); got != "192.0.2.10" {
		t.Fatalf("without trusted proxies, clientAddress() = %q", got)
	}
	if got := clientAddress(request, 1); got != "198.51.100.20" {
		t.Fatalf("with one trusted proxy, clientAddress() = %q", got)
	}
}

func TestDownloadRateLimitReturns429(t *testing.T) {
	handler := NewHandler()
	for i := 0; i < rateLimitBurst; i++ {
		request := httptest.NewRequest("GET", "/v1/download?bytes=1", nil)
		request.RemoteAddr = "192.0.2.1:1234"
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != 200 {
			t.Fatalf("request %d status = %d, want 200", i+1, recorder.Code)
		}
	}

	request := httptest.NewRequest("GET", "/v1/download?bytes=1", nil)
	request.RemoteAddr = "192.0.2.1:1234"
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != 429 {
		t.Fatalf("status = %d, want 429", recorder.Code)
	}
	if recorder.Header().Get("Retry-After") == "" {
		t.Fatal("missing Retry-After header")
	}
}

func TestTrustedProxyCountFromEnv(t *testing.T) {
	t.Setenv("TRUSTED_PROXY_COUNT", "2")
	got, err := TrustedProxyCountFromEnv()
	if err != nil {
		t.Fatalf("TrustedProxyCountFromEnv() error = %v", err)
	}
	if got != 2 {
		t.Fatalf("TrustedProxyCountFromEnv() = %d, want 2", got)
	}

	t.Setenv("TRUSTED_PROXY_COUNT", "invalid")
	if _, err := TrustedProxyCountFromEnv(); err == nil {
		t.Fatal("TrustedProxyCountFromEnv() with invalid value, want error")
	}
}
