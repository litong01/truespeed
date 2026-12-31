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
	mux.Handle("POST /v1/speed-test", limitTransferPair(http.HandlerFunc(speedTest), limiter, trustedProxyCount))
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
	start := time.Now()
	n, ok := readUploadBody(w, r)
	if !ok {
		return
	}

	writeJSON(w, result(n, time.Since(start)))
}

func speedTest(w http.ResponseWriter, r *http.Request) {
	downloadSize, err := transferSizeParam(r, "downloadBytes", defaultTransfer)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	n, ok := readUploadBody(w, r)
	if !ok {
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(downloadSize, 10))
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Speed-Test-Upload-Bytes", strconv.FormatInt(n, 10))
	w.WriteHeader(http.StatusOK)
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	if _, err := io.CopyN(w, payloadReader{}, downloadSize); err != nil {
		return
	}
}

func readUploadBody(w http.ResponseWriter, r *http.Request) (int64, bool) {
	if r.ContentLength > maxTransferBytes {
		http.Error(w, "transfer exceeds 64 MiB limit", http.StatusRequestEntityTooLarge)
		return 0, false
	}
	if contentType := r.Header.Get("Content-Type"); contentType != "application/octet-stream" {
		http.Error(w, "Content-Type must be application/octet-stream", http.StatusUnsupportedMediaType)
		return 0, false
	}

	body := http.MaxBytesReader(w, r.Body, maxTransferBytes)
	n, err := io.Copy(io.Discard, body)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			http.Error(w, "transfer exceeds 64 MiB limit", http.StatusRequestEntityTooLarge)
			return 0, false
		}
		http.Error(w, "could not read upload body", http.StatusBadRequest)
		return 0, false
	}
	return n, true
}

func transferSize(r *http.Request) (int64, error) {
	return transferSizeParam(r, "bytes", defaultTransfer)
}

func transferSizeParam(r *http.Request, parameter string, defaultSize int64) (int64, error) {
	values := r.URL.Query()[parameter]
	if len(values) == 0 {
		return defaultSize, nil
	}
	if len(values) != 1 {
		return 0, fmt.Errorf("specify %s once", parameter)
	}

	size, err := strconv.ParseInt(values[0], 10, 64)
	if err != nil || size < 1 || size > maxTransferBytes {
		return 0, fmt.Errorf("%s must be between 1 and %d", parameter, maxTransferBytes)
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
