package main

// Benchmarks behind the README's /search and /similar numbers.
//
// By default they run against a synthetic catalog the same size as the real
// one (1,141,362 tracks). Set HARMONY_FEATURES / HARMONY_VECTORS to the
// pipeline's real exports to benchmark against the actual data:
//
//	HARMONY_FEATURES=data/features.json HARMONY_VECTORS=data/vectors.bin \
//	  go test -run '^$' -bench . -benchtime 20x
//
// BenchmarkSearch/naive is the pre-index implementation (lowercase and
// split every track's strings on every request), kept here only as a
// reference point. It is not used by the server.

import (
	"math/rand"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const syntheticCatalogSize = 1_141_362

var (
	benchOnce    sync.Once
	benchCatalog *Catalog
)

func loadBenchCatalog(b *testing.B) *Catalog {
	b.Helper()
	benchOnce.Do(func() {
		if fp := os.Getenv("HARMONY_FEATURES"); fp != "" {
			c, err := loadCatalog(fp)
			if err != nil {
				b.Fatalf("loading %s: %v", fp, err)
			}
			vp := os.Getenv("HARMONY_VECTORS")
			if vp == "" {
				vp = "data/vectors.bin"
			}
			if c.vectors, err = loadVectors(vp, len(c.tracks)); err != nil {
				b.Fatalf("loading %s: %v", vp, err)
			}
			benchCatalog = c
			return
		}
		benchCatalog = syntheticCatalog(syntheticCatalogSize)
	})
	return benchCatalog
}

// syntheticCatalog builds n tracks with random unit vectors and
// plausible-looking names/artists. Deterministic (fixed seed).
func syntheticCatalog(n int) *Catalog {
	rng := rand.New(rand.NewSource(42))
	words := []string{"Love", "Night", "Blue", "Fire", "Dream", "City", "Heart", "Rain", "Gold", "River", "Echo", "Wild"}
	tracks := make([]Track, n)
	vectors := make([]float32, n*vectorDim)
	idIndex := make(map[string]int, n)
	for i := 0; i < n; i++ {
		id := "t" + strconv.Itoa(i)
		tracks[i] = Track{
			TrackID:   id,
			TrackName: words[rng.Intn(len(words))] + " " + words[rng.Intn(len(words))] + " " + strconv.Itoa(i),
			Artists:   "Artist " + strconv.Itoa(rng.Intn(200_000)) + ";Band " + strconv.Itoa(rng.Intn(50_000)),
		}
		idIndex[id] = i
		v := vectors[i*vectorDim : (i+1)*vectorDim]
		var norm float32
		for d := range v {
			v[d] = float32(rng.NormFloat64())
			norm += v[d] * v[d]
		}
		inv := 1 / sqrt32(norm)
		for d := range v {
			v[d] *= inv
		}
	}
	return &Catalog{tracks: tracks, vectors: vectors, idIndex: idIndex, searchIndex: buildSearchIndex(tracks)}
}

func sqrt32(x float32) float32 {
	// Newton's method is plenty for normalizing benchmark fixtures.
	z := x
	for i := 0; i < 20; i++ {
		z -= (z*z - x) / (2 * z)
	}
	return z
}

// naiveSearch is the pre-index /search: same matching semantics as
// Catalog.search, but it lowercases and splits every track's strings, and
// runs the regex on every artist token, on every request.
func (c *Catalog) naiveSearch(query string, limit int) []SearchResult {
	q := strings.ToLower(query)
	artistRe := regexp.MustCompile(`\b` + regexp.QuoteMeta(q) + `\b`)
	results := make([]SearchResult, 0, limit)
	for _, t := range c.tracks {
		match := strings.Contains(strings.ToLower(t.TrackName), q)
		if !match {
			for _, a := range strings.Split(t.Artists, ";") {
				if artistRe.MatchString(strings.ToLower(a)) {
					match = true
					break
				}
			}
		}
		if match {
			results = append(results, SearchResult{TrackID: t.TrackID, TrackName: t.TrackName, Artists: t.Artists})
			if len(results) >= limit {
				break
			}
		}
	}
	return results
}

// A query that matches nothing forces a full scan of the catalog -- the
// worst case, and the one the README's latency numbers describe.
const rareQuery = "zzqx nonexistent"

func BenchmarkSearch(b *testing.B) {
	c := loadBenchCatalog(b)
	b.Run("naive", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			c.naiveSearch(rareQuery, 20)
		}
	})
	b.Run("indexed", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			c.search(rareQuery, 20)
		}
	})
}

func BenchmarkSimilar(b *testing.B) {
	c := loadBenchCatalog(b)
	for i := 0; i < b.N; i++ {
		c.nearestNeighbors(i%len(c.tracks), 10)
	}
}

func TestNaiveAndIndexedSearchAgree(t *testing.T) {
	c := syntheticCatalog(5_000)
	for _, q := range []string{"love", "artist 12", "band", "fire night", rareQuery} {
		got, want := c.search(q, 50), c.naiveSearch(q, 50)
		if len(got) != len(want) {
			t.Fatalf("q=%q: indexed returned %d results, naive %d", q, len(got), len(want))
		}
		for i := range got {
			if got[i].TrackID != want[i].TrackID {
				t.Fatalf("q=%q: result %d differs: %s vs %s", q, i, got[i].TrackID, want[i].TrackID)
			}
		}
	}
}
