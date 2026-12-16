package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ---- readiness ------------------------------------------------------------

func TestServer_WarmingUpReturns503UntilCatalogLoads(t *testing.T) {
	s := newServer(config{MaxScans: 8})
	h := s.handler()

	for path, want := range map[string]int{
		"/health":         http.StatusOK,
		"/ready":          http.StatusServiceUnavailable,
		"/search?q=queen": http.StatusServiceUnavailable,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("before load, GET %s: expected %d, got %d", path, want, rec.Code)
		}
	}

	s.setCatalog(fixtureCatalog())
	for _, path := range []string{"/ready", "/search?q=queen"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("after load, GET %s: expected 200, got %d", path, rec.Code)
		}
	}
}

func TestServer_RootDescribesService(t *testing.T) {
	h := newServer(config{MaxScans: 8}).handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /: expected 200 even while warming up, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("GET /: expected application/json, got %q", ct)
	}
	var body struct {
		Service   string   `json:"service"`
		Endpoints []string `json:"endpoints"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("GET /: invalid JSON: %v", err)
	}
	if body.Service == "" || len(body.Endpoints) == 0 {
		t.Fatalf("GET /: expected service name and endpoints, got %+v", body)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	if rec.Code == http.StatusOK {
		t.Errorf("POST /: expected the info page to be GET-only, got 200")
	}
}

func TestServer_SetsSecurityHeaders(t *testing.T) {
	s := newServer(config{MaxScans: 8})
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected nosniff, got %q", got)
	}
}

// ---- CORS -----------------------------------------------------------------

func TestCORS_AllowlistEchoesOnlyAllowedOrigins(t *testing.T) {
	h := newCORSPolicy("https://harmony.example, https://other.example/").wrap(http.HandlerFunc(healthHandler))
	for origin, want := range map[string]string{
		"https://harmony.example": "https://harmony.example",
		"https://other.example":   "https://other.example",
		"https://evil.example":    "",
	} {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != want {
			t.Errorf("origin %s: expected %q, got %q", origin, want, got)
		}
	}
}

// ---- rate limiting --------------------------------------------------------

func TestRateLimiter_EnforcesBurstThenRefills(t *testing.T) {
	now := time.Unix(0, 0)
	l := newRateLimiter(2, 3, nil)
	l.now = func() time.Time { return now }

	for i := 0; i < 3; i++ {
		if ok, _ := l.allow("a"); !ok {
			t.Fatalf("request %d within burst was rejected", i)
		}
	}
	ok, wait := l.allow("a")
	if ok || wait <= 0 {
		t.Fatalf("expected rejection with a positive wait, got ok=%v wait=%v", ok, wait)
	}
	if ok, _ := l.allow("b"); !ok {
		t.Fatal("a different client should have its own bucket")
	}
	now = now.Add(500 * time.Millisecond) // 2/s refills one token
	if ok, _ := l.allow("a"); !ok {
		t.Fatal("expected a token to have refilled")
	}
}

func TestRateLimiter_Returns429WithRetryAfter(t *testing.T) {
	s := newServer(config{MaxScans: 8, RateLimitRPS: 1, RateLimitBurst: 1})
	s.setCatalog(fixtureCatalog())
	h := s.handler()

	get := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/search?q=queen", nil))
		return rec
	}
	if rec := get(); rec.Code != http.StatusOK {
		t.Fatalf("first request: expected 200, got %d", rec.Code)
	}
	rec := get()
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("second request: expected 429 with Retry-After, got %d %v", rec.Code, rec.Header())
	}
	// Health checks are never rate limited.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/health: expected 200, got %d", rec.Code)
	}
}

func TestClientIP_UsesRightmostForwardedFor(t *testing.T) {
	ip := clientIPFunc("X-Forwarded-For")
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "10.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "6.6.6.6, 203.0.113.7")
	if got := ip(req); got != "203.0.113.7" {
		t.Fatalf("expected the proxy-appended address, got %q", got)
	}

	req.Header.Set("X-Forwarded-For", "not-an-ip")
	if got := ip(req); got != "10.0.0.1" {
		t.Fatalf("expected fallback to RemoteAddr for a malformed header, got %q", got)
	}
	if got := clientIPFunc("")(req); got != "10.0.0.1" {
		t.Fatalf("with no header configured, expected RemoteAddr, got %q", got)
	}
}

// ---- scan concurrency -----------------------------------------------------

func TestScanLimiter_RejectsWhenSaturated(t *testing.T) {
	l := newScanLimiter(1, 10*time.Millisecond)
	l.slots <- struct{}{} // occupy the only slot
	h := l.wrap(http.HandlerFunc(healthHandler))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/similar?track_id=1", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when no scan slot frees up, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/track?track_id=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("non-scan endpoints shouldn't need a slot, got %d", rec.Code)
	}
}

// ---- data archive ---------------------------------------------------------

func buildArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func serveArchive(t *testing.T, body []byte, wantToken string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if wantToken != "" && r.Header.Get("Authorization") != "Bearer "+wantToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func sha(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestEnsureData_DownloadsVerifiesAndExtracts(t *testing.T) {
	body := buildArchive(t, map[string]string{"features.json": "[]", "vectors.bin": ""})
	srv := serveArchive(t, body, "s3cret")
	dir := t.TempDir()

	a := &dataArchive{URL: srv.URL, SHA256: sha(body), Token: "s3cret"}
	if err := ensureData(context.Background(), a, dir, []string{"features.json", "vectors.bin"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "features.json")); string(got) != "[]" {
		t.Fatalf("unexpected extracted contents %q", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatalf("expected only the two data files left behind, got %v", entries)
	}
}

func TestEnsureData_RejectsChecksumMismatch(t *testing.T) {
	body := buildArchive(t, map[string]string{"features.json": "[]", "vectors.bin": ""})
	srv := serveArchive(t, body, "")
	dir := t.TempDir()

	a := &dataArchive{URL: srv.URL, SHA256: strings.Repeat("0", 64)}
	err := ensureData(context.Background(), a, dir, []string{"features.json"})
	if err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatalf("expected a checksum mismatch error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "features.json")); err == nil {
		t.Fatal("nothing should be extracted from an unverified archive")
	}
}

func TestEnsureData_RejectsBadToken(t *testing.T) {
	body := buildArchive(t, map[string]string{"features.json": "[]"})
	srv := serveArchive(t, body, "right")
	a := &dataArchive{URL: srv.URL, SHA256: sha(body), Token: "wrong"}
	if err := ensureData(context.Background(), a, t.TempDir(), []string{"features.json"}); err == nil {
		t.Fatal("expected an error for a rejected token")
	}
}

func TestEnsureData_SkipsDownloadWhenFilesExist(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"features.json", "vectors.bin"} {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// An unreachable URL proves no request is made.
	a := &dataArchive{URL: "https://127.0.0.1:1/never", SHA256: strings.Repeat("0", 64)}
	if err := ensureData(context.Background(), a, dir, []string{"features.json", "vectors.bin"}); err != nil {
		t.Fatalf("expected no download when files exist, got %v", err)
	}
}

func TestExtractArchive_RejectsPathTraversalAndUnexpectedFiles(t *testing.T) {
	for _, name := range []string{"../escape.json", "/etc/passwd", "sub/features.json", "evil.sh"} {
		dir := t.TempDir()
		body := buildArchive(t, map[string]string{name: "x"})
		if err := extractArchive(bytes.NewReader(body), dir); err == nil {
			t.Errorf("%q: expected the archive to be rejected", name)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("%q: expected nothing written, got %v", name, entries)
		}
	}
}

func TestExtractArchive_RejectsSymlinks(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "features.json", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
	tw.Close()
	gz.Close()
	if err := extractArchive(&buf, t.TempDir()); err == nil {
		t.Fatal("expected a symlink entry to be rejected")
	}
}

func TestDataArchive_ValidatesConfig(t *testing.T) {
	good := strings.Repeat("a", 64)
	cases := []struct {
		a  dataArchive
		ok bool
	}{
		{dataArchive{URL: "https://example.com/d.tar.gz", SHA256: good}, true},
		{dataArchive{URL: "http://localhost:9000/d.tar.gz", SHA256: good}, true},
		{dataArchive{URL: "http://example.com/d.tar.gz", SHA256: good}, false}, // plain http off-host
		{dataArchive{URL: "https://example.com/d.tar.gz", SHA256: "abc"}, false},
		{dataArchive{URL: "https://example.com/d.tar.gz"}, false}, // checksum is mandatory
		{dataArchive{URL: "not a url", SHA256: good}, false},
	}
	for _, c := range cases {
		if err := c.a.validate(); (err == nil) != c.ok {
			t.Errorf("%+v: expected ok=%v, got err=%v", c.a, c.ok, err)
		}
	}
}
