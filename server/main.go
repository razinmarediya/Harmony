// spotify-recommender server
//
// Loads the flat feature-vector export produced by pipeline/clean_and_export.py
// and serves a k-NN similarity search over it. The search fans out across
// goroutines so it scales with CPU cores instead of scanning the whole
// catalog on a single thread -- this is the piece worth benchmarking.
package main

import (
	"container/heap"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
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

// Catalog holds the track metadata (a compact trackStore, see
// catalog_store.go) and the flat vector array, built once at startup and
// read-only afterward, so it is safe to share across goroutines. vectors is
// one flat []float32 (length n*vectorDim) rather than a slice per track:
// a single allocation, and float32 halves the bytes scanned per search.
type Catalog struct {
	store         *trackStore
	vectors       []float32
	clusters      *ClustersFile  // nil until loaded; /genre-clusters degrades to 503 if absent
	normalization *Normalization // nil until loaded; /mood degrades to 503 if absent
}

func (c *Catalog) len() int                     { return c.store.len() }
func (c *Catalog) track(i int) Track            { return c.store.track(i) }
func (c *Catalog) lookup(id string) (int, bool) { return c.store.lookup(id) }

// vectorAt returns track idx's feature vector as a sub-slice of the flat
// vectors array -- no per-call allocation.
func (c *Catalog) vectorAt(idx int) []float32 {
	return c.vectors[idx*vectorDim : (idx+1)*vectorDim]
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

// Normalization is the pipeline's per-feature z-score means/stds
// (pipeline/clean_and_export.py's export_normalization), in the same
// FEATURE_COLUMNS order the exported vectors use. Lets /mood convert a raw
// target feature profile into this catalog's normalized space the same way
// the pipeline normalizes every track, rather than guessing at stats here.
type Normalization struct {
	Features []string  `json:"features"`
	Means    []float64 `json:"means"`
	Stds     []float64 `json:"stds"`
}

func loadNormalization(path string) (*Normalization, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening normalization file: %w", err)
	}
	defer f.Close()

	var n Normalization
	if err := json.NewDecoder(f).Decode(&n); err != nil {
		return nil, fmt.Errorf("decoding normalization file: %w", err)
	}
	return &n, nil
}

// normalizeProfile converts a raw feature profile (keyed by feature name,
// e.g. "energy") into a z-scored, unit-normalized vector in n.Features
// order -- the same transform the pipeline applies to every track, so the
// result is directly comparable via dotProduct against catalog vectors.
func (n *Normalization) normalizeProfile(profile map[string]float64) []float32 {
	vec := make([]float32, len(n.Features))
	var normSq float64
	for i, feature := range n.Features {
		std := n.Stds[i]
		if std == 0 {
			std = 1
		}
		z := (profile[feature] - n.Means[i]) / std
		vec[i] = float32(z)
		normSq += z * z
	}
	if normSq == 0 {
		return vec
	}
	norm := float32(math.Sqrt(normSq))
	for i := range vec {
		vec[i] /= norm
	}
	return vec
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

func (h scoredHeap) Len() int           { return len(h) }
func (h scoredHeap) Less(i, j int) bool { return h[i].score < h[j].score }
func (h scoredHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *scoredHeap) Push(x any)        { *h = append(*h, x.(scored)) }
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

// nearestNeighbors is the /similar case of topKByVector: the target is an
// existing track's own vector, and that track excludes itself.
func (c *Catalog) nearestNeighbors(targetIdx, k int) []Match {
	return c.topKByVector(c.vectorAt(targetIdx), k, map[int]bool{targetIdx: true})
}

// topKByVector runs the similarity search in parallel across
// runtime.GOMAXPROCS(0) goroutines (one per usable core, so GOMAXPROCS=1
// is a true single-core baseline), each scanning a contiguous slice of the
// catalog into its own bounded top-k heap, then merges the per-worker
// results into a single ranked top-k. target need not be an existing
// track's own vector -- /recommend passes an averaged, re-normalized
// vector, and /mood passes a converted raw feature profile. exclude may
// be nil (no exclusions, as /mood has none).
func (c *Catalog) topKByVector(target []float32, k int, exclude map[int]bool) []Match {
	numWorkers := runtime.GOMAXPROCS(0)
	n := c.len()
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
				s := dotProduct(target, c.vectorAt(i))
				// Cheap reject first: once the heap is full, almost every
				// candidate scores below its minimum. Only candidates that
				// would actually enter the top-k pay for the exclude-map
				// lookup -- a hash lookup on all ~1.1M tracks per request
				// roughly halved throughput.
				if len(h) == k && s <= h[0].score {
					continue
				}
				if exclude[i] {
					continue
				}
				pushBounded(&h, scored{i, s}, k)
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
		t := c.track(s.idx)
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

// averageUnitVectors averages already-unit-length vectors and re-normalizes
// the result to unit length -- the average of several unit vectors isn't
// itself unit length in general. Used by /recommend to turn several seed
// tracks into one target vector for topKByVector.
func averageUnitVectors(vectors [][]float32) []float32 {
	avg := make([]float32, vectorDim)
	for _, v := range vectors {
		for i, val := range v {
			avg[i] += val
		}
	}
	n := float32(len(vectors))
	for i := range avg {
		avg[i] /= n
	}
	var normSq float32
	for _, val := range avg {
		normSq += val * val
	}
	if normSq == 0 {
		return avg
	}
	norm := float32(math.Sqrt(float64(normSq)))
	for i := range avg {
		avg[i] /= norm
	}
	return avg
}

// search does a case-insensitive substring match against track name, and a
// word-boundary match against each ';'-split artist token -- so a query for
// "Drake" matches a collaborator inside "A;Drake;B" without also matching a
// mid-word substring like "Drakeford". It still won't distinguish an artist
// literally named "Drake" from one whose name merely contains the whole word
// "Drake" (e.g. "Nick Drake") -- that's an inherent limit of word-boundary
// matching, not a bug in this regex.
//
// Matches against the store's precomputed lowercase search keys (name and
// artist tokens joined by NUL bytes) rather than lowercasing/splitting on
// every call -- at ~1.1M tracks, a rare query (few early matches, so the
// loop can't exit early) took several hundred ms that way. One
// strings.Contains on the whole key rejects almost every track; only the
// survivors are split into fields, and the regex only runs on artist tokens
// that already contain the query as a substring.
func (c *Catalog) search(query string, limit int) []SearchResult {
	q := strings.ToLower(query)
	artistRe := regexp.MustCompile(`\b` + regexp.QuoteMeta(q) + `\b`) // q is already lowercased, matched against lowercase tokens
	results := make([]SearchResult, 0, limit)
	n := c.len()
	for i := 0; i < n; i++ {
		key := c.store.searchKey(i)
		if !strings.Contains(key, q) {
			continue
		}
		name, artists, _ := strings.Cut(key, "\x00")
		match := strings.Contains(name, q)
		for !match && artists != "" {
			var artist string
			artist, artists, _ = strings.Cut(artists, "\x00")
			match = strings.Contains(artist, q) && artistRe.MatchString(artist)
		}
		if match {
			t := c.track(i)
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

	idx, ok := c.lookup(trackID)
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
		"seed_track":   c.track(idx).TrackName,
		"results":      matches,
		"search_ms":    float64(elapsed.Microseconds()) / 1000,
		"catalog_size": c.len(),
	})
}

// RecommendRequest is the POST /recommend body.
type RecommendRequest struct {
	TrackIDs []string `json:"track_ids"`
	K        int      `json:"k"`
}

const maxRecommendTrackIDs = 200

// maxRecommendBodyBytes bounds the POST /recommend body. Without it, the
// JSON decoder would happily buffer an arbitrarily large request into
// memory before maxRecommendTrackIDs ever gets a chance to truncate it.
// 200 Spotify ids (22 chars each) plus JSON overhead fit well under 16KB.
const maxRecommendBodyBytes = 16 << 10

// recommendHandler averages the given tracks' unit vectors, re-normalizes
// the average to unit length, and runs the same top-k search /similar
// uses against that synthetic target -- "more of what this playlist
// already is" rather than "more like this one track".
func (c *Catalog) recommendHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxRecommendBodyBytes)
	var req RecommendRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	if len(req.TrackIDs) == 0 {
		http.Error(w, "track_ids must not be empty", http.StatusBadRequest)
		return
	}
	if len(req.TrackIDs) > maxRecommendTrackIDs {
		req.TrackIDs = req.TrackIDs[:maxRecommendTrackIDs]
	}

	k := req.K
	if k <= 0 {
		k = 10
	}
	if k > maxSimilarK {
		k = maxSimilarK
	}

	exclude := make(map[int]bool, len(req.TrackIDs))
	vectors := make([][]float32, 0, len(req.TrackIDs))
	for _, id := range req.TrackIDs {
		idx, ok := c.lookup(id)
		if !ok {
			http.Error(w, fmt.Sprintf("track_id not found: %s", id), http.StatusNotFound)
			return
		}
		exclude[idx] = true
		vectors = append(vectors, c.vectorAt(idx))
	}

	target := averageUnitVectors(vectors)
	matches := c.topKByVector(target, k, exclude)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"track_ids": req.TrackIDs,
		"results":   matches,
	})
}

const (
	maxSearchLimit = 100
	// maxQueryLen bounds the /search query. Every query is compiled into a
	// regexp and scanned against ~1.1M tracks, so an unbounded q is both a
	// CPU and an allocation amplifier.
	maxQueryLen = 200
)

func (c *Catalog) searchHandler(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		http.Error(w, "missing q query param", http.StatusBadRequest)
		return
	}
	if len(q) > maxQueryLen {
		http.Error(w, fmt.Sprintf("q must be at most %d bytes", maxQueryLen), http.StatusBadRequest)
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

// trackHandler looks up a single track's own metadata + stats by id --
// neither /search (text query) nor /similar (returns neighbors' stats,
// not the seed's own) can do this. The frontend's per-track page uses it
// to render a track's header when navigated to directly (e.g. clicking a
// track name in a list), not just when arriving via a fresh /search.
// Reuses SearchResult's shape rather than a new type -- same fields.
func (c *Catalog) trackHandler(w http.ResponseWriter, r *http.Request) {
	trackID := r.URL.Query().Get("track_id")
	if trackID == "" {
		http.Error(w, "missing track_id query param", http.StatusBadRequest)
		return
	}
	idx, ok := c.lookup(trackID)
	if !ok {
		http.Error(w, "track_id not found", http.StatusNotFound)
		return
	}
	t := c.track(idx)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(SearchResult{
		TrackID:      t.TrackID,
		TrackName:    t.TrackName,
		Artists:      t.Artists,
		Genre:        t.Genre,
		TempoBPM:     t.TempoBPM,
		Energy:       t.Energy,
		Danceability: t.Danceability,
		Valence:      t.Valence,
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

	idx, ok := c.lookup(trackID)
	if !ok {
		http.Error(w, "track_id not found", http.StatusNotFound)
		return
	}

	clusterID := c.track(idx).ClusterID
	for _, cl := range c.clusters.Clusters {
		if cl.ClusterID == clusterID {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(cl)
			return
		}
	}
	http.Error(w, "cluster not found for track", http.StatusInternalServerError)
}

// moodProfiles maps a mood/season name to a target RAW feature profile
// (same units as the source data: 0-1 scales except loudness in dB and
// tempo in BPM) -- converted to this catalog's normalized+unit space at
// request time via Catalog.normalization. Values were picked by hand and
// checked against real /mood results (top matches' own average features)
// before being considered final -- see the pipeline/README notes on this
// endpoint for the sanity-check output.
var moodProfiles = map[string]map[string]float64{
	"chill": {
		"danceability": 0.50, "energy": 0.30, "loudness": -13.0, "speechiness": 0.04,
		"acousticness": 0.55, "instrumentalness": 0.15, "liveness": 0.10, "valence": 0.40, "tempo": 95,
	},
	"energetic": {
		"danceability": 0.70, "energy": 0.85, "loudness": -5.0, "speechiness": 0.07,
		"acousticness": 0.08, "instrumentalness": 0.03, "liveness": 0.20, "valence": 0.65, "tempo": 130,
	},
	"focus": {
		"danceability": 0.35, "energy": 0.30, "loudness": -16.0, "speechiness": 0.03,
		"acousticness": 0.35, "instrumentalness": 0.80, "liveness": 0.08, "valence": 0.30, "tempo": 100,
	},
	"late-night": {
		"danceability": 0.45, "energy": 0.20, "loudness": -12.0, "speechiness": 0.05,
		"acousticness": 0.45, "instrumentalness": 0.30, "liveness": 0.10, "valence": 0.25, "tempo": 85,
	},
	"spring": {
		"danceability": 0.60, "energy": 0.55, "loudness": -8.0, "speechiness": 0.05,
		"acousticness": 0.30, "instrumentalness": 0.08, "liveness": 0.15, "valence": 0.65, "tempo": 112,
	},
	"summer": {
		"danceability": 0.72, "energy": 0.75, "loudness": -5.5, "speechiness": 0.07,
		"acousticness": 0.12, "instrumentalness": 0.04, "liveness": 0.20, "valence": 0.75, "tempo": 120,
	},
	"autumn": {
		"danceability": 0.45, "energy": 0.40, "loudness": -10.0, "speechiness": 0.04,
		"acousticness": 0.45, "instrumentalness": 0.15, "liveness": 0.12, "valence": 0.40, "tempo": 95,
	},
	"winter": {
		"danceability": 0.35, "energy": 0.25, "loudness": -13.0, "speechiness": 0.03,
		"acousticness": 0.55, "instrumentalness": 0.25, "liveness": 0.10, "valence": 0.30, "tempo": 80,
	},
}

const (
	defaultMoodK = 25
	maxMoodK     = 100
)

func (c *Catalog) moodHandler(w http.ResponseWriter, r *http.Request) {
	name := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("name")))
	if name == "" {
		http.Error(w, "missing name query param", http.StatusBadRequest)
		return
	}
	profile, ok := moodProfiles[name]
	if !ok {
		http.Error(w, "unknown mood/season name", http.StatusNotFound)
		return
	}
	if c.normalization == nil {
		http.Error(w, "mood search unavailable -- run the pipeline to generate normalization.json", http.StatusServiceUnavailable)
		return
	}

	k := defaultMoodK
	if kStr := r.URL.Query().Get("k"); kStr != "" {
		if parsed, err := strconv.Atoi(kStr); err == nil && parsed > 0 {
			k = parsed
		}
	}
	if k > maxMoodK {
		k = maxMoodK
	}

	target := c.normalization.normalizeProfile(profile)
	matches := c.topKByVector(target, k, nil)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"name":    name,
		"results": matches,
	})
}

func main() {
	cfg, err := configFromEnv()
	if err != nil {
		log.Fatalf("invalid configuration: %v", err)
	}

	srv := newServer(cfg)
	httpServer := &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: srv.handler(),
		// Timeouts and a header cap so slow or oversized clients can't pin
		// goroutines and memory indefinitely.
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if srv.limiter != nil {
		go srv.limiter.sweepLoop(ctx.Done())
	}

	// Serve right away (health checks pass, the API answers 503 while
	// warming up) and load the catalog in the background.
	go func() {
		log.Printf("listening on :%s", cfg.Port)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()
	go func() {
		catalog, err := loadCatalogFromConfig(ctx, cfg)
		if err != nil {
			if ctx.Err() != nil {
				return // shutting down
			}
			log.Fatalf("startup failed: %v", err)
		}
		srv.setCatalog(catalog)
		log.Printf("ready")
	}()

	<-ctx.Done()
	log.Printf("shutting down...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
	}
}

// routes wires the catalog's endpoints onto their own mux. The server wraps
// it with CORS, rate limiting and the readiness gate (see server.go).
func (c *Catalog) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/similar", c.similarHandler)
	mux.HandleFunc("/search", c.searchHandler)
	mux.HandleFunc("/track", c.trackHandler)
	mux.HandleFunc("/genre-clusters", c.genreClustersHandler)
	mux.HandleFunc("/recommend", c.recommendHandler)
	mux.HandleFunc("/mood", c.moodHandler)
	return mux
}
