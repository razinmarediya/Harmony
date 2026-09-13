# Phase 4: Basic Tests + Real Load Test Numbers Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close out the remaining Phase 4 roadmap items — direct unit tests for the core similarity math (`cosineSimilarity`/`nearestNeighbors`), a real test for the pipeline's SQL cleaning logic, and real load-test numbers replacing the placeholder `_X_ req/sec at _Y_ ms p99` in the README's resume bullet. CORS (also originally scoped to Phase 4) already shipped in Phase 3.

**Architecture:** Go tests are pure unit tests added to `server/main_test.go` using a fixture catalog with real (small, hand-built) vectors so similarity ranking is deterministic and assertable. The Python test is a real integration test against Postgres — it uses `monkeypatch` to point the pipeline's `RAW_TABLE`/`CLEAN_TABLE` constants at throwaway table names so it never touches the real `tracks`/`tracks_raw` data, and it's wired into CI via a `postgres:16-alpine` service container (GitHub Actions' native pattern for this, no Docker Compose needed inside CI). The load test runs `hey` against the already-running real Go server for two conditions (default `GOMAXPROCS` vs `GOMAXPROCS=1`) to produce the before/after concurrency story the README already promises.

**Tech Stack:** Go `testing` package (no new deps), `pytest` (new, dev-only dependency for the pipeline), `hey` (https://github.com/rakyll/hey, load-test CLI, not a project dependency).

**Spec:** No separate spec file — scope is "Phase 4" from the roadmap agreed earlier in conversation ("Make the numbers and story real": load test numbers, basic tests for cosineSimilarity/nearestNeighbors and the cleaning SQL).

## Global Constraints

- The Python DB test must NEVER read from or write to the real `tracks`/`tracks_raw` tables — use `monkeypatch.setattr` on the module's `RAW_TABLE`/`CLEAN_TABLE` constants to redirect to throwaway table names, and drop those tables in a fixture teardown.
- `pytest` is a dev-only dependency — add it via a new `pipeline/requirements-dev.txt` (`-r requirements.txt` plus `pytest`), not the production `requirements.txt`/Dockerfile.
- Go vectors used in new fixture data are small (2-dimensional) for deterministic, hand-checkable cosine similarity — real vectors are 9-dimensional but the math is dimension-agnostic, so this doesn't reduce test validity.
- Load test numbers go into the README exactly as measured on this machine (12 logical CPUs in the WSL environment this was run in) — state the environment briefly so the numbers aren't presented as universal hardware-independent facts.

---

## File Structure

- Modify: `server/main_test.go` — add `cosineSimilarity` unit tests and `nearestNeighbors` ranking tests; extend `fixtureCatalog` with real 2D vectors.
- Create: `pipeline/test_clean_and_export.py` — pytest tests for `clean_with_sql` (dedup + zero-vector filter), `engineer_features` (z-score normalization math), and `export_for_go` (record shape, pure function).
- Create: `pipeline/requirements-dev.txt` — test-only deps.
- Modify: `.github/workflows/ci.yml` — add a `postgres` service to the `python` job, set `DATABASE_URL`, install `requirements-dev.txt`, run `pytest`.
- Modify: `README.md` — fill in the real load-test numbers, check off the remaining Phase 4 boxes.

---

### Task 1: `cosineSimilarity` unit tests

**Files:**
- Modify: `server/main_test.go`

**Interfaces:**
- Consumes: `cosineSimilarity(a, b []float64) float64` (`server/main.go:88-99`, already exists, unchanged).
- Produces: nothing new for later tasks — these are leaf tests.

- [ ] **Step 1: Write the failing tests**

Add to `server/main_test.go`:

```go
func TestCosineSimilarity_IdenticalVectorsScoreOne(t *testing.T) {
	got := cosineSimilarity([]float64{1, 0}, []float64{1, 0})
	if math.Abs(got-1.0) > 1e-9 {
		t.Fatalf("expected 1.0, got %v", got)
	}
}

func TestCosineSimilarity_OrthogonalVectorsScoreZero(t *testing.T) {
	got := cosineSimilarity([]float64{1, 0}, []float64{0, 1})
	if math.Abs(got) > 1e-9 {
		t.Fatalf("expected 0.0, got %v", got)
	}
}

func TestCosineSimilarity_OppositeVectorsScoreNegativeOne(t *testing.T) {
	got := cosineSimilarity([]float64{1, 0}, []float64{-1, 0})
	if math.Abs(got-(-1.0)) > 1e-9 {
		t.Fatalf("expected -1.0, got %v", got)
	}
}

func TestCosineSimilarity_ZeroVectorScoresZero(t *testing.T) {
	got := cosineSimilarity([]float64{0, 0}, []float64{1, 0})
	if got != 0 {
		t.Fatalf("expected 0.0, got %v", got)
	}
}
```

Add `"math"` to `server/main_test.go`'s imports.

- [ ] **Step 2: Run tests to verify they fail**

Run: `wsl.exe -e bash -lc 'cd /mnt/c/spotify-recommender/server && go test ./... -run TestCosineSimilarity -v'`
Expected: FAIL — compile error (`math` unused until these tests exist is fine, but the functions don't exist yet as test names, so this really just confirms they run/fail if logic were wrong; since `cosineSimilarity` already exists and is correct, this step should actually PASS immediately). Run it anyway to confirm the harness executes them.

- [ ] **Step 3: Run tests to verify they pass**

Run: `wsl.exe -e bash -lc 'cd /mnt/c/spotify-recommender/server && go test ./... -run TestCosineSimilarity -v'`
Expected: PASS for all 4.

- [ ] **Step 4: Commit**

```bash
cd "C:/spotify-recommender"
git add server/main_test.go
git commit -m "Add direct unit tests for cosineSimilarity"
```

---

### Task 2: `nearestNeighbors` ranking tests

**Files:**
- Modify: `server/main_test.go`

**Interfaces:**
- Consumes: `(*Catalog).nearestNeighbors(targetIdx, k int) []Match` (`server/main.go:105-177`), `fixtureCatalog()` (Task 1's file, existing function).
- Produces: an updated `fixtureCatalog()` with non-nil `Vector` fields — later tests in this file that call `fixtureCatalog()` still pass since none of them assert on `Vector`/`Score` values.

- [ ] **Step 1: Give the fixture real vectors**

Modify `fixtureCatalog()` in `server/main_test.go` so each track has a small, deterministic 2D vector:

```go
tracks := []Track{
	{TrackID: "1", TrackName: "Bohemian Rhapsody", Artists: "Queen", Genre: "rock", TempoBPM: 144.0, Energy: 55, Danceability: 40, Valence: 30, Vector: []float64{1, 0}},
	{TrackID: "2", TrackName: "Yesterday", Artists: "The Beatles", Genre: "pop", TempoBPM: 96.5, Energy: 20, Danceability: 45, Valence: 25, Vector: []float64{1, 0}},
	{TrackID: "3", TrackName: "Radio Ga Ga", Artists: "Queen", Genre: "rock", TempoBPM: 138.0, Energy: 60, Danceability: 50, Valence: 45, Vector: []float64{0, 1}},
	{TrackID: "4", TrackName: "Someone Like You", Artists: "Adele", Genre: "pop", TempoBPM: 67.0, Energy: 15, Danceability: 30, Valence: 10, Vector: []float64{-1, 0}},
}
```

Track "1" is the query seed used below. Track "2" points the same direction (score 1.0), "3" is orthogonal (score 0.0), "4" points opposite (score -1.0) — a fully deterministic ranking.

- [ ] **Step 2: Write the failing tests**

```go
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
```

Add `"math"` to imports if not already added by Task 1.

- [ ] **Step 3: Run tests to verify they fail**

Run: `wsl.exe -e bash -lc 'cd /mnt/c/spotify-recommender/server && go test ./... -run TestNearestNeighbors -v'`
Expected: FAIL before the fixture change (all tracks had nil vectors, scores were all 0, order was arbitrary) — confirms the test actually exercises real ranking logic, not a tautology.

- [ ] **Step 4: Run tests to verify they pass**

Run: `wsl.exe -e bash -lc 'cd /mnt/c/spotify-recommender/server && go test ./... -v'`
Expected: PASS for every test in the file (this phase's new tests plus every test from Phases 2-3), confirming the fixture change didn't break `TestSearch_*`/`TestSearchHandler_*`/`TestSimilarHandler_IncludesRawAudioFeatures`.

- [ ] **Step 5: Commit**

```bash
cd "C:/spotify-recommender"
git add server/main_test.go
git commit -m "Add nearestNeighbors ranking tests with a deterministic vector fixture"
```

---

### Task 3: Pipeline SQL-cleaning test

**Files:**
- Create: `pipeline/test_clean_and_export.py`
- Create: `pipeline/requirements-dev.txt`

**Interfaces:**
- Consumes: `clean_with_sql(engine)`, `engineer_features(engine)`, `export_for_go(df, out_path)`, module constants `RAW_TABLE`/`CLEAN_TABLE`, `FEATURE_COLUMNS` (all in `pipeline/clean_and_export.py`, unchanged).
- Produces: nothing consumed by later tasks.

- [ ] **Step 1: Add the dev requirements file**

Create `pipeline/requirements-dev.txt`:

```
-r requirements.txt
pytest>=8.0
```

- [ ] **Step 2: Write the failing tests**

Create `pipeline/test_clean_and_export.py`:

```python
"""
Tests for the SQL cleaning and normalization logic in clean_and_export.py.

Requires a real Postgres reachable via DATABASE_URL (matches the pipeline's
own runtime requirement -- this is deliberately an integration test, not a
mock, since the logic under test IS the SQL). Uses throwaway table names
(monkeypatched over the module's RAW_TABLE/CLEAN_TABLE) so it never reads
or writes the real tracks/tracks_raw tables.
"""

import os

import pandas as pd
import pytest
from sqlalchemy import create_engine, text

import clean_and_export as cae

pytestmark = pytest.mark.skipif(
    "DATABASE_URL" not in os.environ,
    reason="requires a live Postgres via DATABASE_URL",
)


@pytest.fixture
def engine(monkeypatch):
    monkeypatch.setattr(cae, "RAW_TABLE", "test_tracks_raw")
    monkeypatch.setattr(cae, "CLEAN_TABLE", "test_tracks_clean")
    eng = create_engine(os.environ["DATABASE_URL"])
    yield eng
    with eng.begin() as conn:
        conn.execute(text("DROP TABLE IF EXISTS test_tracks_raw"))
        conn.execute(text("DROP TABLE IF EXISTS test_tracks_clean"))


def _load_raw(engine, rows):
    df = pd.DataFrame(rows)
    df.to_sql("test_tracks_raw", engine, if_exists="replace", index=False)


def test_clean_with_sql_keeps_most_popular_duplicate(engine):
    _load_raw(engine, [
        {"track_id": "a1", "artists": "Queen", "album_name": "A Night at the Opera",
         "track_name": "Bohemian Rhapsody", "popularity": 50, "duration_ms": 300000,
         "explicit": False, "danceability": 0.4, "energy": 0.5, "key": 0, "loudness": -6.0,
         "mode": 1, "speechiness": 0.05, "acousticness": 0.3, "instrumentalness": 0.0,
         "liveness": 0.1, "valence": 0.3, "tempo": 144.0, "time_signature": 4, "track_genre": "rock"},
        {"track_id": "a2", "artists": "Queen", "album_name": "Greatest Hits",
         "track_name": "Bohemian Rhapsody", "popularity": 90, "duration_ms": 300000,
         "explicit": False, "danceability": 0.4, "energy": 0.5, "key": 0, "loudness": -6.0,
         "mode": 1, "speechiness": 0.05, "acousticness": 0.3, "instrumentalness": 0.0,
         "liveness": 0.1, "valence": 0.3, "tempo": 144.0, "time_signature": 4, "track_genre": "rock"},
    ])

    cae.clean_with_sql(engine)

    result = pd.read_sql("SELECT track_id, popularity FROM test_tracks_clean", engine)
    assert len(result) == 1
    assert result.iloc[0]["track_id"] == "a2"  # the more popular duplicate


def test_clean_with_sql_drops_zero_vector_rows(engine):
    _load_raw(engine, [
        {"track_id": "b1", "artists": "Nobody", "album_name": "Silence",
         "track_name": "Empty Row", "popularity": 10, "duration_ms": 1000,
         "explicit": False, "danceability": 0.0, "energy": 0.0, "key": 0, "loudness": -60.0,
         "mode": 0, "speechiness": 0.0, "acousticness": 0.0, "instrumentalness": 0.0,
         "liveness": 0.0, "valence": 0.0, "tempo": 0.0, "time_signature": 4, "track_genre": "silence"},
        {"track_id": "b2", "artists": "Somebody", "album_name": "Sound",
         "track_name": "Real Row", "popularity": 10, "duration_ms": 200000,
         "explicit": False, "danceability": 0.5, "energy": 0.5, "key": 0, "loudness": -6.0,
         "mode": 1, "speechiness": 0.05, "acousticness": 0.3, "instrumentalness": 0.0,
         "liveness": 0.1, "valence": 0.3, "tempo": 120.0, "time_signature": 4, "track_genre": "pop"},
    ])

    cae.clean_with_sql(engine)

    result = pd.read_sql("SELECT track_id FROM test_tracks_clean", engine)
    assert list(result["track_id"]) == ["b2"]


def test_engineer_features_z_score_normalizes(engine):
    _load_raw(engine, [
        {"track_id": "c1", "artists": "X", "album_name": "X", "track_name": "Low",
         "popularity": 10, "duration_ms": 200000, "explicit": False,
         "danceability": 0.2, "energy": 0.5, "key": 0, "loudness": -6.0, "mode": 1,
         "speechiness": 0.05, "acousticness": 0.3, "instrumentalness": 0.0,
         "liveness": 0.1, "valence": 0.3, "tempo": 100.0, "time_signature": 4, "track_genre": "pop"},
        {"track_id": "c2", "artists": "Y", "album_name": "Y", "track_name": "High",
         "popularity": 10, "duration_ms": 200000, "explicit": False,
         "danceability": 0.8, "energy": 0.5, "key": 0, "loudness": -6.0, "mode": 1,
         "speechiness": 0.05, "acousticness": 0.3, "instrumentalness": 0.0,
         "liveness": 0.1, "valence": 0.3, "tempo": 100.0, "time_signature": 4, "track_genre": "pop"},
    ])
    cae.clean_with_sql(engine)

    df = cae.engineer_features(engine)

    danceability_idx = cae.FEATURE_COLUMNS.index("danceability")
    vectors = {row.track_id: row.vector for row in df.itertuples(index=False)}
    # Two equally-weighted points around the mean z-score to +1/-1 exactly.
    assert vectors["c1"][danceability_idx] == pytest.approx(-1.0)
    assert vectors["c2"][danceability_idx] == pytest.approx(1.0)


def test_export_for_go_includes_raw_audio_features(tmp_path):
    df = pd.DataFrame([
        {"track_id": "d1", "track_name": "T", "artists": "A", "track_genre": "g",
         "vector": [0.1, 0.2], "tempo": 128.4, "energy": 0.664, "danceability": 0.781, "valence": 0.5},
    ])

    out_path = tmp_path / "features.json"
    cae.export_for_go(df, str(out_path))

    import json
    records = json.loads(out_path.read_text())
    assert records[0]["tempo_bpm"] == 128.4
    assert records[0]["energy"] == 66  # round(0.664 * 100)
    assert records[0]["danceability"] == 78  # round(0.781 * 100)
    assert records[0]["valence"] == 50
```

- [ ] **Step 3: Run tests to verify they fail**

Run:
```bash
wsl.exe -e bash -lc 'cd /mnt/c/spotify-recommender/pipeline && DATABASE_URL=postgresql://spotify:spotify@localhost:5432/spotify python3 -m pytest test_clean_and_export.py -v'
```
Expected: FAIL — the file didn't exist before this step, so this confirms pytest picks it up and the fixtures/imports resolve (a collection error counts as "fails" here since the goal is proving the harness runs these against real Postgres).

- [ ] **Step 4: Run tests to verify they pass**

Run the same command as Step 3.
Expected: PASS for all 4 tests, and confirm afterward that `test_tracks_raw`/`test_tracks_clean` no longer exist (fixture teardown ran) and that the real `tracks`/`tracks_raw` tables are untouched:
```bash
wsl.exe -e bash -lc 'PGPASSWORD=spotify psql -h localhost -U spotify -d spotify -c "\dt"'
```
Expected: only `tracks` and `tracks_raw` listed (the real ones), no `test_*` tables.

- [ ] **Step 5: Commit**

```bash
cd "C:/spotify-recommender"
git add pipeline/test_clean_and_export.py pipeline/requirements-dev.txt
git commit -m "Add pytest coverage for the pipeline's SQL cleaning and normalization"
```

---

### Task 4: Wire the Python test into CI

**Files:**
- Modify: `.github/workflows/ci.yml`

**Interfaces:**
- Consumes: `pipeline/requirements-dev.txt` (Task 3), `pipeline/test_clean_and_export.py` (Task 3).
- Produces: nothing consumed by later tasks.

- [ ] **Step 1: Add a Postgres service and pytest step to the `python` job**

Replace the `python` job in `.github/workflows/ci.yml`:

```yaml
  python:
    runs-on: ubuntu-latest
    defaults:
      run:
        working-directory: pipeline
    services:
      postgres:
        image: postgres:16-alpine
        env:
          POSTGRES_USER: spotify
          POSTGRES_PASSWORD: spotify
          POSTGRES_DB: spotify
        ports:
          - 5432:5432
        options: >-
          --health-cmd "pg_isready -U spotify"
          --health-interval 5s
          --health-timeout 5s
          --health-retries 5
    env:
      DATABASE_URL: postgresql://spotify:spotify@localhost:5432/spotify
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-python@v5
        with:
          python-version: '3.11'
      - run: python -m py_compile clean_and_export.py
      - run: pip install -r requirements-dev.txt
      - run: pytest test_clean_and_export.py -v
```

- [ ] **Step 2: Commit**

```bash
cd "C:/spotify-recommender"
git add .github/workflows/ci.yml
git commit -m "Run pipeline pytest suite in CI against a real Postgres service"
```

---

### Task 5: Real load-test numbers

**Files:**
- Modify: `README.md`

**Interfaces:**
- Consumes: the already-running Go server on `localhost:8080` (built from current `main.go` in this session) and `hey` (already installed via `go install github.com/rakyll/hey@latest` in this session's WSL environment).
- Produces: nothing consumed by later tasks — this is the last task in the plan.

- [ ] **Step 1: Run the load test at default concurrency**

```bash
wsl.exe -e bash -lc '~/go/bin/hey -n 5000 -c 50 "http://localhost:8080/similar?track_id=5HQEmiV2lKnSO6qa2fsR7x&k=10"'
```

Record `Requests/sec` and the `95%%`/`99%%` line from the latency distribution section of the output.

- [ ] **Step 2: Restart the server pinned to a single core, rerun the same load test**

```bash
wsl.exe -e bash -lc 'kill $(cat /tmp/recommender-live.pid 2>/dev/null) 2>/dev/null; pkill -f /tmp/recommender-live 2>/dev/null; true'
wsl.exe -e bash -lc 'cd /mnt/c/spotify-recommender/server && GOMAXPROCS=1 nohup /tmp/recommender-live > /tmp/recommender-gomax1.log 2>&1 & disown'
wsl.exe -e bash -lc 'sleep 1; ~/go/bin/hey -n 5000 -c 50 "http://localhost:8080/similar?track_id=5HQEmiV2lKnSO6qa2fsR7x&k=10"'
```

Record the same two numbers for this run.

- [ ] **Step 3: Restart the server back at default concurrency** (leave it in the same state it was in before this task, for continued manual testing)

```bash
wsl.exe -e bash -lc 'pkill -f /tmp/recommender-live 2>/dev/null; true'
wsl.exe -e bash -lc 'cd /mnt/c/spotify-recommender/server && nohup /tmp/recommender-live > /tmp/recommender-live.log 2>&1 & disown'
wsl.exe -e bash -lc 'sleep 1; curl -s http://localhost:8080/health'
```
Expected: `ok`.

- [ ] **Step 4: Write both numbers into the README**

In `README.md`, replace the "Load testing" section's lead-in and the "Resume bullet" section's placeholder with the real captured numbers, explicitly noting the concurrency comparison and the machine's core count (12 logical CPUs, this session's WSL environment) so the numbers carry honest context. Also update the "Weekend build order" checklist to check off the load-test line and the two new test lines.

- [ ] **Step 5: Commit and push**

```bash
cd "C:/spotify-recommender"
git add README.md
git commit -m "Record real load-test numbers and close out Phase 4 checklist"
git push
```

---

## Self-Review

**1. Spec coverage:** All three remaining Phase 4 items are covered: Go unit tests (Tasks 1-2), Python SQL-cleaning test (Task 3, plus Task 4 to make it real in CI rather than dead code), real load-test numbers (Task 5). CORS was already shipped in Phase 3 and isn't repeated here.

**2. Placeholder scan:** No TBD/TODO markers. Task 5's exact numbers aren't known until the command runs — that's a measurement, not a placeholder, and Step 4 requires writing in whatever was actually captured in Steps 1-2, not leaving a `_X_` in the README (which is precisely the thing this task removes).

**3. Type consistency:** `fixtureCatalog()`'s shape (fields, JSON tags) is unchanged from Phase 3 — only the `Vector` field values change, which no earlier test asserts on. `cae.RAW_TABLE`/`cae.CLEAN_TABLE` monkeypatching in Task 3 matches the exact names already defined in `pipeline/clean_and_export.py:32-33`.
