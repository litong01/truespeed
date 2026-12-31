package helper

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestDownloadWritesRequestedBytes(t *testing.T) {
	handler := NewHandler()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/download?bytes=1024", nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got := recorder.Header().Get("Content-Length"); got != "1024" {
		t.Fatalf("Content-Length = %q, want 1024", got)
	}
	if got := recorder.Body.Len(); got != 1024 {
		t.Fatalf("body length = %d, want 1024", got)
	}
	if recorder.Header().Get("Cache-Control") != "no-store, no-transform" {
		t.Fatalf("unexpected Cache-Control: %q", recorder.Header().Get("Cache-Control"))
	}
}

func TestDownloadRejectsInvalidSizes(t *testing.T) {
	for _, size := range []string{"0", "-1", strconv.FormatInt(maxTransferBytes+1, 10), "nope"} {
		t.Run(size, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			NewHandler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/download?bytes="+size, nil))
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
			}
		})
	}
}

func TestUploadReturnsMeasuredByteCount(t *testing.T) {
	payload := bytes.Repeat([]byte("x"), 4096)
	request := httptest.NewRequest(http.MethodPost, "/v1/upload", bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/octet-stream")
	recorder := httptest.NewRecorder()
	NewHandler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	var result transferResult
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if result.Bytes != int64(len(payload)) {
		t.Fatalf("bytes = %d, want %d", result.Bytes, len(payload))
	}
	if result.DurationMS <= 0 || result.BitsPerSecond <= 0 {
		t.Fatalf("expected positive measurements, got %+v", result)
	}
}

func TestSpeedTestReturnsUploadCountAndDownloadBody(t *testing.T) {
	payload := bytes.Repeat([]byte("x"), 4096)
	request := httptest.NewRequest(http.MethodPost, "/v1/speed-test?downloadBytes=1024", bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/octet-stream")
	recorder := httptest.NewRecorder()
	NewHandler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	if got := recorder.Header().Get("X-Speed-Test-Upload-Bytes"); got != strconv.Itoa(len(payload)) {
		t.Fatalf("upload byte count = %q, want %d", got, len(payload))
	}
	if got := recorder.Header().Get("Content-Length"); got != "1024" {
		t.Fatalf("Content-Length = %q, want 1024", got)
	}
	if got := recorder.Body.Len(); got != 1024 {
		t.Fatalf("download body length = %d, want 1024", got)
	}
	if recorder.Header().Get("Cache-Control") != "no-store, no-transform" {
		t.Fatalf("unexpected Cache-Control: %q", recorder.Header().Get("Cache-Control"))
	}
}

func TestSpeedTestRejectsInvalidDownloadSizes(t *testing.T) {
	for _, size := range []string{"0", "-1", strconv.FormatInt(maxTransferBytes+1, 10), "nope"} {
		t.Run(size, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/v1/speed-test?downloadBytes="+size, bytes.NewReader([]byte("data")))
			request.Header.Set("Content-Type", "application/octet-stream")
			recorder := httptest.NewRecorder()
			NewHandler().ServeHTTP(recorder, request)
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
			}
		})
	}
}

func TestSpeedTestRateLimitRejectsWholePairBeforeTransfer(t *testing.T) {
	handler := NewHandler()
	request := httptest.NewRequest(http.MethodPost, "/v1/speed-test", bytes.NewReader([]byte("test")))
	request.RemoteAddr = "192.0.2.1:1234"
	request.Header.Set("Content-Type", "application/octet-stream")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("first request status = %d, want %d", recorder.Code, http.StatusOK)
	}

	request = httptest.NewRequest(http.MethodPost, "/v1/speed-test", bytes.NewReader([]byte("test")))
	request.RemoteAddr = "192.0.2.1:1234"
	request.Header.Set("Content-Type", "application/octet-stream")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("second request status = %d, want %d", recorder.Code, http.StatusTooManyRequests)
	}
	if got := recorder.Header().Get("Retry-After"); got == "" {
		t.Fatal("rate-limited request missing Retry-After")
	}
	if got := recorder.Body.Len(); got == 0 {
		t.Fatal("rate-limited request missing error body")
	}
}

func TestUploadRejectsMissingContentType(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/v1/upload", bytes.NewReader([]byte("data")))
	recorder := httptest.NewRecorder()
	NewHandler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnsupportedMediaType)
	}
}

func TestUploadRejectsOversizedContentLength(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/v1/upload", nil)
	request.Header.Set("Content-Type", "application/octet-stream")
	request.ContentLength = maxTransferBytes + 1
	recorder := httptest.NewRecorder()
	NewHandler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusRequestEntityTooLarge)
	}
}

func TestHealthEndpoint(t *testing.T) {
	recorder := httptest.NewRecorder()
	NewHandler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/health", nil))
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNoContent)
	}
}
