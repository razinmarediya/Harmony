# Harmony

[![CI](https://github.com/razinmarediya/Harmony/actions/workflows/ci.yml/badge.svg)](https://github.com/razinmarediya/Harmony/actions/workflows/ci.yml)
![Go](https://img.shields.io/badge/Go-1.22-00ADD8?logo=go&logoColor=white)
![Python](https://img.shields.io/badge/Python-3.11-3776AB?logo=python&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-16-4169E1?logo=postgresql&logoColor=white)
![Next.js](https://img.shields.io/badge/Next.js-16-000000?logo=nextdotjs&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-Compose-2496ED?logo=docker&logoColor=white)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

**A music similarity engine that recommends tracks by how they sound, not by
who else listened to them.**

Harmony takes 1.2M raw Spotify tracks, cleans them with a SQL pipeline, turns
each one into a 9-dimensional audio-feature vector, and serves exact
k-nearest-neighbor search over the full 1.14M-track catalog from a concurrent
Go service. A Next.js frontend puts a search box on top.

**Live:** [harmony-two-alpha.vercel.app](https://harmony-two-alpha.vercel.app) ·
API: [harmony-recommender.onrender.com](https://harmony-recommender.onrender.com)
(try [`/search?q=queen`](https://harmony-recommender.onrender.com/search?q=queen&limit=5)).
The API runs on Render's free plan, so the first request after 15 idle minutes
takes a minute or two while it wakes up and loads the catalog.

![Track page: a seed track and its nearest neighbors across 1.14M tracks](docs/screenshots/track.png)

## Highlights

| | |
|---|---|
| **Catalog** | 1,141,362 tracks after SQL cleaning, from 1,204,025 raw rows |
| **Vectors** | 9 audio features, z-scored, then L2-normalized to unit length |
| **Search** | Exact k-NN in Go: cosine similarity computed as a dot product, fanned out across goroutines, each with a bounded top-k min-heap |
| **Throughput** | **699 req/s at 142.6 ms p99** on the full catalog, **7×** the single-core throughput |
| **Text search** | Worst-case `/search` cut from ~600 ms to **under 40 ms** with precomputed lowercase indexes |
| **Storage** | Vectors stored as a flat float32 binary file, shrinking the exported data from **482 MB to 297 MB** |
| **Memory** | Columnar track store: ~210 MiB live heap for the full catalog (down from 513 MiB), so it runs in a 512 MB container |
| **Hardening** | Capped request parameters and bodies, per-client rate limiting, bounded scan concurrency, CORS allowlist, timeouts, graceful shutdown, checksummed data download |
| **Quality** | Go unit tests (race detector), pytest against a real Postgres, lint, typecheck and build in GitHub Actions |

## Architecture

```mermaid
flowchart LR
    CSV[(tracks_features.csv<br/>1.2M rows)] --> PY[pipeline/<br/>clean_and_export.py]
    PY -- load + SQL dedupe --> PG[(PostgreSQL)]
    PG --> PY
    PY -- z-score, k-means,<br/>unit-normalize --> OUT
    subgraph OUT [server/data]
        V[vectors.bin<br/>float32, N×9]
        F[features.json<br/>metadata]
        C[clusters.json]
        N[normalization.json]
    end
    OUT --> GO[Go API<br/>in-memory k-NN]
    GO -- JSON --> FE[Next.js frontend]
```

1. **Clean (SQL).** The raw CSV goes into a Postgres staging table. A single
   `SELECT DISTINCT ON (artists, track_name)` drops zero-vector rows and keeps
   one canonical version of each track (highest popularity, then most recent
   year).
2. **Engineer features (Python).** The 9 audio features (danceability, energy,
   loudness, speechiness, acousticness, instrumentalness, liveness, valence,
   tempo) are z-scored so that no single unit, such as dB or BPM, dominates.
   k-means (scikit-learn, k=15) groups the catalog for `/genre-clusters`.
3. **Export.** A unit-normalized copy of the vectors is written as one flat
   little-endian `float32` file with no header. Metadata goes to JSON.
4. **Serve (Go).** At startup the server loads everything into one contiguous
   `[]float32`. A query splits the catalog into one chunk per core. Each
   goroutine scores its chunk with a dot product and keeps only its best *k*
   in a min-heap. The per-worker heaps are then merged into the final top-k.

## API

| Method | Endpoint | Description |
|---|---|---|
| `GET` | `/similar?track_id=ID&k=10` | Nearest neighbors of a track (`k` ≤ 100) |
| `POST` | `/recommend` `{"track_ids": [...], "k": 10}` | Neighbors of the averaged vector of several tracks (≤ 200 ids, 16 KB body) |
| `GET` | `/mood?name=chill&k=25` | Tracks closest to a hand-tuned mood profile (`chill`, `energetic`, `focus`, `late-night`, `spring`, `summer`, `autumn`, `winter`) |
| `GET` | `/search?q=TEXT&limit=20` | Case-insensitive title match, word-boundary artist match (`q` ≤ 200 bytes, `limit` ≤ 100) |
| `GET` | `/track?track_id=ID` | A single track's metadata and audio stats |
| `GET` | `/genre-clusters[?track_id=ID]` | k-means cluster summaries, or the cluster a given track belongs to |
| `GET` | `/health` | Liveness probe |

```bash
curl "http://localhost:8080/search?q=bohemian%20rhapsody" | jq '.results[0]'
curl "http://localhost:8080/similar?track_id=1vKPXMa7aboVE5XlCjIDNV&k=5"
```

`/similar` responses include `search_ms` and an `X-Search-Time-Ms` header with
the server-side scan time.

## Getting started

### Prerequisites

- The dataset: download [Spotify 1.2M+ Songs](https://www.kaggle.com/datasets/rodolfofigueroa/spotify-12m-songs)
  from Kaggle and extract it to `data/spotify-12m-songs/tracks_features.csv`
- Docker with Compose, **or** Go 1.22+, Python 3.11+ and PostgreSQL 16
- Node.js 20+ for the frontend

### With Docker Compose

```bash
docker compose up -d postgres
docker compose run --rm pipeline   # CSV -> Postgres -> server/data/* (a few minutes)
docker compose up -d server        # http://localhost:8080
```

### Without Docker

```bash
# 1. Pipeline (needs a running Postgres)
cd pipeline
pip install -r requirements.txt
export DATABASE_URL=postgresql://spotify:spotify@localhost:5432/spotify
python clean_and_export.py         # defaults read data/ and write server/data/

# 2. API
cd ../server
go run .                           # :8080. Override paths with FEATURES_PATH, VECTORS_PATH, ...
```

### Frontend

```bash
cd frontend
npm install
cp .env.example .env.local         # NEXT_PUBLIC_API_BASE_URL=http://localhost:8080
npm run dev                        # http://localhost:3000
```

## Configuration

| Variable | Default | Used by |
|---|---|---|
| `PORT` | `8080` | server |
| `FEATURES_PATH` | `data/features.json` | server |
| `VECTORS_PATH` | `data/vectors.bin` | server |
| `CLUSTERS_PATH` | `data/clusters.json` | server (optional: `/genre-clusters` returns 503 without it) |
| `NORMALIZATION_PATH` | `data/normalization.json` | server (optional: `/mood` returns 503 without it) |
| `GOMAXPROCS` | number of cores | server: number of search workers |
| `ALLOWED_ORIGINS` | any | server: comma-separated origins allowed by CORS |
| `RATE_LIMIT_RPS` / `RATE_LIMIT_BURST` | `10` / `30` | server: per-client token bucket (`0` disables) |
| `CLIENT_IP_HEADER` | none (socket address) | server: header holding the real client IP behind a proxy |
| `MAX_CONCURRENT_SCANS` | `64` | server: full-catalog scans in flight before requests get 503 |
| `DATA_ARCHIVE_URL` / `_SHA256` / `_TOKEN` | none | server: download and verify the data at startup (see [docs/DEPLOY.md](docs/DEPLOY.md)) |
| `DATABASE_URL` | none | pipeline |
| `NEXT_PUBLIC_API_BASE_URL` | `http://localhost:8080` | frontend |

## Testing

```bash
cd server   && go test -race ./...
cd pipeline && DATABASE_URL=... pytest -v   # integration tests against a real Postgres
cd frontend && npm run lint && npx tsc --noEmit
```

CI runs all of the above on every push and pull request to `main`, plus a
`gofmt` check, a production `next build`, and builds of both Docker images.

## Performance

Measured on a 12-core machine against the full 1,141,362-track catalog. The
load generator lives in the repo (`server/cmd/loadtest`).

| Run | Requests | Concurrency | Req/s | p50 | p95 | p99 |
|---|---:|---:|---:|---:|---:|---:|
| Default (`GOMAXPROCS=12`) | 5,000 | 50 | **699.43** | 68.9 ms | 108.5 ms | **142.6 ms** |
| Single core (`GOMAXPROCS=1`) | 1,000 | 50 | 99.09 | 322.1 ms | 1,157.8 ms | 1,686.6 ms |

Parallelizing the scan gives **~7×** the throughput. Later re-runs on the same
machine landed between 725 and 890 req/s with p99 under 145 ms.

To reproduce:

```bash
cd server
RATE_LIMIT_RPS=0 go run . &                                   # or GOMAXPROCS=1 RATE_LIMIT_RPS=0 go run . &
go run ./cmd/loadtest -url "http://localhost:8080/similar?track_id=<ID>&k=10" -n 5000 -c 50

# Micro-benchmarks (synthetic 1.14M-track catalog by default; point at real data with:)
HARMONY_FEATURES=data/features.json HARMONY_VECTORS=data/vectors.bin \
  go test -run '^$' -bench . -benchtime 20x
```

`BenchmarkSearch` compares the original `/search` with the indexed one on a
query that forces a full scan. The original lowercased and split every track's
strings on every request. On the real catalog that takes about 600–700 ms, and
the indexed version takes about 30 ms.

## Design decisions

- **Exact search, in memory, instead of a database or an ANN index.** 1.14M × 9
  float32s is about 41 MB, which fits easily in RAM. A brute-force scan spread
  across cores answers a query in a few milliseconds with perfect recall, so an
  approximate index or a database round-trip per request would add complexity
  without a real payoff at this size.
- **Unit-normalize once, then use a dot product.** Once every vector has length
  1, cosine similarity reduces to a dot product. The hot loop has no square
  roots, no norms and no zero-vector checks.
- **A bounded top-k min-heap instead of sorting.** Each worker keeps only its
  best *k* candidates, which is O(m log k) rather than O(m log m) for roughly
  95K tracks per goroutine. Candidates that can't beat the heap's minimum are
  rejected before any other per-track work.
- **Separate binary vectors from JSON metadata.** The hot numeric data is a
  single flat array that needs no parsing and costs one allocation. The cold
  metadata is decoded once at startup. The exported data shrank from 482 MB
  (JSON with embedded vectors) to 297 MB.
- **Precomputed search index.** Lowercased names and artist tokens are built
  once at load time. A single substring check against each track's combined
  string rejects almost every track before the word-boundary regex runs.
- **A compact, columnar track store.** All track strings live in two shared
  arenas addressed by `uint32` offsets, numeric fields are narrowed to the
  smallest exact type, and id lookup is a binary search over a sorted index
  instead of a hash map. The live heap went from 513 MiB to about 210 MiB,
  and the JSON is streamed in rather than decoded all at once.
- **Serve first, load in the background.** The port is bound immediately.
  `/health` is liveness, and `/ready` turns 200 once the catalog is loaded.
  Until then the API returns `503` with `Retry-After`, which the frontend
  retries.
- **Bounded inputs.** `k`, `limit`, `q` length, the number of `track_ids` and
  the request body size are all capped. The HTTP server also sets read and
  write timeouts and a header size limit, so a single request can't force
  unbounded allocation or hold a connection open indefinitely. A per-client
  token bucket (with a bounded client table) and a cap on concurrent
  full-catalog scans keep one client from monopolizing the CPU.

## Deployment

The frontend runs on Vercel and the API on Render's free plan. The data is
never committed or baked into the image: the server downloads it from
private storage at startup and verifies its SHA-256 first. See
[docs/DEPLOY.md](docs/DEPLOY.md).

## Project structure

```
.
├── pipeline/            # Python + SQL: CSV -> Postgres -> cleaned, normalized exports
│   ├── clean_and_export.py
│   ├── schema.sql
│   └── test_clean_and_export.py
├── server/              # Go API: in-memory k-NN, search, moods, clusters
│   ├── main.go          # handlers and k-NN search
│   ├── catalog_store.go # compact columnar track storage
│   ├── server.go        # config, readiness, middleware chain
│   ├── middleware.go    # CORS, rate limiting, scan limits, headers
│   ├── datafetch.go     # verified data download at startup
│   ├── *_test.go        # unit tests + benchmarks
│   └── cmd/loadtest/    # dependency-free HTTP load generator
├── frontend/            # Next.js (App Router) + shadcn/ui
├── scripts/             # package-data.sh: builds the deploy data archive
├── docs/                # DEPLOY.md, screenshots
├── docker-compose.yml
├── render.yaml
└── .github/workflows/ci.yml
```

## License

The code is released under the [MIT License](LICENSE). The dataset is not
covered by it (see below).

## Dataset and license notes

Audio features come from
[rodolfofigueroa/spotify-12m-songs](https://www.kaggle.com/datasets/rodolfofigueroa/spotify-12m-songs)
(Kaggle), collected through the Spotify Web API. The dataset has no license
specified, so it is not redistributed here. Download it yourself to run the
pipeline. It also has no genre or popularity columns, so `dominant_genre` in
`/genre-clusters` reads `"Unknown"`, and deduplication falls back to release
year as the tie-breaker.

<p align="center"><img src="docs/screenshots/moods.png" alt="Moods page" width="720"></p>
