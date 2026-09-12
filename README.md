# Spotify Track Similarity Engine

A recommendation engine over 114K Spotify tracks: a Python/SQL data pipeline
cleans and normalizes audio-feature vectors, and a concurrent Go service
serves k-nearest-neighbor similarity search over the full catalog.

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
 server/data/features.json  (track_id, name, artists, genre, vector[9])
        |
        v
 [server/main.go]  --HTTP-->  GET /similar?track_id=X&k=10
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

## Running without Docker (faster iteration)

```bash
# 1. Postgres (or point DATABASE_URL at any local Postgres)
docker run -d --name pg -e POSTGRES_USER=spotify -e POSTGRES_PASSWORD=spotify \
  -e POSTGRES_DB=spotify -p 5432:5432 postgres:16-alpine

# 2. Pipeline
cd pipeline
pip install -r requirements.txt
export DATABASE_URL=postgresql://spotify:spotify@localhost:5432/spotify
python clean_and_export.py --csv ../data/spotify-tracks.csv --out ../server/data/features.json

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

## Weekend build order

- [x] Data pipeline: CSV -> Postgres -> SQL cleaning -> normalized export
- [x] Go server: catalog load + concurrent k-NN `/similar` endpoint
- [x] Docker Compose: Postgres + pipeline + server
- [x] CI: GitHub Actions (Go build/vet, Python compile check)
- [ ] Run the load test, capture req/sec + p99 numbers into this README
- [ ] Optional: add a `/genre-clusters` endpoint (k-means over the same
      vectors) for an extra "unsupervised ML" talking point
- [ ] Optional: swap the flat-file catalog for pgvector if you want a
      "vector database" line on the resume instead of hand-rolled search
- [ ] Push to GitHub, write the final numbers into the resume bullet below

## Resume bullet (fill in the benchmark numbers)

> Built a music similarity engine (Python, SQL, Go) processing 114K
> Spotify tracks: engineered and normalized 9-dimensional audio-feature
> vectors via a Postgres/SQL cleaning pipeline, then implemented a
> concurrent k-NN similarity search in Go handling **_X_ req/sec at
> _Y_ ms p99**, containerized with Docker and validated via GitHub
> Actions CI.
