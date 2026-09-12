"""
Tests for the SQL cleaning and normalization logic in clean_and_export.py.

Requires a real Postgres reachable via DATABASE_URL (matches the pipeline's
own runtime requirement -- this is deliberately an integration test, not a
mock, since the logic under test IS the SQL). Uses throwaway table names
(monkeypatched over the module's RAW_TABLE/CLEAN_TABLE) so it never reads
or writes the real tracks/tracks_raw tables.
"""

import json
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
    # pandas' .std() defaults to sample std (ddof=1): for the two points
    # {0.2, 0.8}, mean=0.5, sample std=sqrt(((-0.3)^2+(0.3)^2)/(2-1))=0.3*sqrt(2),
    # so each point's z-score is +/-1/sqrt(2), not +/-1.
    expected = 1 / (2**0.5)
    assert vectors["c1"][danceability_idx] == pytest.approx(-expected)
    assert vectors["c2"][danceability_idx] == pytest.approx(expected)


def test_export_for_go_includes_raw_audio_features(tmp_path):
    df = pd.DataFrame([
        {"track_id": "d1", "track_name": "T", "artists": "A", "track_genre": "g",
         "vector": [0.1, 0.2], "tempo": 128.4, "energy": 0.664, "danceability": 0.781, "valence": 0.5},
    ])

    out_path = tmp_path / "features.json"
    cae.export_for_go(df, str(out_path))

    records = json.loads(out_path.read_text())
    assert records[0]["tempo_bpm"] == 128.4
    assert records[0]["energy"] == 66  # round(0.664 * 100)
    assert records[0]["danceability"] == 78  # round(0.781 * 100)
    assert records[0]["valence"] == 50
