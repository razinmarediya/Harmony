// spotify-recommender server
//
// Loads the flat feature-vector export produced by pipeline/clean_and_export.py
// and serves a k-NN similarity search over it. The search fans out across
// goroutines so it scales with CPU cores instead of scanning the whole
// catalog on a single thread -- this is the piece worth benchmarking.
package main

import (
	"container/heap"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// vectorDim is the number of audio features per track (see
// pipeline/clean_and_export.py's FEATURE_COLUMNS) -- the fixed row width
// of the flat vectors.bin file.
const vectorDim = 9

// Track is one row of the exported feature file. The feature vector itself
// lives in Catalog.vectors (a flat binary file, loaded separately) rather
// than here -- see Catalog.vectorAt.
type Track struct {
	TrackID      string  `json:"track_id"`
	TrackName    string  `json:"track_name"`
	Artists      string  `json:"artists"`
	Genre        string  `json:"genre"`
	TempoBPM     float64 `json:"tempo_bpm"`
	Energy       int     `json:"energy"`
	Danceability int     `json:"danceability"`
	Valence      int     `json:"valence"`
	ClusterID    int     `json:"cluster_id"`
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
	TrackID      string  `json:"track_id"`
	TrackName    string  `json:"track_name"`
	Artists      string  `json:"artists"`
	Genre        string  `json:"genre"`
	TempoBPM     float64 `json:"tempo_bpm"`
	Energy       int     `json:"energy"`
	Danceability int     `json:"danceability"`
	Valence      int     `json:"valence"`
}

// ClusterSampleTrack is one representative track shown for a cluster.
type ClusterSampleTrack struct {
	TrackID   string `json:"track_id"`
	TrackName string `json:"track_name"`
	Artists   string `json:"artists"`
}

// ClusterSummary describes one k-means cluster over the normalized
// audio-feature vectors: its size, its most common real genre (a
// sanity check that the unsupervised grouping is musically meaningful),
// and average raw audio features in the same units as Match.
type ClusterSummary struct {
	ClusterID       int                  `json:"cluster_id"`
	Size            int                  `json:"size"`
	DominantGenre   string               `json:"dominant_genre"`
	AvgTempoBPM     float64              `json:"avg_tempo_bpm"`
	AvgEnergy       int                  `json:"avg_energy"`
	AvgDanceability int                  `json:"avg_danceability"`
	AvgValence      int                  `json:"avg_valence"`
	SampleTracks    []ClusterSampleTrack `json:"sample_tracks"`
}

// ClustersFile is the top-level shape of clusters.json.
type ClustersFile struct {
	K        int              `json:"k"`
	Clusters []ClusterSummary `json:"clusters"`
}

// Catalog holds the full track list plus an id -> index lookup, built once
// at startup and read-only afterward (safe to share across goroutines).
// vectors is one flat []float32 (length len(tracks)*vectorDim) rather than
// a []float64 slice per track -- a single allocation instead of ~1M+ small
// ones, and float32 halves the bytes read off disk and scanned per search.
type Catalog struct {
	tracks      []Track
	vectors     []float32
	idIndex     map[string]int
	searchIndex []trackSearchIndex // parallel to tracks; precomputed once so /search doesn't ToLower/split per request
	clusters    *ClustersFile      // nil until loaded; /genre-clusters degrades to 503 if absent
}

// trackSearchIndex holds the lowercase-normalized strings /search matches
// against, computed once at load time instead of on every request.
type trackSearchIndex struct {
	lowerName    string
	lowerArtists []string // Artists already split on ';' and lowercased
}

func buildSearchIndex(tracks []Track) []trackSearchIndex {
	idx := make([]trackSearchIndex, len(tracks))
	for i, t := range tracks {
		idx[i].lowerName = strings.ToLower(t.TrackName)
		parts := strings.Split(t.Artists, ";")
		lowerParts := make([]string, len(parts))
		for j, p := range parts {
			lowerParts[j] = strings.ToLower(p)
		}
		idx[i].lowerArtists = lowerParts
	}
	return idx
}

// vectorAt returns track idx's feature vector as a sub-slice of the flat
// vectors array -- no per-call allocation.
func (c *Catalog) vectorAt(idx int) []float32 {
	return c.vectors[idx*vectorDim : (idx+1)*vectorDim]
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
	return &Catalog{tracks: tracks, idIndex: idIndex, searchIndex: buildSearchIndex(tracks)}, nil
}

// loadVectors reads the flat binary float32 vector file produced by
// pipeline/clean_and_export.py's export_vectors_binary -- numTracks*vectorDim
// float32s, little-endian, no header. The file's length is validated against
// numTracks (from the already-loaded metadata JSON) rather than trusting a
// separate header.
func loadVectors(path string, numTracks int) ([]float32, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("opening vectors file: %w", err)
	}
	wantBytes := numTracks * vectorDim * 4
	if len(data) != wantBytes {
		return nil, fmt.Errorf("vectors file is %d bytes, expected %d (%d tracks * %d dims * 4 bytes) -- does it match the loaded features file?",
			len(data), wantBytes, numTracks, vectorDim)
	}
	vectors := make([]float32, numTracks*vectorDim)
	for i := range vectors {
		vectors[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[i*4 : i*4+4]))
	}
	return vectors, nil
}

func loadClusters(path string) (*ClustersFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening clusters file: %w", err)
	}
	defer f.Close()

	var clusters ClustersFile
	if err := json.NewDecoder(f).Decode(&clusters); err != nil {
		return nil, fmt.Errorf("decoding clusters file: %w", err)
	}
	return &clusters, nil
}

// dotProduct is the similarity metric. Vectors are pre-unit-normalized at
// export time (pipeline's unit_normalize), so the dot product of two of
// them already equals their cosine similarity -- no norms, no sqrt, no
// zero-vector guard needed (dot of an all-zero vector is naturally 0).
func dotProduct(a, b []float32) float64 {
	var sum float32
	for i := range a {
		sum += a[i] * b[i]
	}
	return float64(sum)
}

type scored struct {
	idx   int
	score float64
}

// scoredHeap is a min-heap by score: the root is always the current lowest
// score, so it backs a bounded top-k window (see pushBounded).
type scoredHeap []scored

func (h scoredHeap) Len() int            { return len(h) }
func (h scoredHeap) Less(i, j int) bool  { return h[i].score < h[j].score }
func (h scoredHeap) Swap(i, j int)       { h[i], h[j] = h[j], h[i] }
func (h *scoredHeap) Push(x any)         { *h = append(*h, x.(scored)) }
func (h *scoredHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

// pushBounded keeps h at size <= k, holding the k highest-scoring items
// seen so far -- O(log k) per candidate instead of collecting everything
// and doing a full O(m log m) sort at the end.
func pushBounded(h *scoredHeap, s scored, k int) {
	if h.Len() < k {
		heap.Push(h, s)
	} else if h.Len() > 0 && s.score > (*h)[0].score {
		heap.Pop(h)
		heap.Push(h, s)
	}
}

// nearestNeighbors runs the similarity search in parallel across
// runtime.NumCPU() goroutines, each scanning a contiguous slice of the
// catalog into its own bounded top-k heap, then merges the per-worker
// results into a single ranked top-k.
func (c *Catalog) nearestNeighbors(targetIdx, k int) []Match {
	target := c.vectorAt(targetIdx)
	numWorkers := runtime.NumCPU()
	n := len(c.tracks)
	chunkSize := (n + numWorkers - 1) / numWorkers

	resultsCh := make(chan scoredHeap, numWorkers)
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
			h := make(scoredHeap, 0, k)
			for i := start; i < end; i++ {
				if i == targetIdx {
					continue
				}
				pushBounded(&h, scored{i, dotProduct(target, c.vectorAt(i))}, k)
			}
			sort.Slice(h, func(a, b int) bool { return h[a].score > h[b].score })
			resultsCh <- h
		}(start, end)
	}

	go func() {
		wg.Wait()
		close(resultsCh)
	}()

	merged := make(scoredHeap, 0, k)
	for r := range resultsCh {
		for _, s := range r {
			pushBounded(&merged, s, k)
		}
	}
	sort.Slice(merged, func(a, b int) bool { return merged[a].score > merged[b].score })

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

// search does a case-insensitive substring match against track name, and a
// word-boundary match against each ';'-split artist token -- so a query for
// "Drake" matches a collaborator inside "A;Drake;B" without also matching a
// mid-word substring like "Drakeford". It still won't distinguish an artist
// literally named "Drake" from one whose name merely contains the whole word
// "Drake" (e.g. "Nick Drake") -- that's an inherent limit of word-boundary
// matching, not a bug in this regex.
//
// Matches against c.searchIndex's precomputed lowercase strings rather than
// lowercasing/splitting Artists on every call -- at ~1.1M tracks, a rare
// query (few early matches, so the loop can't exit early) was taking
// several hundred ms redone per request. The regex only runs on artist
// tokens that already passed a cheap strings.Contains pre-filter, since
// most tokens can't possibly match and compiled-regex matching is far
// pricier than a substring check.
func (c *Catalog) search(query string, limit int) []SearchResult {
	q := strings.ToLower(query)
	artistRe := regexp.MustCompile(`\b` + regexp.QuoteMeta(q) + `\b`) // q is already lowercased, matched against lowercase tokens
	results := make([]SearchResult, 0, limit)
	for i, t := range c.tracks {
		idx := c.searchIndex[i]
		nameMatch := strings.Contains(idx.lowerName, q)
		artistMatch := false
		if !nameMatch {
			for _, lowerArtist := range idx.lowerArtists {
				if !strings.Contains(lowerArtist, q) {
					continue // can't possibly match the word-boundary regex either
				}
				if artistRe.MatchString(lowerArtist) {
					artistMatch = true
					break
				}
			}
		}
		if nameMatch || artistMatch {
			results = append(results, SearchResult{
				TrackID:      t.TrackID,
				TrackName:    t.TrackName,
				Artists:      t.Artists,
				Genre:        t.Genre,
				TempoBPM:     t.TempoBPM,
				Energy:       t.Energy,
				Danceability: t.Danceability,
				Valence:      t.Valence,
			})
			if len(results) >= limit {
				break
			}
		}
	}
	return results
}

// maxSimilarK bounds the k a client can request. nearestNeighbors allocates
// a make(scoredHeap, 0, k) per worker goroutine, so an unbounded k (e.g. a
// huge or malicious query param) would let one request force a large
// allocation on every worker.
const maxSimilarK = 100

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
	if k > maxSimilarK {
		k = maxSimilarK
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

func (c *Catalog) genreClustersHandler(w http.ResponseWriter, r *http.Request) {
	if c.clusters == nil {
		http.Error(w, "genre clusters not available -- run the pipeline to generate clusters.json", http.StatusServiceUnavailable)
		return
	}

	trackID := r.URL.Query().Get("track_id")
	if trackID == "" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(c.clusters)
		return
	}

	idx, ok := c.idIndex[trackID]
	if !ok {
		http.Error(w, "track_id not found", http.StatusNotFound)
		return
	}

	clusterID := c.tracks[idx].ClusterID
	for _, cl := range c.clusters.Clusters {
		if cl.ClusterID == clusterID {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(cl)
			return
		}
	}
	http.Error(w, "cluster not found for track", http.StatusInternalServerError)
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

	vectorsPath := os.Getenv("VECTORS_PATH")
	if vectorsPath == "" {
		vectorsPath = "data/vectors.bin"
	}
	log.Printf("loading vectors from %s...", vectorsPath)
	vectors, err := loadVectors(vectorsPath, len(catalog.tracks))
	if err != nil {
		log.Fatalf("failed to load vectors: %v", err)
	}
	catalog.vectors = vectors
	log.Printf("loaded %d tracks, %d CPU workers available", len(catalog.tracks), runtime.NumCPU())

	clustersPath := os.Getenv("CLUSTERS_PATH")
	if clustersPath == "" {
		clustersPath = "data/clusters.json"
	}
	if clusters, err := loadClusters(clustersPath); err != nil {
		log.Printf("warning: genre clusters unavailable (%v) -- /genre-clusters will return 503 until you regenerate %s", err, clustersPath)
	} else {
		catalog.clusters = clusters
		log.Printf("loaded %d genre clusters", len(clusters.Clusters))
	}

	http.HandleFunc("/similar", withCORS(catalog.similarHandler))
	http.HandleFunc("/search", withCORS(catalog.searchHandler))
	http.HandleFunc("/genre-clusters", withCORS(catalog.genreClustersHandler))
	http.HandleFunc("/health", withCORS(healthHandler))

	log.Printf("listening on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}
