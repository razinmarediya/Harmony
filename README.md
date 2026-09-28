# Harmony

A music discovery web app that recommends songs by audio similarity —
tempo, energy, danceability, mood — instead of listening history or
popularity. A Python/SQL data pipeline cleans and normalizes 1.14M+
tracks' audio features, a concurrent Go service serves k-nearest-neighbor
similarity search over the full catalog, and a Next.js frontend puts a
search box in front of it.

Built to demonstrate: SQL-based data cleaning, feature engineering,
concurrent systems programming (Go), containerization, CI, and load-tested
performance numbers — not a wrapper around an LLM API.

## Architecture

```
 tracks_features.csv (1.2M songs)
        |
        v
 [pipeline/clean_and_export.py]  --SQL-->  Postgres (dedupe, filter)
        |
        v  (z-score normalize audio features, kept as one numpy matrix --
        |   not a column of 1.1M+ individual Python lists)
        |--> k-means (scikit-learn) over the z-scored vectors
        |         |
        |         v
        |    server/data/clusters.json  (15 cluster summaries)
        |
        |--> unit-normalize a copy of the vectors (L2 length 1)
        v         |
 server/data/features.json           server/data/vectors.bin
 (track_id, name, artists,           (flat binary float32, unit-normalized,
  genre, cluster_id -- no vector)     numTracks * 9 dims, no header)
        |                                     |
        +------------------+------------------+
                           v
 [server/main.go]  --HTTP-->  GET /similar?track_id=X&k=10   (k capped at 100)
                    --HTTP-->  GET /search?q=X                (word-boundary artist match)
                    --HTTP-->  GET /genre-clusters[?track_id=X]
        |
        v  (fan out across goroutines; dot product on unit vectors == cosine
        |   similarity; each worker keeps a bounded top-k min-heap instead
        |   of sorting its whole chunk)
   JSON response + X-Search-Time-Ms header
```

**Why vectors are a separate binary file instead of embedded in the JSON:**
splitting hot numeric data (read on every request, scanned in a tight loop)
from cold per-track metadata (decoded once at startup) is the same pattern
vector-search libraries like FAISS use. Binary float32 halves the bytes
versus JSON floats, needs no parsing, and lets the Go server treat the
whole catalog as one flat `[]float32` instead of ~1.1M individually
heap-allocated `[]float64` slices.

**Why the vectors are exported to a flat file instead of the Go server
querying Postgres per request:** the whole catalog fits comfortably in
memory, and an in-memory scan parallelized across CPU cores is both
simpler and faster than round-tripping to the database on every search.
This is a real, defensible design choice to explain in an interview.

## Dataset

**1,141,362 tracks** after cleaning (1,204,025 raw rows), sourced from
[rodolfofigueroa/spotify-12m-songs](https://www.kaggle.com/datasets/rodolfofigueroa/spotify-12m-songs)
on Kaggle — audio features for 1.2M+ songs scraped via the Spotify Web API.
Replaces an earlier 81K-track/114-genre sample that had a real coverage
gap: no "rap" genre at all, only 579 "hip-hop" tracks, and major rap
artists showing up almost exclusively as uncredited features on tracks
tagged with unrelated genres (e.g. exactly one solo Drake track existed,
total). At 1.14M tracks, real solo and collab tracks from Drake, Kendrick
Lamar, Travis Scott, Cardi B, and Nicki Minaj all show up directly.

**License: unspecified by the source.** Kaggle's own metadata API reports
`licenseNameNullable: "Unknown"` for this dataset — the creator never set
a license tag. Unlike the previous 81K dataset (CC0), this one carries no
stated permissive license; treat it as personal/portfolio use, not
redistributable.

**Tradeoffs from switching datasets** (the pipeline handles all of these,
see `pipeline/clean_and_export.py`):
- **No genre column.** `track_genre` defaults to `"Unknown"` for every
  row. K-means clustering itself is unaffected (it never used genre as an
  input — that was always the point, see "Genre clusters" below), but
  `/genre-clusters`' `dominant_genre` field is now a no-op that always
  reads `"Unknown"`.
- **No popularity column.** Defaults to `0`. The SQL dedupe step's
  duplicate tie-break and each cluster's "sample tracks" selection fall
  back to `year` (most recent) instead.
- **Artists are a Python-list-repr string** (`"['Cardi B', 'Bad Bunny']"`)
  instead of this project's existing `";"`-joined convention. A
  `parse_artists()` step normalizes it on ingest, so the format is
  consistent going forward.

**Not included in this repo** (see `.gitignore`): the raw CSV/zip under
`data/` (330MB CSV, 102MB zip) and the pipeline's generated
`server/data/features.json` (255MB) / `server/data/vectors.bin` (41MB) —
all regenerate locally by re-running the pipeline. Download the dataset
manually from the Kaggle link above and place it under `data/` before
running the pipeline yourself.

## Quick start (Docker Compose)

```bash
docker compose up -d postgres
docker compose run --rm pipeline      # loads CSV -> Postgres -> features.json
docker compose up -d server
curl http://localhost:8080/health

# Find a track_id by name/artist instead of digging through the CSV:
curl "http://localhost:8080/search?q=bohemian" | jq '.results[0].track_id'

curl "http://localhost:8080/similar?track_id=<TRACK_ID>&k=5"
```

## Frontend

A Next.js (App Router) app at `frontend/` provides the actual search
experience: type a song title/artist, pick a match, see a ranked tracklist
with the real tempo/energy/mood numbers driving each result.

```bash
cd frontend
npm install
cp .env.example .env.local   # NEXT_PUBLIC_API_BASE_URL, defaults to localhost:8080
npm run dev                  # http://localhost:3000 -- requires the Go server running (above)
```

Built with shadcn/ui as the component/accessibility layer, restyled with a
custom warm/editorial theme (see `frontend/app/globals.css`) rather than
the default look — no purple gradients, no Inter/Geist, no plain
cards-on-white.

## Genre clusters (unsupervised ML)

Everything else in this project is hand-rolled math (z-score normalization,
cosine similarity) — `GET /genre-clusters` is the one place a real ML
library does the work: the pipeline runs scikit-learn's `KMeans` over the
same normalized 9-dim vectors used for similarity search, grouping the
whole catalog into 15 clusters with no genre labels involved. Each
cluster's `dominant_genre` is computed *after* clustering, purely as a
sanity check that the unsupervised grouping is musically coherent — it's
not an input to the clustering itself.

```bash
curl http://localhost:8080/genre-clusters | jq '.clusters[0]'

# which cluster does a specific track fall into?
curl "http://localhost:8080/genre-clusters?track_id=<TRACK_ID>"
```

**With the current (1.2M-song) dataset, `dominant_genre` is always
`"Unknown"`** — that dataset has no genre column at all (see "Dataset"
above), so there's nothing for the post-clustering sanity check to report.
The clustering itself is entirely unaffected: it only ever ran on the
9-dim audio-feature vectors, never on genre, so `dominant_genre` was
always a diagnostic label applied *after* the fact, not an input. It's
just that with this dataset there's no label available to apply.

Silhouette score on this run: **0.163** (5,000-point sample, 1.14M
tracks) — real, messy audio data doesn't cluster as cleanly as a textbook
example, comparable to the 0.158 the smaller 81K dataset produced.
`/genre-clusters` returns `503` until the pipeline has been run with the
current code (it needs `cluster_id` in `features.json` and a generated
`clusters.json` — both are gitignored, generated files).

## Running without Docker (faster iteration)

```bash
# 1. Postgres (or point DATABASE_URL at any local Postgres)
docker run -d --name pg -e POSTGRES_USER=spotify -e POSTGRES_PASSWORD=spotify \
  -e POSTGRES_DB=spotify -p 5432:5432 postgres:16-alpine

# 2. Pipeline (writes features.json metadata + a separate vectors.bin)
cd pipeline
pip install -r requirements.txt
export DATABASE_URL=postgresql://spotify:spotify@localhost:5432/spotify
python clean_and_export.py --csv ../data/spotify-12m-songs/tracks_features.csv \
  --out ../server/data/features.json \
  --vectors-out ../server/data/vectors.bin \
  --clusters-out ../server/data/clusters.json

# 3. Server (FEATURES_PATH/VECTORS_PATH/CLUSTERS_PATH env vars override the defaults below)
cd ../server
go run main.go
```

## Load testing (the number that goes on your resume)

Once the server is running:

```bash
# using hey: https://github.com/rakyll/hey
hey -n 5000 -c 50 "http://localhost:8080/similar?track_id=<TRACK_ID>&k=10"
```

Record the requests/sec and p99 latency from the output — that's your
headline metric. Try it again with `GOMAXPROCS=1 go run main.go` vs. the
default to get a number showing the concurrency actually matters — that
comparison is worth more in an interview than the raw number alone.

**Real numbers from this machine** (12 logical CPUs, full 1,141,362-track
catalog — the 1.2M-song dataset, not the original 81K one):

| Run | Requests | Concurrency | Requests/sec | p50 | p95 | p99 |
|---|---|---|---|---|---|---|
| Default (`GOMAXPROCS=12`) | 5,000 | 50 | 699.43 | 68.9ms | 108.5ms | 142.6ms |
| `GOMAXPROCS=1` | 1,000 | 50 | 99.09 | 322.1ms | 1,157.8ms | 1,686.6ms |

(`GOMAXPROCS=1` uses fewer requests than the default run — each one scans
1.14M tracks single-threaded, so 5,000 of them would take several minutes.)

**~7.06x more throughput** from parallelizing the k-NN scan across cores —
consistent with the 4.75x measured on the old 81K-track/full-sort code, and
if anything a *better* multiplier now that each worker's chunk is large
enough to amortize goroutine overhead. Server memory: **~909MB RSS** in
both runs (unaffected by `GOMAXPROCS`, which controls scheduling, not
allocation).

**No same-scale before/after exists for this round of changes.** The
dataset swap, the binary-vector/dot-product/min-heap rewrite, and the
`/search` fixes below were all done as uncommitted working-tree edits, one
on top of the previous, with no commit or stash taken at the "new dataset,
old algorithm" boundary — so that specific intermediate state was never
captured anywhere and isn't recoverable via `git log`/`git stash`. The
numbers above are the *only* real measurement at 1.14M-track scale: the
result of the dataset swap and the performance rewrite together, not
isolated from each other. For reference, the previous measurement (old
81K-track dataset, old full-sort/`cosineSimilarity` code) was 293.68
req/sec at 1.30s p99 default, 61.82 req/sec at 2.70s p99 single-threaded —
the current numbers above are higher throughput *and* lower latency at
~14x the catalog size, which is a real result, just not an isolated
before/after for this specific change set. (Numbers are machine-specific;
re-run the commands above on your own hardware before quoting them
elsewhere.)

### Design choices from this round

- **Binary float32 vectors, split from JSON metadata**
  (`server/data/vectors.bin` + `server/data/features.json`): explained
  under "Architecture" above. Cuts the exported data's total size
  (481.6MB combined at this scale, as a single JSON with embedded
  vectors) to 296.8MB across the two files, and removes ~1.14M individual
  slice allocations at server startup in favor of one flat array.
- **Unit-normalize once, then dot product instead of cosine similarity**:
  the pipeline L2-normalizes a *copy* of the z-scored vectors right before
  export (clustering keeps using the original z-scored-only vectors, so
  its behavior/silhouette score is unaffected). Once every vector has unit
  length, cosine similarity between two of them is mathematically just
  their dot product — the Go server's `dotProduct` function has no
  norms, no `sqrt`, and no zero-vector guard (a zero vector's dot product
  is naturally 0).
- **Bounded top-k min-heap instead of a full sort**: `nearestNeighbors`
  used to do two full `sort.Slice` calls per request (each worker's whole
  chunk, then the merged results) even though only the top `k` (default
  10) survive. Replaced both with a `container/heap`-backed bounded
  min-heap — O(m log k) instead of O(m log m) per worker, which matters
  when m is ~100K tracks per goroutine.
- **`/similar`'s `k` is capped at 100**: `nearestNeighbors` allocates
  `make(scoredHeap, 0, k)` per worker goroutine, so an unbounded
  user-supplied `k` was a real memory-exhaustion vector, not just a
  correctness nitpick.
- **`/search` matches per artist, at a word boundary, against a
  precomputed lowercase index**: it used to do one case-insensitive
  substring check against the whole `Artists` string, so a query for
  "Drake" also matched "Nick Drake" (a real false positive — word-boundary
  matching narrows this to genuine whole-word matches, though it can't
  fully distinguish an artist literally named "Drake" from one whose name
  merely *contains* that whole word). At 1.14M tracks, a query with few
  early matches couldn't exit the scan loop early and was recomputing
  `ToLower`/`strings.Split` on every track for every request — measured
  at ~600ms for a rare query. Precomputing each track's lowercase name and
  artist tokens once at load time, plus a cheap substring pre-filter
  before the (comparatively expensive) regex confirms a word-boundary
  match, brought that under 40ms.

## Weekend build order

- [x] Data pipeline: CSV -> Postgres -> SQL cleaning -> normalized export
- [x] Go server: catalog load + concurrent k-NN `/similar` endpoint
- [x] Docker Compose: Postgres + pipeline + server
- [x] CI: GitHub Actions (Go build/vet, Python compile check)
- [x] `GET /search` endpoint for track lookup by name/artist
- [x] Next.js frontend: search -> pick a track -> ranked similarity results
- [x] Run the load test, capture req/sec + p99 numbers into this README
- [x] Basic tests: `dotProduct`/`nearestNeighbors` unit tests, pytest
      coverage for the SQL cleaning/normalization logic (real Postgres in CI)
- [x] Optional: add a `/genre-clusters` endpoint (k-means over the same
      vectors) for an extra "unsupervised ML" talking point
- [ ] Optional: swap the flat-file catalog for pgvector if you want a
      "vector database" line on the resume instead of hand-rolled search
- [x] Scale to a 1.2M-song dataset (real rap/hip-hop coverage, not just a
      handful of tracks) and re-benchmark at that size
- [x] Push to GitHub, write the final numbers into the resume bullet below

## Resume bullet

> Built a music similarity engine (Python, SQL, Go) processing 1.14M
> Spotify tracks: engineered and normalized 9-dimensional audio-feature
> vectors via a Postgres/SQL cleaning pipeline, then implemented a
> concurrent k-NN similarity search in Go over unit-normalized vectors
> (cosine similarity as a dot product) with a bounded top-k heap, handling
> **699.43 req/sec at 142.6ms p99** (7.06x the single-core throughput) on
> the full catalog, containerized with Docker and validated via GitHub
> Actions CI against a real Postgres service.
