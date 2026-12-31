package helper

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

const (
	maxTransferBytes = 64 << 20
	defaultTransfer  = 8 << 20
)

type transferResult struct {
	Bytes         int64   `json:"bytes"`
	DurationMS    float64 `json:"durationMs"`
	BitsPerSecond float64 `json:"bitsPerSecond"`
}

func NewHandler() http.Handler {
	return NewHandlerWithTrustedProxyCount(0)
}

func NewHandlerWithTrustedProxyCount(trustedProxyCount int) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", health)
	limiter := newDefaultRateLimiter()
	mux.Handle("GET /v1/download", limitTransfers(http.HandlerFunc(download), limiter, trustedProxyCount))
	mux.Handle("POST /v1/upload", limitTransfers(http.HandlerFunc(upload), limiter, trustedProxyCount))
	return mux
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func download(w http.ResponseWriter, r *http.Request) {
	size, err := transferSize(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if _, err := io.CopyN(w, payloadReader{}, size); err != nil {
		// The client may cancel a test mid-transfer; the HTTP server records the
		// connection failure and the client treats an incomplete body as a failure.
		return
	}
}

func upload(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > maxTransferBytes {
		http.Error(w, "transfer exceeds 64 MiB limit", http.StatusRequestEntityTooLarge)
		return
	}
	if contentType := r.Header.Get("Content-Type"); contentType != "application/octet-stream" {
		http.Error(w, "Content-Type must be application/octet-stream", http.StatusUnsupportedMediaType)
		return
	}

	start := time.Now()
	body := http.MaxBytesReader(w, r.Body, maxTransferBytes)
	n, err := io.Copy(io.Discard, body)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			http.Error(w, "transfer exceeds 64 MiB limit", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "could not read upload body", http.StatusBadRequest)
		return
	}

	writeJSON(w, result(n, time.Since(start)))
}

func transferSize(r *http.Request) (int64, error) {
	values := r.URL.Query()["bytes"]
	if len(values) == 0 {
		return defaultTransfer, nil
	}
	if len(values) != 1 {
		return 0, fmt.Errorf("specify bytes once")
	}

	size, err := strconv.ParseInt(values[0], 10, 64)
	if err != nil || size < 1 || size > maxTransferBytes {
		return 0, fmt.Errorf("bytes must be between 1 and %d", maxTransferBytes)
	}
	return size, nil
}

func result(n int64, elapsed time.Duration) transferResult {
	if elapsed <= 0 {
		elapsed = time.Nanosecond
	}
	seconds := elapsed.Seconds()
	return transferResult{
		Bytes:         n,
		DurationMS:    float64(elapsed) / float64(time.Millisecond),
		BitsPerSecond: float64(n) * 8 / seconds,
	}
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		// A client that disconnects while receiving the small result needs no
		// further response; the test client will report its failed request.
		return
	}
}

type payloadReader struct{}

func (payloadReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = byte((i*31 + 17) % 251)
	}
	return len(p), nil
}
