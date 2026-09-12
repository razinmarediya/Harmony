# Phase 2: Backend Search-by-Name Endpoint Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a `GET /search?q=...` endpoint to the Go server so a user can find a track's `track_id` by title/artist text, since `/similar` currently requires a `track_id` the user has no way of knowing — this is the missing link between "a user searches for a song they like" (project description) and the existing `/similar` k-NN endpoint.

**Architecture:** Add a pure `search(query, limit)` method on the existing `*Catalog` type (`server/main.go`) that does a case-insensitive substring match against `TrackName`/`Artists`, plus a `searchHandler` that wraps it for HTTP, mirroring the existing `nearestNeighbors`/`similarHandler` split already in the file. No new files, no new dependencies, no changes to the pipeline or data format.

**Tech Stack:** Go 1.22 standard library only (`net/http`, `net/http/httptest`, `strings`, `encoding/json`) — no new modules.

**Spec:** No separate spec file — scope is Phase 2 from the roadmap agreed in conversation ("Backend: search by name, not just track_id"), which implements the "user searches for a song" flow from the Harmony project description.

## Global Constraints

- No new Go modules — everything needed is in the standard library already imported or trivially added (`strings`).
- Search must be case-insensitive (users won't match Spotify's exact capitalization).
- Response shape must NOT include the 9-dimension `vector` field — that's internal to similarity scoring and would bloat the payload for a search-as-you-type UI.
- Default result limit is 20; caller may override via `?limit=`, hard-capped at 100 to prevent a client from requesting the whole 81K-track catalog in one response.

---

## File Structure

- Modify: `server/main.go` — add `SearchResult` struct, `(*Catalog).search` method, `searchHandler`, and register the `/search` route in `main()`.
- Create: `server/main_test.go` — unit tests for `search` and HTTP-level tests for `searchHandler`, using an in-memory fixture catalog (no dependency on the real 26MB `features.json`).
- Modify: `README.md` — add a `curl` example showing `/search` used to find a `track_id` before calling `/similar`, replacing the current workaround (`head -2 data/spotify-tracks.csv | ...`) which requires the user to have the raw CSV.

---

### Task 1: `search` method with unit tests

**Files:**
- Modify: `server/main.go`
- Create: `server/main_test.go`

**Interfaces:**
- Consumes: existing `Catalog` struct (`server/main.go:43-46`, fields `tracks []Track`, `idIndex map[string]int`) and `Track` struct (`server/main.go:24-30`, fields `TrackID`, `TrackName`, `Artists`, `Genre`, `Vector`).
- Produces: `SearchResult` struct (`TrackID`, `TrackName`, `Artists`, `Genre` — all `string`, JSON tags matching `Match`'s style) and `func (c *Catalog) search(query string, limit int) []SearchResult`. Task 2 consumes both.

- [ ] **Step 1: Write the failing tests**

Create `server/main_test.go`:

```go
package main

import "testing"

func fixtureCatalog() *Catalog {
	tracks := []Track{
		{TrackID: "1", TrackName: "Bohemian Rhapsody", Artists: "Queen", Genre: "rock"},
		{TrackID: "2", TrackName: "Yesterday", Artists: "The Beatles", Genre: "pop"},
		{TrackID: "3", TrackName: "Radio Ga Ga", Artists: "Queen", Genre: "rock"},
		{TrackID: "4", TrackName: "Someone Like You", Artists: "Adele", Genre: "pop"},
	}
	idIndex := make(map[string]int, len(tracks))
	for i, t := range tracks {
		idIndex[t.TrackID] = i
	}
	return &Catalog{tracks: tracks, idIndex: idIndex}
}

func TestSearch_MatchesByTrackNameCaseInsensitive(t *testing.T) {
	c := fixtureCatalog()
	results := c.search("bohemian", 20)
	if len(results) != 1 || results[0].TrackID != "1" {
		t.Fatalf("expected 1 result with TrackID 1, got %+v", results)
	}
}

func TestSearch_MatchesByArtist(t *testing.T) {
	c := fixtureCatalog()
	results := c.search("queen", 20)
	if len(results) != 2 {
		t.Fatalf("expected 2 results for artist match, got %d: %+v", len(results), results)
	}
}

func TestSearch_RespectsLimit(t *testing.T) {
	c := fixtureCatalog()
	results := c.search("a", 2) // matches Bohemian Rhapsody, Radio Ga Ga, Someone Like You, Adele-containing rows
	if len(results) != 2 {
		t.Fatalf("expected limit of 2 results, got %d: %+v", len(results), results)
	}
}

func TestSearch_NoMatchesReturnsEmptySlice(t *testing.T) {
	c := fixtureCatalog()
	results := c.search("nonexistent track title zzz", 20)
	if len(results) != 0 {
		t.Fatalf("expected 0 results, got %d: %+v", len(results), results)
	}
}

func TestSearch_ResultDoesNotIncludeVector(t *testing.T) {
	// SearchResult must not expose a Vector field at all -- compile-time
	// check: if this test compiles and the struct literal below has no
	// Vector field, the type doesn't carry it.
	c := fixtureCatalog()
	results := c.search("queen", 20)
	want := SearchResult{TrackID: "1", TrackName: "Bohemian Rhapsody", Artists: "Queen", Genre: "rock"}
	if results[0] != want {
		t.Fatalf("expected %+v, got %+v", want, results[0])
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd "C:/spotify-recommender/server" && go test ./... -run TestSearch -v`
Expected: FAIL — compile error, `SearchResult` and `search` are undefined.

- [ ] **Step 3: Implement `SearchResult` and `search` in `server/main.go`**

Add `"strings"` to the import block (`server/main.go:9-21`), then add after the `Match` struct definition (`server/main.go:32-39`):

```go
// SearchResult is a lightweight match returned by text search -- no
// Vector field, since search results are for picking a track_id, not
// for similarity scoring.
type SearchResult struct {
	TrackID   string `json:"track_id"`
	TrackName string `json:"track_name"`
	Artists   string `json:"artists"`
	Genre     string `json:"genre"`
}
```

Add after the `nearestNeighbors` method (`server/main.go:84-152`):

```go
// search does a case-insensitive substring match against track name and
// artists, returning up to limit results in catalog order.
func (c *Catalog) search(query string, limit int) []SearchResult {
	q := strings.ToLower(query)
	results := make([]SearchResult, 0, limit)
	for _, t := range c.tracks {
		if strings.Contains(strings.ToLower(t.TrackName), q) || strings.Contains(strings.ToLower(t.Artists), q) {
			results = append(results, SearchResult{
				TrackID:   t.TrackID,
				TrackName: t.TrackName,
				Artists:   t.Artists,
				Genre:     t.Genre,
			})
			if len(results) >= limit {
				break
			}
		}
	}
	return results
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd "C:/spotify-recommender/server" && go test ./... -run TestSearch -v`
Expected: PASS for all 5 tests.

- [ ] **Step 5: Commit**

```bash
cd "C:/spotify-recommender"
git add server/main.go server/main_test.go
git commit -m "Add Catalog.search for case-insensitive track/artist text search"
```

---

### Task 2: `searchHandler` HTTP endpoint with tests

**Files:**
- Modify: `server/main.go`
- Modify: `server/main_test.go`

**Interfaces:**
- Consumes: `(*Catalog).search(query string, limit int) []SearchResult` from Task 1.
- Produces: `func (c *Catalog) searchHandler(w http.ResponseWriter, r *http.Request)`, registered on `/search` in `main()`. No later task depends on this, but it completes the "search then look up similar" flow the frontend (Phase 3) will call.

- [ ] **Step 1: Write the failing tests**

Add to `server/main_test.go` (add `"net/http"`, `"net/http/httptest"` to imports):

```go
func TestSearchHandler_MissingQueryReturns400(t *testing.T) {
	c := fixtureCatalog()
	req := httptest.NewRequest(http.MethodGet, "/search", nil)
	rec := httptest.NewRecorder()

	c.searchHandler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestSearchHandler_ReturnsJSONResults(t *testing.T) {
	c := fixtureCatalog()
	req := httptest.NewRequest(http.MethodGet, "/search?q=queen", nil)
	rec := httptest.NewRecorder()

	c.searchHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var body struct {
		Query   string         `json:"query"`
		Results []SearchResult `json:"results"`
		Count   int            `json:"count"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if body.Count != 2 || len(body.Results) != 2 {
		t.Fatalf("expected 2 results, got %+v", body)
	}
}

func TestSearchHandler_LimitCappedAt100(t *testing.T) {
	c := fixtureCatalog()
	req := httptest.NewRequest(http.MethodGet, "/search?q=a&limit=999", nil)
	rec := httptest.NewRecorder()

	c.searchHandler(rec, req)

	var body struct {
		Results []SearchResult `json:"results"`
	}
	json.NewDecoder(rec.Body).Decode(&body)
	if len(body.Results) > 100 {
		t.Fatalf("expected at most 100 results, got %d", len(body.Results))
	}
}
```

Also add `"encoding/json"` to `server/main_test.go`'s imports if not already present (it's needed to decode `rec.Body` in the second test).

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd "C:/spotify-recommender/server" && go test ./... -run TestSearchHandler -v`
Expected: FAIL — compile error, `searchHandler` is undefined.

- [ ] **Step 3: Implement `searchHandler` and register the route**

Add after `similarHandler` (`server/main.go:154-186`):

```go
const maxSearchLimit = 100

func (c *Catalog) searchHandler(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		http.Error(w, "missing q query param", http.StatusBadRequest)
		return
	}

	limit := 20
	if lStr := r.URL.Query().Get("limit"); lStr != "" {
		if parsed, err := strconv.Atoi(lStr); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	if limit > maxSearchLimit {
		limit = maxSearchLimit
	}

	results := c.search(q, limit)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"query":   q,
		"results": results,
		"count":   len(results),
	})
}
```

In `main()` (`server/main.go:193-215`), register the route next to the existing ones:

```go
	http.HandleFunc("/similar", catalog.similarHandler)
	http.HandleFunc("/search", catalog.searchHandler)
	http.HandleFunc("/health", healthHandler)
```

- [ ] **Step 4: Run all tests to verify they pass**

Run: `cd "C:/spotify-recommender/server" && go test ./... -v`
Expected: PASS for every test in the file (Task 1's 5 tests + Task 2's 3 tests), no other test regressed.

- [ ] **Step 5: Update README with the new search flow**

In `README.md`, replace the workaround under "Quick start (Docker Compose)" (currently `head -2 data/spotify-tracks.csv | tail -1 | cut -d',' -f1`) with:

```bash
curl "http://localhost:8080/search?q=bohemian" | jq '.results[0].track_id'

curl "http://localhost:8080/similar?track_id=<TRACK_ID>&k=5"
```

- [ ] **Step 6: Commit**

```bash
cd "C:/spotify-recommender"
git add server/main.go server/main_test.go README.md
git commit -m "Add GET /search endpoint so users can find a track_id by name/artist"
git push
```

---

## Self-Review

**1. Spec coverage:** Phase 2's single roadmap item — "search by name, not just track_id" — is fully covered: Task 1 builds the matching logic, Task 2 exposes it over HTTP and wires it into the existing lookup-then-similar flow, with the README updated so the documented quick-start no longer depends on having the raw CSV on disk.

**2. Placeholder scan:** No TBD/TODO markers; every step has runnable code and exact commands.

**3. Type consistency:** `SearchResult` (Task 1) is used identically in Task 2's handler and tests — same 4 fields, same JSON tags. `search(query string, limit int) []SearchResult` signature matches its call site in `searchHandler`. `maxSearchLimit` is defined once (Task 2 Step 3) and referenced only there and in its own test.
