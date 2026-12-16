package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecommendHandler_OversizedBodyReturns413(t *testing.T) {
	c := fixtureCatalog()
	// A syntactically valid body that only exceeds the size cap, so the
	// 413 can only come from MaxBytesReader, not from a JSON parse error.
	body := `{"track_ids":["1"],"padding":"` + strings.Repeat("x", maxRecommendBodyBytes) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/recommend", strings.NewReader(body))
	rec := httptest.NewRecorder()

	c.recommendHandler(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRecommendHandler_BodyUnderCapIsAccepted(t *testing.T) {
	c := fixtureCatalog()
	req := httptest.NewRequest(http.MethodPost, "/recommend", bytes.NewBufferString(`{"track_ids":["1"],"k":2}`))
	rec := httptest.NewRecorder()

	c.recommendHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestSearchHandler_OverlongQueryReturns400(t *testing.T) {
	c := fixtureCatalog()
	req := httptest.NewRequest(http.MethodGet, "/search?q="+strings.Repeat("a", maxQueryLen+1), nil)
	rec := httptest.NewRecorder()

	c.searchHandler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestSearchHandler_QueryAtMaxLenIsAccepted(t *testing.T) {
	c := fixtureCatalog()
	req := httptest.NewRequest(http.MethodGet, "/search?q="+strings.Repeat("a", maxQueryLen), nil)
	rec := httptest.NewRecorder()

	c.searchHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}

func TestRoutes_WiresEveryEndpoint(t *testing.T) {
	s := newServer(config{MaxScans: 8})
	s.setCatalog(fixtureCatalog())
	srv := httptest.NewServer(s.handler())
	defer srv.Close()

	cases := map[string]int{
		"/health":              http.StatusOK,
		"/search?q=queen":      http.StatusOK,
		"/similar?track_id=1":  http.StatusOK,
		"/track?track_id=1":    http.StatusOK,
		"/genre-clusters":      http.StatusServiceUnavailable, // fixture has no clusters loaded
		"/mood?name=chill":     http.StatusServiceUnavailable, // fixture has no normalization loaded
		"/recommend":           http.StatusMethodNotAllowed,   // GET on a POST-only route
		"/definitely-not-real": http.StatusNotFound,
	}
	for path, want := range cases {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("GET %s: expected %d, got %d", path, want, resp.StatusCode)
		}
	}
}
