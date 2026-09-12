// spotify-recommender server
//
// Loads the flat feature-vector export produced by pipeline/clean_and_export.py
// and serves a k-NN similarity search over it. The search fans out across
// goroutines so it scales with CPU cores instead of scanning the whole
// catalog on a single thread -- this is the piece worth benchmarking.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Track is one row of the exported feature file.
type Track struct {
	TrackID      string    `json:"track_id"`
	TrackName    string    `json:"track_name"`
	Artists      string    `json:"artists"`
	Genre        string    `json:"genre"`
	Vector       []float64 `json:"vector"`
	TempoBPM     float64   `json:"tempo_bpm"`
	Energy       int       `json:"energy"`
	Danceability int       `json:"danceability"`
	Valence      int       `json:"valence"`
}

// Match is a scored search result returned to the client. It carries the
// raw (non-normalized) audio features alongside the score so the frontend
// can show what actually drove the match, not just a bare number.
type Match struct {
	TrackID      string  `json:"track_id"`
	TrackName    string  `json:"track_name"`
	Artists      string  `json:"artists"`
	Genre        string  `json:"genre"`
	Score        float64 `json:"score"`
	TempoBPM     float64 `json:"tempo_bpm"`
	Energy       int     `json:"energy"`
	Danceability int     `json:"danceability"`
	Valence      int     `json:"valence"`
}

// SearchResult is a lightweight match returned by text search -- no
// Vector field, since search results are for picking a track_id, not
// for similarity scoring.
type SearchResult struct {
	TrackID   string `json:"track_id"`
	TrackName string `json:"track_name"`
	Artists   string `json:"artists"`
	Genre     string `json:"genre"`
}

// Catalog holds the full track list plus an id -> index lookup, built once
// at startup and read-only afterward (safe to share across goroutines).
type Catalog struct {
	tracks  []Track
	idIndex map[string]int
}

func loadCatalog(path string) (*Catalog, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening feature file: %w", err)
	}
	defer f.Close()

	var tracks []Track
	if err := json.NewDecoder(f).Decode(&tracks); err != nil {
		return nil, fmt.Errorf("decoding feature file: %w", err)
	}

	idIndex := make(map[string]int, len(tracks))
	for i, t := range tracks {
		idIndex[t.TrackID] = i
	}
	return &Catalog{tracks: tracks, idIndex: idIndex}, nil
}

func cosineSimilarity(a, b []float64) float64 {
	var dot, normA, normB float64
	for i := range a {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

// nearestNeighbors runs the similarity search in parallel across
// runtime.NumCPU() goroutines, each scanning a contiguous slice of the
// catalog, then merges the per-worker top-k candidates into a single
// ranked result.
func (c *Catalog) nearestNeighbors(targetIdx, k int) []Match {
	target := c.tracks[targetIdx].Vector
	numWorkers := runtime.NumCPU()
	n := len(c.tracks)
	chunkSize := (n + numWorkers - 1) / numWorkers

	type scored struct {
		idx   int
		score float64
	}

	resultsCh := make(chan []scored, numWorkers)
	var wg sync.WaitGroup

	for w := 0; w < numWorkers; w++ {
		start := w * chunkSize
		end := start + chunkSize
		if start >= n {
			continue
		}
		if end > n {
			end = n
		}

		wg.Add(1)
		go func(start, end int) {
			defer wg.Done()
			local := make([]scored, 0, end-start)
			for i := start; i < end; i++ {
				if i == targetIdx {
					continue
				}
				local = append(local, scored{i, cosineSimilarity(target, c.tracks[i].Vector)})
			}
			sort.Slice(local, func(a, b int) bool { return local[a].score > local[b].score })
			if len(local) > k {
				local = local[:k]
			}
			resultsCh <- local
		}(start, end)
	}

	go func() {
		wg.Wait()
		close(resultsCh)
	}()

	var merged []scored
	for r := range resultsCh {
		merged = append(merged, r...)
	}
	sort.Slice(merged, func(a, b int) bool { return merged[a].score > merged[b].score })
	if len(merged) > k {
		merged = merged[:k]
	}

	out := make([]Match, len(merged))
	for i, s := range merged {
		t := c.tracks[s.idx]
		out[i] = Match{
			TrackID:      t.TrackID,
			TrackName:    t.TrackName,
			Artists:      t.Artists,
			Genre:        t.Genre,
			Score:        s.score,
			TempoBPM:     t.TempoBPM,
			Energy:       t.Energy,
			Danceability: t.Danceability,
			Valence:      t.Valence,
		}
	}
	return out
}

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

func (c *Catalog) similarHandler(w http.ResponseWriter, r *http.Request) {
	trackID := r.URL.Query().Get("track_id")
	if trackID == "" {
		http.Error(w, "missing track_id query param", http.StatusBadRequest)
		return
	}
	k := 10
	if kStr := r.URL.Query().Get("k"); kStr != "" {
		if parsed, err := strconv.Atoi(kStr); err == nil && parsed > 0 {
			k = parsed
		}
	}

	idx, ok := c.idIndex[trackID]
	if !ok {
		http.Error(w, "track_id not found", http.StatusNotFound)
		return
	}

	start := time.Now()
	matches := c.nearestNeighbors(idx, k)
	elapsed := time.Since(start)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Search-Time-Ms", fmt.Sprintf("%.2f", float64(elapsed.Microseconds())/1000))
	json.NewEncoder(w).Encode(map[string]any{
		"track_id":     trackID,
		"seed_track":   c.tracks[idx].TrackName,
		"results":      matches,
		"search_ms":    float64(elapsed.Microseconds()) / 1000,
		"catalog_size": len(c.tracks),
	})
}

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

// withCORS allows the Next.js frontend (a different origin in dev and
// prod) to call this API directly. GET-only, no credentials, so a
// wildcard origin is safe here.
func withCORS(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next(w, r)
	}
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}

func main() {
	dataPath := os.Getenv("FEATURES_PATH")
	if dataPath == "" {
		dataPath = "data/features.json"
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("loading catalog from %s...", dataPath)
	catalog, err := loadCatalog(dataPath)
	if err != nil {
		log.Fatalf("failed to load catalog: %v", err)
	}
	log.Printf("loaded %d tracks, %d CPU workers available", len(catalog.tracks), runtime.NumCPU())

	http.HandleFunc("/similar", withCORS(catalog.similarHandler))
	http.HandleFunc("/search", withCORS(catalog.searchHandler))
	http.HandleFunc("/health", withCORS(healthHandler))

	log.Printf("listening on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}
