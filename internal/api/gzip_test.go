package api

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGzipCompressesJSONAndSkipsBinaryDownloads(t *testing.T) {
	srv, _, _ := setupAuditServer(t)
	h := srv.Handler()

	// 1. JSON endpoint with Accept-Encoding: gzip -> returns valid gzip-compressed JSON
	req := httptest.NewRequest(http.MethodGet, "/api/system/health", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected Content-Encoding: gzip on JSON response, got %q", w.Header().Get("Content-Encoding"))
	}
	gr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatalf("failed to open gzip stream: %v", err)
	}
	defer gr.Close()
	raw, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("failed to decompress gzip body: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil || payload["status"] != "ok" {
		t.Fatalf("unexpected decompressed JSON payload: err=%v body=%s", err, string(raw))
	}

	// 2. Request without Accept-Encoding: gzip -> uncompressed JSON
	req2 := httptest.NewRequest(http.MethodGet, "/api/system/health", nil)
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, req2)
	if w2.Header().Get("Content-Encoding") != "" {
		t.Fatalf("expected uncompressed response when client omits Accept-Encoding, got %q", w2.Header().Get("Content-Encoding"))
	}

	// 3. Binary file download path must bypass gzip middleware even when Accept-Encoding: gzip is set
	req3 := httptest.NewRequest(http.MethodGet, "/api/files/nonexistent_id", nil)
	req3.Header.Set("Accept-Encoding", "gzip")
	w3 := httptest.NewRecorder()
	h.ServeHTTP(w3, req3)
	if w3.Header().Get("Content-Encoding") == "gzip" {
		t.Fatal("expected /api/files/ path to bypass gzip middleware")
	}
}

func TestHTTPPanicRecoveryReturns500(t *testing.T) {
	panicking := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("simulated unexpected panic")
	})
	h := withPanicRecovery(panicking)
	req := httptest.NewRequest(http.MethodGet, "/api/boom", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 after panic recovery, got %d", w.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body["error"] != "INTERNAL_ERROR" {
		t.Fatalf("unexpected panic recovery body: %s", w.Body.String())
	}
}
