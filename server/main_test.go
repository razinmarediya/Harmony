package main

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func fixtureCatalog() *Catalog {
	tracks := []Track{
		{TrackID: "1", TrackName: "Bohemian Rhapsody", Artists: "Queen", Genre: "rock", TempoBPM: 144.0, Energy: 55, Danceability: 40, Valence: 30, ClusterID: 0},
		{TrackID: "2", TrackName: "Yesterday", Artists: "The Beatles", Genre: "pop", TempoBPM: 96.5, Energy: 20, Danceability: 45, Valence: 25, ClusterID: 0},
		{TrackID: "3", TrackName: "Radio Ga Ga", Artists: "Queen", Genre: "rock", TempoBPM: 138.0, Energy: 60, Danceability: 50, Valence: 45, ClusterID: 1},
		{TrackID: "4", TrackName: "Someone Like You", Artists: "Adele", Genre: "pop", TempoBPM: 67.0, Energy: 15, Danceability: 30, Valence: 10, ClusterID: 1},
	}
	// Padded to vectorDim (9) with trailing zeros -- only the first two
	// dimensions are non-zero, preserving the orthogonal/opposite/identical
	// geometry the tests below rely on. Already unit length, matching what
	// the real pipeline exports.
	rows := [][]float32{
		{1, 0, 0, 0, 0, 0, 0, 0, 0},
		{1, 0, 0, 0, 0, 0, 0, 0, 0},
		{0, 1, 0, 0, 0, 0, 0, 0, 0},
		{-1, 0, 0, 0, 0, 0, 0, 0, 0},
	}
	vectors := make([]float32, 0, len(rows)*vectorDim)
	for _, row := range rows {
		vectors = append(vectors, row...)
	}
	idIndex := make(map[string]int, len(tracks))
	for i, t := range tracks {
		idIndex[t.TrackID] = i
	}
	return &Catalog{tracks: tracks, vectors: vectors, idIndex: idIndex, searchIndex: buildSearchIndex(tracks)}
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
	c := fixtureCatalog()
	results := c.search("queen", 20)
	want := SearchResult{
		TrackID: "1", TrackName: "Bohemian Rhapsody", Artists: "Queen", Genre: "rock",
		TempoBPM: 144.0, Energy: 55, Danceability: 40, Valence: 30,
	}
	if results[0] != want {
		t.Fatalf("expected %+v, got %+v", want, results[0])
	}
}

func TestSearch_MatchesCollaboratorViaSemicolonSplitArtists(t *testing.T) {
	tracks := []Track{{TrackID: "1", TrackName: "Under Pressure", Artists: "Freddie Mercury;David Bowie", Genre: "rock"}}
	c := &Catalog{
		tracks:      tracks,
		idIndex:     map[string]int{"1": 0},
		searchIndex: buildSearchIndex(tracks),
	}
	results := c.search("David Bowie", 20)
	if len(results) != 1 || results[0].TrackID != "1" {
		t.Fatalf("expected collaborator match, got %+v", results)
	}
}

func TestSearch_ArtistWordBoundaryRejectsPartialWordMatch(t *testing.T) {
	tracks := []Track{{TrackID: "1", TrackName: "Some Song", Artists: "Drakeford", Genre: "pop"}}
	c := &Catalog{
		tracks:      tracks,
		idIndex:     map[string]int{"1": 0},
		searchIndex: buildSearchIndex(tracks),
	}
	results := c.search("Drake", 20)
	if len(results) != 0 {
		t.Fatalf("expected no match for a partial-word artist name, got %+v", results)
	}
}

func TestSearch_ArtistMatchIsCaseInsensitive(t *testing.T) {
	tracks := []Track{{TrackID: "1", TrackName: "Song", Artists: "Drake", Genre: "hip-hop"}}
	c := &Catalog{
		tracks:      tracks,
		idIndex:     map[string]int{"1": 0},
		searchIndex: buildSearchIndex(tracks),
	}
	results := c.search("drake", 20)
	if len(results) != 1 {
		t.Fatalf("expected case-insensitive match, got %+v", results)
	}
}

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

func TestSearchHandler_IncludesRawAudioFeatures(t *testing.T) {
	// The Discover page's header block needs a selected track's own
	// stats, which /similar never provides (it only returns neighbors'
	// features) -- /search must carry them directly.
	c := fixtureCatalog()
	req := httptest.NewRequest(http.MethodGet, "/search?q=bohemian", nil)
	rec := httptest.NewRecorder()

	c.searchHandler(rec, req)

	var body struct {
		Results []SearchResult `json:"results"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if len(body.Results) != 1 {
		t.Fatalf("expected 1 result, got %+v", body.Results)
	}
	got := body.Results[0]
	want := SearchResult{
		TrackID: "1", TrackName: "Bohemian Rhapsody", Artists: "Queen", Genre: "rock",
		TempoBPM: 144.0, Energy: 55, Danceability: 40, Valence: 30,
	}
	if got != want {
		t.Fatalf("expected %+v, got %+v", want, got)
	}
}

func TestTrackHandler_ReturnsTrackByID(t *testing.T) {
	c := fixtureCatalog()
	req := httptest.NewRequest(http.MethodGet, "/track?track_id=1", nil)
	rec := httptest.NewRecorder()

	c.trackHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var got SearchResult
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	want := SearchResult{
		TrackID: "1", TrackName: "Bohemian Rhapsody", Artists: "Queen", Genre: "rock",
		TempoBPM: 144.0, Energy: 55, Danceability: 40, Valence: 30,
	}
	if got != want {
		t.Fatalf("expected %+v, got %+v", want, got)
	}
}

func TestTrackHandler_MissingTrackIDReturns400(t *testing.T) {
	c := fixtureCatalog()
	req := httptest.NewRequest(http.MethodGet, "/track", nil)
	rec := httptest.NewRecorder()

	c.trackHandler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestTrackHandler_UnknownTrackIDReturns404(t *testing.T) {
	c := fixtureCatalog()
	req := httptest.NewRequest(http.MethodGet, "/track?track_id=nonexistent", nil)
	rec := httptest.NewRecorder()

	c.trackHandler(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestTrackHandler_CORSHeadersPresent(t *testing.T) {
	c := fixtureCatalog()
	handler := withCORS(c.trackHandler)
	req := httptest.NewRequest(http.MethodOptions, "/track", nil)
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("expected CORS header, got %+v", rec.Header())
	}
}

func TestSimilarHandler_IncludesRawAudioFeatures(t *testing.T) {
	c := fixtureCatalog()
	req := httptest.NewRequest(http.MethodGet, "/similar?track_id=1&k=3", nil)
	rec := httptest.NewRecorder()

	c.similarHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var body struct {
		Results []Match `json:"results"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if len(body.Results) == 0 {
		t.Fatalf("expected at least one match, got none")
	}
	for _, m := range body.Results {
		if m.TempoBPM == 0 && m.Energy == 0 && m.Danceability == 0 && m.Valence == 0 {
			t.Fatalf("expected non-zero raw audio features on match %+v", m)
		}
	}
}

func TestSimilarHandler_KCappedAtMax(t *testing.T) {
	// A catalog bigger than maxSimilarK, so an uncapped k could actually
	// return more than the cap (and, in production, force a huge
	// make(scoredHeap, 0, k) allocation per worker) if the cap were missing.
	n := maxSimilarK + 50
	tracks := make([]Track, n)
	vectors := make([]float32, 0, n*vectorDim)
	for i := 0; i < n; i++ {
		tracks[i] = Track{TrackID: strconv.Itoa(i)}
		row := make([]float32, vectorDim)
		row[0] = 1
		vectors = append(vectors, row...)
	}
	idIndex := make(map[string]int, n)
	for i, t := range tracks {
		idIndex[t.TrackID] = i
	}
	c := &Catalog{tracks: tracks, vectors: vectors, idIndex: idIndex}

	req := httptest.NewRequest(http.MethodGet, "/similar?track_id=0&k=999999", nil)
	rec := httptest.NewRecorder()
	c.similarHandler(rec, req)

	var body struct {
		Results []Match `json:"results"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if len(body.Results) != maxSimilarK {
		t.Fatalf("expected k capped at %d, got %d results", maxSimilarK, len(body.Results))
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

// dotProduct is only meaningful as a cosine-similarity stand-in when both
// inputs are unit length (as the real pipeline guarantees via
// unit_normalize) -- these fixtures all use unit vectors, same as before.

func TestDotProduct_IdenticalUnitVectorsScoreOne(t *testing.T) {
	got := dotProduct([]float32{1, 0}, []float32{1, 0})
	if math.Abs(got-1.0) > 1e-9 {
		t.Fatalf("expected 1.0, got %v", got)
	}
}

func TestDotProduct_OrthogonalUnitVectorsScoreZero(t *testing.T) {
	got := dotProduct([]float32{1, 0}, []float32{0, 1})
	if math.Abs(got) > 1e-9 {
		t.Fatalf("expected 0.0, got %v", got)
	}
}

func TestDotProduct_OppositeUnitVectorsScoreNegativeOne(t *testing.T) {
	got := dotProduct([]float32{1, 0}, []float32{-1, 0})
	if math.Abs(got-(-1.0)) > 1e-9 {
		t.Fatalf("expected -1.0, got %v", got)
	}
}

func TestDotProduct_ZeroVectorScoresZero(t *testing.T) {
	got := dotProduct([]float32{0, 0}, []float32{1, 0})
	if got != 0 {
		t.Fatalf("expected 0.0, got %v", got)
	}
}

func TestNearestNeighbors_RanksByDescendingSimilarity(t *testing.T) {
	c := fixtureCatalog()
	matches := c.nearestNeighbors(0, 3) // idx 0 = track "1"

	if len(matches) != 3 {
		t.Fatalf("expected 3 matches, got %d", len(matches))
	}
	wantOrder := []string{"2", "3", "4"}
	for i, want := range wantOrder {
		if matches[i].TrackID != want {
			t.Fatalf("position %d: expected track %q, got %q (full: %+v)", i, want, matches[i].TrackID, matches)
		}
	}
	if math.Abs(matches[0].Score-1.0) > 1e-9 {
		t.Fatalf("expected top match score 1.0, got %v", matches[0].Score)
	}
	if math.Abs(matches[2].Score-(-1.0)) > 1e-9 {
		t.Fatalf("expected bottom match score -1.0, got %v", matches[2].Score)
	}
}

func TestNearestNeighbors_ExcludesSelf(t *testing.T) {
	c := fixtureCatalog()
	matches := c.nearestNeighbors(0, 10) // ask for more than exist
	for _, m := range matches {
		if m.TrackID == "1" {
			t.Fatalf("expected seed track to be excluded from its own results, got %+v", matches)
		}
	}
}

func TestNearestNeighbors_RespectsK(t *testing.T) {
	c := fixtureCatalog()
	matches := c.nearestNeighbors(0, 1)
	if len(matches) != 1 {
		t.Fatalf("expected exactly 1 match, got %d", len(matches))
	}
	if matches[0].TrackID != "2" {
		t.Fatalf("expected the single most similar track (2), got %q", matches[0].TrackID)
	}
}

func TestNearestNeighbors_HeapFindsTrueTopKFromUnsortedInput(t *testing.T) {
	// Candidate scores deliberately out of order (not sorted by track
	// index), so a bug that just kept "the first k seen" instead of the
	// true top-k would fail this.
	ids := []string{"a", "b", "c", "d", "e", "f"}
	scores := []float32{0.2, 0.9, -0.5, 0.6, 0.1, 0.95}

	tracks := []Track{{TrackID: "seed"}}
	vectors := append([]float32{}, 1, 0, 0, 0, 0, 0, 0, 0, 0) // seed vector
	for i, id := range ids {
		tracks = append(tracks, Track{TrackID: id})
		row := make([]float32, vectorDim)
		row[0] = scores[i]
		vectors = append(vectors, row...)
	}
	idIndex := make(map[string]int, len(tracks))
	for i, t := range tracks {
		idIndex[t.TrackID] = i
	}
	c := &Catalog{tracks: tracks, vectors: vectors, idIndex: idIndex}

	matches := c.nearestNeighbors(0, 3)

	if len(matches) != 3 {
		t.Fatalf("expected 3 matches, got %d", len(matches))
	}
	wantOrder := []string{"f", "b", "d"} // scores 0.95, 0.9, 0.6 -- the true top 3
	for i, want := range wantOrder {
		if matches[i].TrackID != want {
			t.Fatalf("position %d: expected %q, got %q (full: %+v)", i, want, matches[i].TrackID, matches)
		}
	}
}

func fixtureClusters() *ClustersFile {
	return &ClustersFile{
		K: 2,
		Clusters: []ClusterSummary{
			{ClusterID: 0, Size: 2, DominantGenre: "rock", AvgTempoBPM: 141.0, AvgEnergy: 57, AvgDanceability: 42, AvgValence: 37,
				SampleTracks: []ClusterSampleTrack{{TrackID: "1", TrackName: "Bohemian Rhapsody", Artists: "Queen"}}},
			{ClusterID: 1, Size: 2, DominantGenre: "pop", AvgTempoBPM: 81.7, AvgEnergy: 17, AvgDanceability: 37, AvgValence: 17,
				SampleTracks: []ClusterSampleTrack{{TrackID: "2", TrackName: "Yesterday", Artists: "The Beatles"}}},
		},
	}
}

func TestGenreClustersHandler_ReturnsAllClustersWithNoTrackID(t *testing.T) {
	c := fixtureCatalog()
	c.clusters = fixtureClusters()
	req := httptest.NewRequest(http.MethodGet, "/genre-clusters", nil)
	rec := httptest.NewRecorder()

	c.genreClustersHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var body ClustersFile
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if len(body.Clusters) != 2 {
		t.Fatalf("expected 2 clusters, got %d", len(body.Clusters))
	}
}

func TestGenreClustersHandler_ReturnsSingleClusterForTrackID(t *testing.T) {
	c := fixtureCatalog()
	c.clusters = fixtureClusters()
	req := httptest.NewRequest(http.MethodGet, "/genre-clusters?track_id=1", nil)
	rec := httptest.NewRecorder()

	c.genreClustersHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var body ClusterSummary
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if body.ClusterID != 0 || body.DominantGenre != "rock" {
		t.Fatalf("expected cluster 0 (rock), got %+v", body)
	}
}

func TestGenreClustersHandler_404ForUnknownTrackID(t *testing.T) {
	c := fixtureCatalog()
	c.clusters = fixtureClusters()
	req := httptest.NewRequest(http.MethodGet, "/genre-clusters?track_id=nonexistent", nil)
	rec := httptest.NewRecorder()

	c.genreClustersHandler(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestGenreClustersHandler_503WhenClustersUnavailable(t *testing.T) {
	c := fixtureCatalog()
	c.clusters = nil
	req := httptest.NewRequest(http.MethodGet, "/genre-clusters", nil)
	rec := httptest.NewRecorder()

	c.genreClustersHandler(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
}

func TestAverageUnitVectors_AveragesAndRenormalizes(t *testing.T) {
	a := []float32{1, 0, 0, 0, 0, 0, 0, 0, 0}
	b := []float32{0, 1, 0, 0, 0, 0, 0, 0, 0}

	avg := averageUnitVectors([][]float32{a, b})

	var normSq float64
	for _, v := range avg {
		normSq += float64(v) * float64(v)
	}
	if math.Abs(normSq-1.0) > 1e-6 {
		t.Fatalf("expected unit length, got normSq=%v (vector %v)", normSq, avg)
	}
	expected := float32(1 / math.Sqrt(2))
	if math.Abs(float64(avg[0]-expected)) > 1e-6 || math.Abs(float64(avg[1]-expected)) > 1e-6 {
		t.Fatalf("expected avg[0]=avg[1]=%v, got %v", expected, avg)
	}
}

func TestRecommendHandler_AveragesAndExcludesInputs(t *testing.T) {
	// seed1 and seed2 are orthogonal; their average direction is closest
	// to "neighbor", far from "other" (opposite of seed1).
	tracks := []Track{{TrackID: "seed1"}, {TrackID: "seed2"}, {TrackID: "neighbor"}, {TrackID: "other"}}
	vectors := []float32{
		1, 0, 0, 0, 0, 0, 0, 0, 0,
		0, 1, 0, 0, 0, 0, 0, 0, 0,
		0.7, 0.7, 0, 0, 0, 0, 0, 0, 0,
		-1, 0, 0, 0, 0, 0, 0, 0, 0,
	}
	idIndex := map[string]int{"seed1": 0, "seed2": 1, "neighbor": 2, "other": 3}
	c := &Catalog{tracks: tracks, vectors: vectors, idIndex: idIndex}

	req := httptest.NewRequest(http.MethodPost, "/recommend", strings.NewReader(`{"track_ids": ["seed1", "seed2"], "k": 2}`))
	rec := httptest.NewRecorder()

	c.recommendHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Results []Match `json:"results"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if len(body.Results) != 2 {
		t.Fatalf("expected 2 results, got %d: %+v", len(body.Results), body.Results)
	}
	for _, m := range body.Results {
		if m.TrackID == "seed1" || m.TrackID == "seed2" {
			t.Fatalf("expected input tracks excluded from results, got %+v", body.Results)
		}
	}
	if body.Results[0].TrackID != "neighbor" {
		t.Fatalf("expected neighbor to rank first, got %+v", body.Results)
	}
}

func TestRecommendHandler_RejectsNonPOST(t *testing.T) {
	c := fixtureCatalog()
	req := httptest.NewRequest(http.MethodGet, "/recommend", nil)
	rec := httptest.NewRecorder()

	c.recommendHandler(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", rec.Code)
	}
}

func TestRecommendHandler_EmptyTrackIDsReturns400(t *testing.T) {
	c := fixtureCatalog()
	req := httptest.NewRequest(http.MethodPost, "/recommend", strings.NewReader(`{"track_ids": [], "k": 5}`))
	rec := httptest.NewRecorder()

	c.recommendHandler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestRecommendHandler_UnknownTrackIDReturns404(t *testing.T) {
	c := fixtureCatalog()
	req := httptest.NewRequest(http.MethodPost, "/recommend", strings.NewReader(`{"track_ids": ["nonexistent"], "k": 5}`))
	rec := httptest.NewRecorder()

	c.recommendHandler(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestRecommendHandler_TrackIDsCappedAtMax(t *testing.T) {
	n := maxRecommendTrackIDs + 10
	tracks := make([]Track, n)
	vectors := make([]float32, 0, n*vectorDim)
	ids := make([]string, n)
	idIndex := make(map[string]int, n)
	for i := 0; i < n; i++ {
		id := strconv.Itoa(i)
		tracks[i] = Track{TrackID: id}
		row := make([]float32, vectorDim)
		row[0] = 1
		vectors = append(vectors, row...)
		ids[i] = id
		idIndex[id] = i
	}
	c := &Catalog{tracks: tracks, vectors: vectors, idIndex: idIndex}

	payload, err := json.Marshal(RecommendRequest{TrackIDs: ids, K: 5})
	if err != nil {
		t.Fatalf("marshaling request: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/recommend", bytes.NewReader(payload))
	rec := httptest.NewRecorder()

	c.recommendHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		TrackIDs []string `json:"track_ids"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if len(body.TrackIDs) != maxRecommendTrackIDs {
		t.Fatalf("expected track_ids capped at %d, got %d", maxRecommendTrackIDs, len(body.TrackIDs))
	}
}

func TestRecommendHandler_KCappedAtMax(t *testing.T) {
	n := maxSimilarK + 20
	tracks := make([]Track, n)
	vectors := make([]float32, 0, n*vectorDim)
	idIndex := make(map[string]int, n)
	for i := 0; i < n; i++ {
		id := strconv.Itoa(i)
		tracks[i] = Track{TrackID: id}
		row := make([]float32, vectorDim)
		row[0] = 1
		vectors = append(vectors, row...)
		idIndex[id] = i
	}
	c := &Catalog{tracks: tracks, vectors: vectors, idIndex: idIndex}

	req := httptest.NewRequest(http.MethodPost, "/recommend", strings.NewReader(`{"track_ids": ["0"], "k": 9999}`))
	rec := httptest.NewRecorder()

	c.recommendHandler(rec, req)

	var body struct {
		Results []Match `json:"results"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if len(body.Results) != maxSimilarK {
		t.Fatalf("expected k capped at %d, got %d", maxSimilarK, len(body.Results))
	}
}

func TestRecommendHandler_CORSHeadersPresent(t *testing.T) {
	c := fixtureCatalog()
	handler := withCORS(c.recommendHandler)
	req := httptest.NewRequest(http.MethodOptions, "/recommend", nil)
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("expected CORS header, got %+v", rec.Header())
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for OPTIONS preflight, got %d", rec.Code)
	}
}

func fixtureNormalization() *Normalization {
	return &Normalization{
		Features: []string{
			"danceability", "energy", "loudness", "speechiness",
			"acousticness", "instrumentalness", "liveness", "valence", "tempo",
		},
		Means: []float64{0.5, 0.5, -10, 0.05, 0.3, 0.1, 0.15, 0.5, 110},
		Stds:  []float64{0.2, 0.2, 5, 0.05, 0.2, 0.2, 0.1, 0.2, 20},
	}
}

func TestMoodHandler_ReturnsResultsForKnownProfile(t *testing.T) {
	c := fixtureCatalog()
	c.normalization = fixtureNormalization()
	req := httptest.NewRequest(http.MethodGet, "/mood?name=chill&k=3", nil)
	rec := httptest.NewRecorder()

	c.moodHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Name    string  `json:"name"`
		Results []Match `json:"results"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if body.Name != "chill" {
		t.Fatalf("expected name=chill, got %q", body.Name)
	}
	if len(body.Results) == 0 {
		t.Fatalf("expected at least one result")
	}
}

func TestMoodHandler_MissingNameReturns400(t *testing.T) {
	c := fixtureCatalog()
	c.normalization = fixtureNormalization()
	req := httptest.NewRequest(http.MethodGet, "/mood", nil)
	rec := httptest.NewRecorder()

	c.moodHandler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestMoodHandler_UnknownNameReturns404(t *testing.T) {
	c := fixtureCatalog()
	c.normalization = fixtureNormalization()
	req := httptest.NewRequest(http.MethodGet, "/mood?name=nonexistent", nil)
	rec := httptest.NewRecorder()

	c.moodHandler(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestMoodHandler_503WhenNormalizationUnavailable(t *testing.T) {
	c := fixtureCatalog() // normalization is nil by default
	req := httptest.NewRequest(http.MethodGet, "/mood?name=chill", nil)
	rec := httptest.NewRecorder()

	c.moodHandler(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
}

func TestMoodHandler_KCappedAtMax(t *testing.T) {
	n := maxMoodK + 20
	tracks := make([]Track, n)
	vectors := make([]float32, 0, n*vectorDim)
	idIndex := make(map[string]int, n)
	for i := 0; i < n; i++ {
		id := strconv.Itoa(i)
		tracks[i] = Track{TrackID: id}
		row := make([]float32, vectorDim)
		row[0] = 1
		vectors = append(vectors, row...)
		idIndex[id] = i
	}
	c := &Catalog{tracks: tracks, vectors: vectors, idIndex: idIndex, normalization: fixtureNormalization()}

	req := httptest.NewRequest(http.MethodGet, "/mood?name=chill&k=9999", nil)
	rec := httptest.NewRecorder()

	c.moodHandler(rec, req)

	var body struct {
		Results []Match `json:"results"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if len(body.Results) != maxMoodK {
		t.Fatalf("expected k capped at %d, got %d", maxMoodK, len(body.Results))
	}
}

func TestMoodHandler_CORSHeadersPresent(t *testing.T) {
	c := fixtureCatalog()
	c.normalization = fixtureNormalization()
	handler := withCORS(c.moodHandler)
	req := httptest.NewRequest(http.MethodOptions, "/mood", nil)
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("expected CORS header, got %+v", rec.Header())
	}
}
