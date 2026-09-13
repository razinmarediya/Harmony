# Genre Clusters Endpoint Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add the optional `GET /genre-clusters` endpoint from the README's roadmap: k-means over the same normalized 9-dim audio vectors already used for similarity search, giving the project its first genuine off-the-shelf "unsupervised ML" component (everything else is hand-rolled math — z-score normalization and cosine similarity — not a library-driven ML algorithm).

**Architecture:** Clustering happens entirely in the Python pipeline (scikit-learn `KMeans` over the vectors `engineer_features` already produces), matching the project's existing split: Python does data/ML work, Go just serves precomputed flat files with no ML runtime. Two new artifacts come out of the pipeline: a `cluster_id` added to each record in `features.json` (same pattern as `tempo_bpm`/`energy`/etc.), and a new `server/data/clusters.json` with one summary object per cluster (size, dominant real genre, average audio features, a few representative tracks). The Go server loads `clusters.json` once at startup, best-effort (missing file logs a warning and the endpoint degrades to `503` rather than crashing the whole server), and serves it via a new handler.

**Tech Stack:** `scikit-learn` (new pipeline dependency — the project's first real ML library), Go standard library only on the server side.

**Spec:** No separate spec file — this is the "Optional: add a `/genre-clusters` endpoint (k-means over the same vectors) for an extra 'unsupervised ML' talking point" line from `README.md`'s "Weekend build order" checklist, confirmed with the user as the next thing to build.

## Global Constraints

- No ML runtime in Go — clustering is a pipeline-time (Python) computation only, consistent with the project's existing "why vectors are exported to a flat file" design note in the README.
- `/genre-clusters` must degrade gracefully (503, not a crash) when `clusters.json` doesn't exist yet — the same machine's `features.json` from Phase 3/4 doesn't have `cluster_id`, so this must not break `/search`/`/similar` for anyone who hasn't rerun the pipeline.
- Reuse the existing per-track raw-feature averaging pattern from `Match` (energy/danceability/valence as 0-100 ints, tempo as raw BPM) for cluster summaries, so the API's number conventions stay consistent across endpoints.
- The existing `pipeline/test_clean_and_export.py` has a bug this plan fixes in passing: its module-level `pytestmark = pytest.mark.skipif(...)` currently skips ALL tests in the file (including the DB-free `export_for_go` test) whenever `DATABASE_URL` is unset — narrow that mark to only the tests that actually need Postgres.

---

## File Structure

- Modify: `pipeline/clean_and_export.py` — add `cluster_tracks(df, k)` and `summarize_clusters(df, k)`, wire them into `main()`, add `--k-clusters` CLI arg, renumber the `[N/M]` progress prints.
- Modify: `pipeline/requirements.txt` — add `scikit-learn`.
- Modify: `pipeline/test_clean_and_export.py` — fix the over-broad `pytestmark`, add tests for the two new functions, update `test_export_for_go_includes_raw_audio_features`'s fixture to include `cluster_id`.
- Modify: `server/main.go` — add `ClusterID` to `Track`, add `ClusterSampleTrack`/`ClusterSummary`/`ClustersFile` types, `loadClusters`, `clusters` field on `Catalog`, `genreClustersHandler`, register the route.
- Modify: `server/main_test.go` — tests for the new handler (list all, single track lookup, 404, 503-when-unavailable).
- Modify: `README.md` — document the endpoint, update the architecture diagram and checklist.

---

### Task 1: Pipeline clustering + summary functions

**Files:**
- Modify: `pipeline/clean_and_export.py`
- Modify: `pipeline/requirements.txt`
- Modify: `pipeline/test_clean_and_export.py`

**Interfaces:**
- Consumes: `engineer_features(engine)`'s existing output (`df` with a `vector` column per row, plus `track_genre`/`popularity`/raw feature columns already on it from `CLEAN_TABLE`).
- Produces: `cluster_tracks(df: pd.DataFrame, k: int) -> pd.DataFrame` (returns `df` with a new `cluster_id` int column) and `summarize_clusters(df: pd.DataFrame, k: int) -> dict` (the exact shape `clusters.json` will hold). Task 2 (Go) depends on this JSON shape being stable.

- [ ] **Step 1: Add scikit-learn to requirements**

Add to `pipeline/requirements.txt`:
```
scikit-learn>=1.3
```

- [ ] **Step 2: Fix the test file's over-broad skip marker and add failing tests for the new functions**

In `pipeline/test_clean_and_export.py`, replace the module-level marker:

```python
requires_db = pytest.mark.skipif(
    "DATABASE_URL" not in os.environ,
    reason="requires a live Postgres via DATABASE_URL",
)
```

Remove the old `pytestmark = pytest.mark.skipif(...)` line, and add `@requires_db` directly above each of `test_clean_with_sql_keeps_most_popular_duplicate`, `test_clean_with_sql_drops_zero_vector_rows`, and `test_engineer_features_z_score_normalizes`. Leave `test_export_for_go_includes_raw_audio_features` undecorated (it never needed Postgres and was being incorrectly skipped).

Then add these new tests (no DB required):

```python
def test_cluster_tracks_groups_nearby_points(): 
    df = pd.DataFrame({
        "track_id": ["e1", "e2", "e3", "e4"],
        "vector": [[0.0, 0.0], [0.05, -0.05], [5.0, 5.0], [5.05, 4.95]],
    })

    result = cae.cluster_tracks(df, k=2)

    assert set(result.columns) - set(df.columns) == {"cluster_id"}
    e1_cluster = result.loc[result["track_id"] == "e1", "cluster_id"].iloc[0]
    e2_cluster = result.loc[result["track_id"] == "e2", "cluster_id"].iloc[0]
    e3_cluster = result.loc[result["track_id"] == "e3", "cluster_id"].iloc[0]
    e4_cluster = result.loc[result["track_id"] == "e4", "cluster_id"].iloc[0]
    assert e1_cluster == e2_cluster
    assert e3_cluster == e4_cluster
    assert e1_cluster != e3_cluster


def test_summarize_clusters_picks_dominant_genre_and_averages():
    df = pd.DataFrame([
        {"track_id": "f1", "track_name": "Song A", "artists": "Art A", "track_genre": "rock",
         "popularity": 80, "tempo": 120.0, "energy": 0.6, "danceability": 0.5, "valence": 0.4, "cluster_id": 0},
        {"track_id": "f2", "track_name": "Song B", "artists": "Art B", "track_genre": "rock",
         "popularity": 60, "tempo": 130.0, "energy": 0.8, "danceability": 0.7, "valence": 0.6, "cluster_id": 0},
        {"track_id": "f3", "track_name": "Song C", "artists": "Art C", "track_genre": "jazz",
         "popularity": 40, "tempo": 90.0, "energy": 0.2, "danceability": 0.3, "valence": 0.5, "cluster_id": 0},
        {"track_id": "f4", "track_name": "Song D", "artists": "Art D", "track_genre": "blues",
         "popularity": 20, "tempo": 100.0, "energy": 0.5, "danceability": 0.5, "valence": 0.5, "cluster_id": 1},
    ])

    result = cae.summarize_clusters(df, k=2)

    assert result["k"] == 2
    cluster0 = next(c for c in result["clusters"] if c["cluster_id"] == 0)
    assert cluster0["size"] == 3
    assert cluster0["dominant_genre"] == "rock"
    assert cluster0["avg_tempo_bpm"] == pytest.approx((120.0 + 130.0 + 90.0) / 3, abs=0.1)
    assert [t["track_id"] for t in cluster0["sample_tracks"]] == ["f1", "f2", "f3"]
```

Add `import pandas as pd` (already present) — no new imports needed in the test file beyond what's already there.

- [ ] **Step 3: Run tests to verify they fail**

Run: `wsl.exe -e bash -lc 'cd /mnt/c/spotify-recommender/pipeline && python3 -m pytest test_clean_and_export.py -v -k "cluster"'`
Expected: FAIL — `cluster_tracks`/`summarize_clusters` don't exist yet.

- [ ] **Step 4: Implement `cluster_tracks` and `summarize_clusters`**

Add near the top of `pipeline/clean_and_export.py`, with the other imports:

```python
from sklearn.cluster import KMeans
from sklearn.metrics import silhouette_score
```

Add after `engineer_features`:

```python
def cluster_tracks(df: pd.DataFrame, k: int) -> pd.DataFrame:
    """
    K-means over the already-normalized vectors from engineer_features.
    Reconstructs the feature matrix from the vector column rather than
    threading a separate normalized-matrix argument through, so this
    function only depends on engineer_features' existing output shape.
    """
    print(f"[4/6] Clustering into {k} groups with k-means over the normalized vectors...")
    matrix = np.array(df["vector"].tolist())
    km = KMeans(n_clusters=k, n_init=10, random_state=42)
    df = df.copy()
    df["cluster_id"] = km.fit_predict(matrix)

    sample_n = min(5000, len(matrix))
    score = silhouette_score(matrix, df["cluster_id"].values, sample_size=sample_n, random_state=42)
    print(f"      -> silhouette score ({sample_n}-point sample): {score:.3f}")
    return df


def summarize_clusters(df: pd.DataFrame, k: int) -> dict:
    print(f"[6/6] Summarizing {k} clusters...")
    clusters = []
    for cluster_id, group in df.groupby("cluster_id"):
        samples = group.nlargest(5, "popularity")[["track_id", "track_name", "artists"]]
        clusters.append({
            "cluster_id": int(cluster_id),
            "size": int(len(group)),
            "dominant_genre": group["track_genre"].mode().iloc[0],
            "avg_tempo_bpm": round(float(group["tempo"].mean()), 1),
            "avg_energy": round(float(group["energy"].mean()) * 100),
            "avg_danceability": round(float(group["danceability"].mean()) * 100),
            "avg_valence": round(float(group["valence"].mean()) * 100),
            "sample_tracks": samples.to_dict(orient="records"),
        })
    clusters.sort(key=lambda c: c["cluster_id"])
    return {"k": k, "clusters": clusters}
```

Update the existing progress prints to renumber `[1/4]` -> `[1/6]`, `[2/4]` -> `[2/6]`, `[3/4]` -> `[3/6]`, and the export step `[4/4]` -> `[5/6]` (in `load_raw_csv_to_postgres`, `clean_with_sql`, `engineer_features`, and `export_for_go` respectively), since there are now 6 pipeline steps instead of 4.

Update `export_for_go`'s record dict to include `cluster_id`:

```python
        {
            "track_id": row.track_id,
            "track_name": row.track_name,
            "artists": row.artists,
            "genre": row.track_genre,
            "vector": row.vector,
            "tempo_bpm": round(row.tempo, 1),
            "energy": round(row.energy * 100),
            "danceability": round(row.danceability * 100),
            "valence": round(row.valence * 100),
            "cluster_id": int(row.cluster_id),
        }
```

Update `test_export_for_go_includes_raw_audio_features`'s fixture DataFrame to add a `"cluster_id": 3` field to its single row, and add an assertion `assert records[0]["cluster_id"] == 3`.

Update `main()`:

```python
def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--csv", default="../data/spotify-tracks.csv")
    parser.add_argument("--out", default="../server/data/features.json")
    parser.add_argument("--clusters-out", default="../server/data/clusters.json")
    parser.add_argument("--k-clusters", type=int, default=15)
    args = parser.parse_args()

    db_url = os.environ.get("DATABASE_URL")
    if not db_url:
        print("ERROR: set DATABASE_URL, e.g. postgresql://spotify:spotify@localhost:5432/spotify", file=sys.stderr)
        sys.exit(1)

    engine = create_engine(db_url)
    load_raw_csv_to_postgres(engine, args.csv)
    clean_with_sql(engine)
    df = engineer_features(engine)
    df = cluster_tracks(df, args.k_clusters)
    export_for_go(df, args.out)
    clusters_summary = summarize_clusters(df, args.k_clusters)
    with open(args.clusters_out, "w") as f:
        json.dump(clusters_summary, f)
    print(f"      -> wrote {len(clusters_summary['clusters'])} cluster summaries -> {args.clusters_out}")
```

- [ ] **Step 5: Run tests to verify they pass**

Run: `wsl.exe -e bash -lc 'cd /mnt/c/spotify-recommender/pipeline && pip install --break-system-packages -q scikit-learn && python3 -m pytest test_clean_and_export.py -v'`
Expected: PASS for all tests in the file, including the previously-mis-skipped `test_export_for_go_includes_raw_audio_features` (now runs even without `DATABASE_URL` since it no longer inherits the module-wide skip) and the 3 `DATABASE_URL`-gated tests (which DO run here since this session already has `DATABASE_URL` reachable via the WSL Postgres from Phase 4).

- [ ] **Step 6: Commit**

```bash
cd "C:/spotify-recommender"
git add pipeline/clean_and_export.py pipeline/requirements.txt pipeline/test_clean_and_export.py
git commit -m "Add k-means genre clustering to the pipeline"
```

---

### Task 2: `GET /genre-clusters` Go endpoint

**Files:**
- Modify: `server/main.go`
- Modify: `server/main_test.go`

**Interfaces:**
- Consumes: the `clusters.json` shape from Task 1 — `{"k": int, "clusters": [{"cluster_id": int, "size": int, "dominant_genre": string, "avg_tempo_bpm": float64, "avg_energy": int, "avg_danceability": int, "avg_valence": int, "sample_tracks": [{"track_id","track_name","artists"}]}]}`.
- Produces: `GET /genre-clusters` (all clusters) and `GET /genre-clusters?track_id=X` (the one cluster that track belongs to, 404 if unknown, 503 if clusters aren't loaded).

- [ ] **Step 1: Write the failing tests**

Add to `server/main_test.go` (extend `fixtureCatalog()` to also set `ClusterID` on each track, and add a `fixtureClusters()` helper):

```go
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
	c.tracks[0].ClusterID = 0 // track "1"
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
```

Also add `ClusterID: 0` / `ClusterID: 1` to `fixtureCatalog()`'s four track literals (track "1" and "2" -> `ClusterID: 0`, track "3" and "4" -> `ClusterID: 1`) so `TestGenreClustersHandler_ReturnsSingleClusterForTrackID` reflects a real lookup rather than a coincidental zero-value match.

- [ ] **Step 2: Run tests to verify they fail**

Run: `wsl.exe -e bash -lc 'cd /mnt/c/spotify-recommender/server && go test ./... -run TestGenreClusters -v'`
Expected: FAIL — compile error, `ClustersFile`/`ClusterSummary`/`ClusterSampleTrack`/`genreClustersHandler`/`Catalog.clusters` don't exist yet.

- [ ] **Step 3: Implement the types, loader, and handler**

Add `ClusterID` to `Track` (`server/main.go`, in the existing struct):

```go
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
	ClusterID    int       `json:"cluster_id"`
}
```

Add new types after `SearchResult`:

```go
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
```

Add `clusters *ClustersFile` to `Catalog`:

```go
type Catalog struct {
	tracks   []Track
	idIndex  map[string]int
	clusters *ClustersFile // nil until loaded; /genre-clusters degrades to 503 if absent
}
```

Add `loadClusters` next to `loadCatalog`:

```go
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
```

Add the handler after `searchHandler`:

```go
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
```

In `main()`, after loading the catalog, best-effort load clusters and register the route:

```go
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
```

- [ ] **Step 4: Run all tests to verify they pass**

Run: `wsl.exe -e bash -lc 'cd /mnt/c/spotify-recommender/server && go vet ./... && go test ./... -v'`
Expected: PASS for every test in the file (this task's 4 new tests plus all prior tests from Phases 2-4).

- [ ] **Step 5: Commit**

```bash
cd "C:/spotify-recommender"
git add server/main.go server/main_test.go
git commit -m "Add GET /genre-clusters endpoint serving precomputed k-means summaries"
```

---

### Task 3: Regenerate real data and verify end-to-end, update README

**Files:**
- Modify: `README.md`

**Interfaces:**
- Consumes: the real WSL Postgres/Go/Python environment from Phases 2-4 (already set up), the real `server/recommender` binary rebuilt from Task 2's code.
- Produces: nothing consumed by later tasks — this is the last task in the plan.

- [ ] **Step 1: Regenerate `features.json` and `clusters.json` for real**

```bash
wsl.exe -e bash -lc 'cd /mnt/c/spotify-recommender/pipeline && DATABASE_URL=postgresql://spotify:spotify@localhost:5432/spotify python3 clean_and_export.py --csv ../data/spotify-tracks.csv --out ../server/data/features.json --clusters-out ../server/data/clusters.json'
```

Expected: prints `[1/6]` through `[6/6]` progress lines ending with `wrote 15 cluster summaries -> ../server/data/clusters.json`, and prints a silhouette score.

- [ ] **Step 2: Rebuild and restart the live Go server**

```bash
wsl.exe -e bash -lc 'pkill -f /tmp/recommender-live 2>/dev/null; true'
wsl.exe -e bash -lc 'cd /mnt/c/spotify-recommender/server && go build -o /tmp/recommender-live . && echo BUILT'
wsl.exe -e bash -lc 'cd /mnt/c/spotify-recommender/server && setsid nohup /tmp/recommender-live > /tmp/recommender-live.log 2>&1 < /dev/null & disown; sleep 2; curl -s http://localhost:8080/health'
```
Expected: `ok`, and the startup log (`cat /tmp/recommender-live.log`) shows `loaded 15 genre clusters`, not the "warning: genre clusters unavailable" line.

- [ ] **Step 3: Smoke-test the real endpoint from Windows**

```bash
curl -s "http://localhost:8080/genre-clusters" | head -c 500
curl -s "http://localhost:8080/search?q=love&limit=1"
# use the track_id from the line above:
curl -s "http://localhost:8080/genre-clusters?track_id=<TRACK_ID>"
curl -s "http://localhost:8080/genre-clusters?track_id=does-not-exist" -w "\nHTTP %{http_code}\n"
```
Expected: first call returns `{"k":15,"clusters":[...]}`; the per-track call returns one cluster object whose `dominant_genre` is plausible for that track; the bad-ID call returns `HTTP 404`.

- [ ] **Step 4: Update the README**

Add a new section after "## Frontend" documenting the endpoint with a real example (using whatever `dominant_genre`/numbers came back in Step 3), add the clustering step to the architecture diagram, and check off the `/genre-clusters` line in "Weekend build order".

- [ ] **Step 5: Commit and push**

```bash
cd "C:/spotify-recommender"
git add README.md
git commit -m "Document the genre-clusters endpoint with real output"
git push
```

---

## Self-Review

**1. Spec coverage:** The single roadmap item ("Optional: add a `/genre-clusters` endpoint (k-means over the same vectors)") is fully covered: clustering computation (Task 1), the serving endpoint (Task 2), and real generated data + documentation (Task 3).

**2. Placeholder scan:** No TBD/TODO markers. Task 3's exact silhouette score / cluster contents aren't knowable until the pipeline actually runs — that's a measurement recorded into the README from real output, not a placeholder.

**3. Type consistency:** `ClusterSummary`'s fields match exactly between the Go struct (Task 2) and the Python `summarize_clusters` dict keys (Task 1): `cluster_id`, `size`, `dominant_genre`, `avg_tempo_bpm`, `avg_energy`, `avg_danceability`, `avg_valence`, `sample_tracks` (each `track_id`/`track_name`/`artists`). `Track.ClusterID` (Go) matches `cluster_id` in `features.json` records (Python). `cae.RAW_TABLE`/`CLEAN_TABLE` usage is untouched from Phase 4.
