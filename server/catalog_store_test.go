package main

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

var storeFixture = []Track{
	{TrackID: "b2", TrackName: "Under Pressure", Artists: "Queen;David Bowie", Genre: "rock", TempoBPM: 113.9, Energy: 72, Danceability: 67, Valence: 46, ClusterID: 3},
	{TrackID: "a1", TrackName: "Héroes", Artists: "David Bowie", Genre: "rock", TempoBPM: 0, Energy: 0, Danceability: 100, Valence: 100, ClusterID: 0},
	{TrackID: "c3", TrackName: "", Artists: "", Genre: "Unknown", TempoBPM: 250.5, Energy: 5, Danceability: 5, Valence: 5, ClusterID: 14},
}

func TestTrackStore_RoundTripsEveryField(t *testing.T) {
	c := newCatalog(storeFixture, nil)
	if c.len() != len(storeFixture) {
		t.Fatalf("expected %d tracks, got %d", len(storeFixture), c.len())
	}
	for i, want := range storeFixture {
		if got := c.track(i); got != want {
			t.Errorf("track %d: expected %+v, got %+v", i, want, got)
		}
	}
}

func TestTrackStore_LookupByID(t *testing.T) {
	c := newCatalog(storeFixture, nil)
	for i, tr := range storeFixture {
		idx, ok := c.lookup(tr.TrackID)
		if !ok || idx != i {
			t.Errorf("lookup(%q): expected (%d, true), got (%d, %v)", tr.TrackID, i, idx, ok)
		}
	}
	for _, missing := range []string{"", "a", "b", "zzz", "a10"} {
		if _, ok := c.lookup(missing); ok {
			t.Errorf("lookup(%q): expected miss", missing)
		}
	}
}

func TestTrackStore_InternsGenres(t *testing.T) {
	c := newCatalog(storeFixture, nil)
	if got := len(c.store.genres); got != 2 {
		t.Fatalf("expected 2 distinct genres stored once each, got %d: %v", got, c.store.genres)
	}
}

func TestTrackStore_SearchKeyIsLowercaseNameThenArtistTokens(t *testing.T) {
	c := newCatalog(storeFixture, nil)
	if got, want := c.store.searchKey(0), "under pressure\x00queen\x00david bowie"; got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestSearch_MatchesNonASCIIName(t *testing.T) {
	c := newCatalog(storeFixture, nil)
	if got := c.search("HÉROES", 10); len(got) != 1 || got[0].TrackID != "a1" {
		t.Fatalf("expected a1, got %+v", got)
	}
}

func writeFixtureFiles(t *testing.T, tracks []Track) (featuresPath, vectorsPath string) {
	t.Helper()
	dir := t.TempDir()
	featuresPath = filepath.Join(dir, "features.json")
	data, err := json.Marshal(tracks)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(featuresPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	vectorsPath = filepath.Join(dir, "vectors.bin")
	buf := make([]byte, len(tracks)*vectorDim*4)
	for i := 0; i < len(tracks)*vectorDim; i++ {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(float32(i)))
	}
	if err := os.WriteFile(vectorsPath, buf, 0o600); err != nil {
		t.Fatal(err)
	}
	return featuresPath, vectorsPath
}

func TestLoadCatalog_StreamsJSONFile(t *testing.T) {
	fp, vp := writeFixtureFiles(t, storeFixture)
	c, err := loadCatalog(fp)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range storeFixture {
		if got := c.track(i); got != want {
			t.Errorf("track %d: expected %+v, got %+v", i, want, got)
		}
	}
	vectors, err := loadVectors(vp, c.len())
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range vectors {
		if v != float32(i) {
			t.Fatalf("vector value %d: expected %v, got %v", i, float32(i), v)
		}
	}
}

func TestLoadCatalog_RejectsNonArray(t *testing.T) {
	p := filepath.Join(t.TempDir(), "features.json")
	if err := os.WriteFile(p, []byte(`{"track_id":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadCatalog(p); err == nil {
		t.Fatal("expected an error for a non-array features file")
	}
}

func TestLoadCatalog_RejectsTruncatedFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "features.json")
	if err := os.WriteFile(p, []byte(`[{"track_id":"x"},{"track_id":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadCatalog(p); err == nil {
		t.Fatal("expected an error for a truncated features file")
	}
}

func TestLoadVectors_RejectsSizeMismatch(t *testing.T) {
	_, vp := writeFixtureFiles(t, storeFixture)
	if _, err := loadVectors(vp, len(storeFixture)+1); err == nil {
		t.Fatal("expected an error when the vectors file doesn't match the track count")
	}
}
