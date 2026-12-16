package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strings"
)

// trackStore is the catalog's track metadata in a memory-compact, columnar
// layout. The obvious representation -- a []Track of individually allocated
// Go strings, a map[string]int id index, and per-track lowercase copies for
// /search -- needed a ~513 MiB live heap at 1.14M tracks, too much for a
// 512 MB container. Here every string lives in one of two shared arenas
// (one allocation each, addressed by uint32 offsets), numeric fields are
// narrowed to the smallest type that holds them exactly, and the id index is
// a sorted []uint32 searched with binary search instead of a hash map.
//
// Track values handed out by track() are cheap views: their string fields
// are substrings of the arena, so building one copies no string data.
type trackStore struct {
	// text holds, for each track i, its id, name and artists back to back.
	// textOff[3i], [3i+1], [3i+2] are where each starts; the artists end
	// where the next track's id begins (textOff[3(i+1)], with a sentinel).
	text    string
	textOff []uint32

	// lower holds, for each track, its lowercase name and lowercase artist
	// tokens separated by NUL bytes -- the /search index. lowerOff has n+1
	// entries.
	lower    string
	lowerOff []uint32

	tempoTenths  []uint16 // tempo in tenths of a BPM (the export rounds to 0.1)
	energy       []uint8  // 0-100
	danceability []uint8  // 0-100
	valence      []uint8  // 0-100
	clusterID    []int16
	genreIdx     []uint16 // index into genres; genres are heavily repeated
	genres       []string

	byID []uint32 // track indices sorted by track id
}

// len returns the number of tracks.
func (s *trackStore) len() int { return len(s.tempoTenths) }

func (s *trackStore) id(i int) string {
	return s.text[s.textOff[3*i]:s.textOff[3*i+1]]
}

// track materializes track i as a Track value without copying string data.
func (s *trackStore) track(i int) Track {
	return Track{
		TrackID:      s.text[s.textOff[3*i]:s.textOff[3*i+1]],
		TrackName:    s.text[s.textOff[3*i+1]:s.textOff[3*i+2]],
		Artists:      s.text[s.textOff[3*i+2]:s.textOff[3*i+3]],
		Genre:        s.genres[s.genreIdx[i]],
		TempoBPM:     float64(s.tempoTenths[i]) / 10,
		Energy:       int(s.energy[i]),
		Danceability: int(s.danceability[i]),
		Valence:      int(s.valence[i]),
		ClusterID:    int(s.clusterID[i]),
	}
}

// lookup finds a track's index by id in O(log n).
func (s *trackStore) lookup(id string) (int, bool) {
	j := sort.Search(len(s.byID), func(k int) bool { return s.id(int(s.byID[k])) >= id })
	if j < len(s.byID) && s.id(int(s.byID[j])) == id {
		return int(s.byID[j]), true
	}
	return 0, false
}

// searchKey returns track i's NUL-separated lowercase name+artists.
func (s *trackStore) searchKey(i int) string {
	return s.lower[s.lowerOff[i]:s.lowerOff[i+1]]
}

// storeBuilder accumulates tracks one at a time (so the loader can stream a
// large JSON file without ever holding a []Track) and freezes them into a
// trackStore.
type storeBuilder struct {
	text     strings.Builder
	lower    strings.Builder
	s        trackStore
	genreMap map[string]uint16
}

func newStoreBuilder(sizeHint int) *storeBuilder {
	b := &storeBuilder{genreMap: map[string]uint16{}}
	b.s.textOff = make([]uint32, 0, 3*sizeHint+1)
	b.s.lowerOff = make([]uint32, 0, sizeHint+1)
	b.s.tempoTenths = make([]uint16, 0, sizeHint)
	b.s.energy = make([]uint8, 0, sizeHint)
	b.s.danceability = make([]uint8, 0, sizeHint)
	b.s.valence = make([]uint8, 0, sizeHint)
	b.s.clusterID = make([]int16, 0, sizeHint)
	b.s.genreIdx = make([]uint16, 0, sizeHint)
	return b
}

// maxArenaBytes keeps every offset representable as a uint32.
const maxArenaBytes = math.MaxUint32

func (b *storeBuilder) add(t Track) error {
	if b.text.Len()+len(t.TrackID)+len(t.TrackName)+len(t.Artists) >= maxArenaBytes {
		return fmt.Errorf("catalog text exceeds %d bytes", maxArenaBytes)
	}
	b.s.textOff = append(b.s.textOff, uint32(b.text.Len()))
	b.text.WriteString(t.TrackID)
	b.s.textOff = append(b.s.textOff, uint32(b.text.Len()))
	b.text.WriteString(t.TrackName)
	b.s.textOff = append(b.s.textOff, uint32(b.text.Len()))
	b.text.WriteString(t.Artists)

	b.s.lowerOff = append(b.s.lowerOff, uint32(b.lower.Len()))
	b.lower.WriteString(strings.ToLower(t.TrackName))
	for _, a := range strings.Split(t.Artists, ";") {
		b.lower.WriteByte(0)
		b.lower.WriteString(strings.ToLower(a))
	}

	gi, ok := b.genreMap[t.Genre]
	if !ok {
		if len(b.s.genres) >= math.MaxUint16 {
			return fmt.Errorf("more than %d distinct genres", math.MaxUint16)
		}
		gi = uint16(len(b.s.genres))
		b.genreMap[t.Genre] = gi
		b.s.genres = append(b.s.genres, t.Genre)
	}
	b.s.genreIdx = append(b.s.genreIdx, gi)
	b.s.tempoTenths = append(b.s.tempoTenths, uint16(clamp(math.Round(t.TempoBPM*10), 0, math.MaxUint16)))
	b.s.energy = append(b.s.energy, uint8(clamp(float64(t.Energy), 0, 255)))
	b.s.danceability = append(b.s.danceability, uint8(clamp(float64(t.Danceability), 0, 255)))
	b.s.valence = append(b.s.valence, uint8(clamp(float64(t.Valence), 0, 255)))
	b.s.clusterID = append(b.s.clusterID, int16(clamp(float64(t.ClusterID), math.MinInt16, math.MaxInt16)))
	return nil
}

func clamp(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, v))
}

func (b *storeBuilder) build() *trackStore {
	s := &b.s
	s.text = b.text.String()
	s.lower = b.lower.String()
	s.textOff = append(s.textOff, uint32(len(s.text)))
	s.lowerOff = append(s.lowerOff, uint32(len(s.lower)))

	n := s.len()
	s.byID = make([]uint32, n)
	for i := range s.byID {
		s.byID[i] = uint32(i)
	}
	sort.Slice(s.byID, func(a, c int) bool { return s.id(int(s.byID[a])) < s.id(int(s.byID[c])) })
	return s
}

// newCatalog builds a Catalog from in-memory tracks and their flat vectors
// (len(tracks)*vectorDim floats, or nil to attach later).
func newCatalog(tracks []Track, vectors []float32) *Catalog {
	b := newStoreBuilder(len(tracks))
	for _, t := range tracks {
		if err := b.add(t); err != nil {
			panic(err) // only reachable with >4 GB of track text
		}
	}
	return &Catalog{store: b.build(), vectors: vectors}
}

// loadCatalog streams features.json (a JSON array of Track objects) into a
// trackStore one element at a time, so peak memory stays close to the final
// compact size instead of holding the whole decoded array at once.
func loadCatalog(path string) (*Catalog, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening feature file: %w", err)
	}
	defer f.Close()

	// ~225 bytes of JSON per track in the real export; only a capacity hint.
	sizeHint := 1024
	if fi, err := f.Stat(); err == nil {
		sizeHint = int(fi.Size()/200) + 1
	}

	dec := json.NewDecoder(bufio.NewReaderSize(f, 1<<20))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return nil, fmt.Errorf("decoding feature file: expected a JSON array")
	}
	b := newStoreBuilder(sizeHint)
	for dec.More() {
		var t Track
		if err := dec.Decode(&t); err != nil {
			return nil, fmt.Errorf("decoding feature file: %w", err)
		}
		if err := b.add(t); err != nil {
			return nil, err
		}
	}
	if _, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("decoding feature file: %w", err)
	}
	return &Catalog{store: b.build()}, nil
}

// loadVectors reads the flat binary float32 vector file produced by
// pipeline/clean_and_export.py's export_vectors_binary -- numTracks*vectorDim
// float32s, little-endian, no header. The file's length is validated against
// numTracks (from the already-loaded metadata) rather than trusting a
// separate header. It decodes through a small buffer instead of reading the
// whole file first, so loading never needs two copies of the vectors.
func loadVectors(path string, numTracks int) ([]float32, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening vectors file: %w", err)
	}
	defer f.Close()

	wantBytes := int64(numTracks) * vectorDim * 4
	fi, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat vectors file: %w", err)
	}
	if fi.Size() != wantBytes {
		return nil, fmt.Errorf("vectors file is %d bytes, expected %d (%d tracks * %d dims * 4 bytes) -- does it match the loaded features file?",
			fi.Size(), wantBytes, numTracks, vectorDim)
	}

	vectors := make([]float32, numTracks*vectorDim)
	buf := make([]byte, 1<<20)
	r := bufio.NewReaderSize(f, len(buf))
	for i := 0; i < len(vectors); {
		chunk := min(len(buf)/4, len(vectors)-i)
		if _, err := io.ReadFull(r, buf[:chunk*4]); err != nil {
			return nil, fmt.Errorf("reading vectors file: %w", err)
		}
		for j := 0; j < chunk; j++ {
			vectors[i+j] = math.Float32frombits(binary.LittleEndian.Uint32(buf[j*4:]))
		}
		i += chunk
	}
	return vectors, nil
}
