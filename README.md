# Harmony

A music discovery web app that recommends songs by audio similarity —
tempo, energy, danceability, mood — instead of listening history or
popularity. A Python/SQL data pipeline cleans and normalizes 81K+ tracks'
audio features, a concurrent Go service serves k-nearest-neighbor
similarity search over the full catalog, and a Next.js frontend puts a
search box in front of it.

Built to demonstrate: SQL-based data cleaning, feature engineering,
concurrent systems programming (Go), containerization, CI, and load-tested
performance numbers — not a wrapper around an LLM API.

## Architecture

```
 spotify-tracks.csv
        |
        v
 [pipeline/clean_and_export.py]  --SQL-->  Postgres (dedupe, filter)
        |
        v  (z-score normalize audio features)
        |--> k-means (scikit-learn) over the normalized vectors
        |         |
        |         v
        |    server/data/clusters.json  (15 cluster summaries)
        v
 server/data/features.json  (track_id, name, artists, genre, vector[9], cluster_id)
        |
        v
 [server/main.go]  --HTTP-->  GET /similar?track_id=X&k=10
                    --HTTP-->  GET /genre-clusters[?track_id=X]
        |
        v  (fan out across goroutines, cosine similarity, merge top-k)
   JSON response + X-Search-Time-Ms header
```

**Why the vectors are exported to a flat file instead of the Go server
querying Postgres per request:** the whole catalog fits comfortably in
memory, and an in-memory scan parallelized across CPU cores is both
simpler and faster than round-tripping to the database on every search.
This is a real, defensible design choice to explain in an interview.

## Dataset

114,000 tracks, 114 genres, CC0-licensed, sourced from a public mirror of
the Spotify audio-features dataset (Spotify deprecated live API access to
these fields in Nov 2024, so this uses a pre-deprecation static snapshot —
the same one most Kaggle/ML tutorials on this dataset use).

Already downloaded to `data/spotify-tracks.csv`. To re-fetch it fresh:

```bash
curl -L -o data/spotify-tracks.csv \
  https://raw.githubusercontent.com/sai-chaitanya-reddy/spotify-tracks-dataset/main/spotify-tracks-dataset-detailed.csv
```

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

Real example from this run: "I'm Not In Love" (10cc, tagged genre
`blues`) landed in a cluster whose other members are "Glimpse of Us",
"drivers license", and "deja vu" — none of them blues, all of them
melancholic pop ballads. That's the whole pitch of this project working
as unsupervised evidence: **sonically similar, not genre-similar**.

Silhouette score on this run: **0.158** (5,000-point sample) — real,
messy, 81K-track audio data doesn't cluster as cleanly as a textbook
example, and that's worth saying plainly rather than only reporting the
flattering number. `/genre-clusters` returns `503` until the pipeline has
been run with the current code (it needs `cluster_id` in `features.json`
and a generated `clusters.json` — both are gitignored, generated files).

## Running without Docker (faster iteration)

```bash
# 1. Postgres (or point DATABASE_URL at any local Postgres)
docker run -d --name pg -e POSTGRES_USER=spotify -e POSTGRES_PASSWORD=spotify \
  -e POSTGRES_DB=spotify -p 5432:5432 postgres:16-alpine

# 2. Pipeline
cd pipeline
pip install -r requirements.txt
export DATABASE_URL=postgresql://spotify:spotify@localhost:5432/spotify
python clean_and_export.py --csv ../data/spotify-tracks.csv --out ../server/data/features.json --clusters-out ../server/data/clusters.json

# 3. Server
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
default to get a *before/after* number showing the concurrency actually
matters — that comparison is worth more in an interview than the raw
number alone.

**Real numbers from this machine** (5,000 requests, 50 concurrent, full
81,343-track catalog, 12 logical CPUs):

| Concurrency | Requests/sec | p95 | p99 |
|---|---|---|---|
| Default (`GOMAXPROCS=12`) | 293.68 | 0.76s | 1.30s |
| `GOMAXPROCS=1` | 61.82 | 2.16s | 2.70s |

**~4.75x more throughput** from parallelizing the k-NN scan across cores
instead of scanning single-threaded — the concurrency isn't cosmetic, it's
the whole reason this holds up under load. (Numbers are machine-specific;
re-run the commands above on your own hardware before quoting them
elsewhere.)

## Weekend build order

- [x] Data pipeline: CSV -> Postgres -> SQL cleaning -> normalized export
- [x] Go server: catalog load + concurrent k-NN `/similar` endpoint
- [x] Docker Compose: Postgres + pipeline + server
- [x] CI: GitHub Actions (Go build/vet, Python compile check)
- [x] `GET /search` endpoint for track lookup by name/artist
- [x] Next.js frontend: search -> pick a track -> ranked similarity results
- [x] Run the load test, capture req/sec + p99 numbers into this README
- [x] Basic tests: `cosineSimilarity`/`nearestNeighbors` unit tests, pytest
      coverage for the SQL cleaning/normalization logic (real Postgres in CI)
- [x] Optional: add a `/genre-clusters` endpoint (k-means over the same
      vectors) for an extra "unsupervised ML" talking point
- [ ] Optional: swap the flat-file catalog for pgvector if you want a
      "vector database" line on the resume instead of hand-rolled search
- [x] Push to GitHub, write the final numbers into the resume bullet below

## Resume bullet

> Built a music similarity engine (Python, SQL, Go) processing 114K
> Spotify tracks: engineered and normalized 9-dimensional audio-feature
> vectors via a Postgres/SQL cleaning pipeline, then implemented a
> concurrent k-NN similarity search in Go handling **293.68 req/sec at
> 1,304ms p99** (4.75x the single-core throughput), containerized with
> Docker and validated via GitHub Actions CI against a real Postgres
> service.
