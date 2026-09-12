package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func fixtureCatalog() *Catalog {
	tracks := []Track{
		{TrackID: "1", TrackName: "Bohemian Rhapsody", Artists: "Queen", Genre: "rock", TempoBPM: 144.0, Energy: 55, Danceability: 40, Valence: 30},
		{TrackID: "2", TrackName: "Yesterday", Artists: "The Beatles", Genre: "pop", TempoBPM: 96.5, Energy: 20, Danceability: 45, Valence: 25},
		{TrackID: "3", TrackName: "Radio Ga Ga", Artists: "Queen", Genre: "rock", TempoBPM: 138.0, Energy: 60, Danceability: 50, Valence: 45},
		{TrackID: "4", TrackName: "Someone Like You", Artists: "Adele", Genre: "pop", TempoBPM: 67.0, Energy: 15, Danceability: 30, Valence: 10},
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
	c := fixtureCatalog()
	results := c.search("queen", 20)
	want := SearchResult{TrackID: "1", TrackName: "Bohemian Rhapsody", Artists: "Queen", Genre: "rock"}
	if results[0] != want {
		t.Fatalf("expected %+v, got %+v", want, results[0])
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
