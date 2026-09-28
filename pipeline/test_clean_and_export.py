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

import numpy as np
import pandas as pd
import pytest
from sqlalchemy import create_engine, text

import clean_and_export as cae

requires_db = pytest.mark.skipif(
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
    if "year" not in df.columns:
        df["year"] = 0  # clean_with_sql's SELECT list always includes it
    df.to_sql("test_tracks_raw", engine, if_exists="replace", index=False)


@requires_db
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


@requires_db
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


@requires_db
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

    df, matrix, means, stds = cae.engineer_features(engine)

    danceability_idx = cae.FEATURE_COLUMNS.index("danceability")
    vectors = {row.track_id: matrix[i] for i, row in enumerate(df.itertuples(index=False))}
    # pandas' .std() defaults to sample std (ddof=1): for the two points
    # {0.2, 0.8}, mean=0.5, sample std=sqrt(((-0.3)^2+(0.3)^2)/(2-1))=0.3*sqrt(2),
    # so each point's z-score is +/-1/sqrt(2), not +/-1.
    expected = 1 / (2**0.5)
    assert vectors["c1"][danceability_idx] == pytest.approx(-expected)
    assert vectors["c2"][danceability_idx] == pytest.approx(expected)
    assert means["danceability"] == pytest.approx(0.5)
    assert stds["danceability"] == pytest.approx(0.3 * (2**0.5))


def test_export_for_go_includes_raw_audio_features(tmp_path):
    df = pd.DataFrame([
        {"track_id": "d1", "track_name": "T", "artists": "A", "track_genre": "g",
         "tempo": 128.4, "energy": 0.664, "danceability": 0.781, "valence": 0.5,
         "cluster_id": 3},
    ])

    out_path = tmp_path / "features.json"
    cae.export_for_go(df, str(out_path))

    records = json.loads(out_path.read_text())
    assert "vector" not in records[0]  # moved to the binary export
    assert records[0]["tempo_bpm"] == 128.4
    assert records[0]["energy"] == 66  # round(0.664 * 100)
    assert records[0]["danceability"] == 78  # round(0.781 * 100)
    assert records[0]["valence"] == 50
    assert records[0]["cluster_id"] == 3


class TestUnitNormalize:
    def test_scales_rows_to_unit_length(self):
        matrix = np.array([[3.0, 4.0], [1.0, 0.0]])  # 3-4-5 triangle -> norm 5

        result = cae.unit_normalize(matrix)

        norms = np.linalg.norm(result, axis=1)
        assert norms == pytest.approx([1.0, 1.0])
        assert result[0] == pytest.approx([0.6, 0.8])

    def test_zero_vector_stays_zero_instead_of_dividing_by_zero(self):
        matrix = np.array([[0.0, 0.0]])

        result = cae.unit_normalize(matrix)

        assert result[0] == pytest.approx([0.0, 0.0])

    def test_unit_vectors_dot_product_equals_original_cosine_similarity(self):
        # The whole point of unit-normalizing: dot product of two unit
        # vectors equals their cosine similarity, so the Go server can
        # drop the sqrt(normA)*sqrt(normB) division entirely.
        a = np.array([1.0, 2.0, 3.0])
        b = np.array([4.0, -1.0, 2.0])
        cosine = np.dot(a, b) / (np.linalg.norm(a) * np.linalg.norm(b))

        unit = cae.unit_normalize(np.array([a, b]))
        dot_of_units = np.dot(unit[0], unit[1])

        assert dot_of_units == pytest.approx(cosine)


def test_export_vectors_binary_writes_contiguous_float32(tmp_path):
    matrix = np.array([[1.0, 2.0, 3.0], [4.0, 5.0, 6.0]])
    out_path = tmp_path / "vectors.bin"

    cae.export_vectors_binary(matrix, str(out_path))

    read_back = np.fromfile(out_path, dtype=np.float32).reshape(2, 3)
    assert read_back == pytest.approx(matrix)


def test_export_normalization_writes_means_and_stds_in_feature_order(tmp_path):
    means = pd.Series({c: i * 10.0 for i, c in enumerate(cae.FEATURE_COLUMNS)})
    stds = pd.Series({c: i + 1.0 for i, c in enumerate(cae.FEATURE_COLUMNS)})
    out_path = tmp_path / "normalization.json"

    cae.export_normalization(means, stds, str(out_path))

    payload = json.loads(out_path.read_text())
    assert payload["features"] == list(cae.FEATURE_COLUMNS)
    assert payload["means"] == [i * 10.0 for i in range(len(cae.FEATURE_COLUMNS))]
    assert payload["stds"] == [i + 1.0 for i in range(len(cae.FEATURE_COLUMNS))]


def test_cluster_tracks_groups_nearby_points():
    df = pd.DataFrame({"track_id": ["e1", "e2", "e3", "e4"]})
    matrix = np.array([[0.0, 0.0], [0.05, -0.05], [5.0, 5.0], [5.05, 4.95]])

    result = cae.cluster_tracks(df, matrix, k=2)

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
         "popularity": 80, "year": 2020, "tempo": 120.0, "energy": 0.6, "danceability": 0.5, "valence": 0.4, "cluster_id": 0},
        {"track_id": "f2", "track_name": "Song B", "artists": "Art B", "track_genre": "rock",
         "popularity": 60, "year": 2019, "tempo": 130.0, "energy": 0.8, "danceability": 0.7, "valence": 0.6, "cluster_id": 0},
        {"track_id": "f3", "track_name": "Song C", "artists": "Art C", "track_genre": "jazz",
         "popularity": 40, "year": 2018, "tempo": 90.0, "energy": 0.2, "danceability": 0.3, "valence": 0.5, "cluster_id": 0},
        {"track_id": "f4", "track_name": "Song D", "artists": "Art D", "track_genre": "blues",
         "popularity": 20, "year": 2017, "tempo": 100.0, "energy": 0.5, "danceability": 0.5, "valence": 0.5, "cluster_id": 1},
    ])

    result = cae.summarize_clusters(df, k=2)

    assert result["k"] == 2
    cluster0 = next(c for c in result["clusters"] if c["cluster_id"] == 0)
    assert cluster0["size"] == 3
    assert cluster0["dominant_genre"] == "rock"
    assert cluster0["avg_tempo_bpm"] == pytest.approx((120.0 + 130.0 + 90.0) / 3, abs=0.1)
    assert [t["track_id"] for t in cluster0["sample_tracks"]] == ["f1", "f2", "f3"]


def test_summarize_clusters_falls_back_to_year_when_popularity_is_constant():
    # Mirrors the 1.2M-song dataset: no real popularity signal (all 0),
    # so sample_tracks should fall back to most-recent-by-year.
    df = pd.DataFrame([
        {"track_id": "g1", "track_name": "Old", "artists": "A", "track_genre": "Unknown",
         "popularity": 0, "year": 2000, "tempo": 120.0, "energy": 0.5, "danceability": 0.5, "valence": 0.5, "cluster_id": 0},
        {"track_id": "g2", "track_name": "New", "artists": "B", "track_genre": "Unknown",
         "popularity": 0, "year": 2024, "tempo": 120.0, "energy": 0.5, "danceability": 0.5, "valence": 0.5, "cluster_id": 0},
    ])

    result = cae.summarize_clusters(df, k=1)

    sample_ids = [t["track_id"] for t in result["clusters"][0]["sample_tracks"]]
    assert sample_ids == ["g2", "g1"]  # most recent first, despite equal popularity


class TestParseArtists:
    def test_single_artist_list(self):
        assert cae.parse_artists("['Drake']") == "Drake"

    def test_multi_artist_list_joins_with_semicolon(self):
        assert cae.parse_artists("['Cardi B', 'Bad Bunny']") == "Cardi B;Bad Bunny"

    def test_already_semicolon_joined_passes_through_unchanged(self):
        assert cae.parse_artists("Cardi B;Bad Bunny") == "Cardi B;Bad Bunny"

    def test_empty_list_becomes_none(self):
        # so the existing fillna("Unknown Artist") catches it downstream
        assert cae.parse_artists("[]") is None

    def test_malformed_list_string_falls_back_to_raw_value(self):
        assert cae.parse_artists("[Unterminated") == "[Unterminated"

    def test_non_string_input_passes_through(self):
        assert cae.parse_artists(None) is None


class TestNormalizeRawColumns:
    def test_fills_missing_popularity_genre_year_and_renames(self):
        df = pd.DataFrame([
            {"id": "x1", "name": "Song", "album": "Alb", "artists": "['Solo Artist']"},
        ])

        result = cae.normalize_raw_columns(df)

        assert result.loc[0, "track_id"] == "x1"
        assert result.loc[0, "track_name"] == "Song"
        assert result.loc[0, "album_name"] == "Alb"
        assert result.loc[0, "artists"] == "Solo Artist"
        assert result.loc[0, "popularity"] == 0
        assert result.loc[0, "track_genre"] == "Unknown"
        assert result.loc[0, "year"] == 0

    def test_leaves_a_dataset_with_the_existing_schema_untouched(self):
        df = pd.DataFrame([
            {"track_id": "x1", "track_name": "Song", "album_name": "Alb",
             "artists": "A;B", "popularity": 50, "track_genre": "rock"},
        ])

        result = cae.normalize_raw_columns(df)

        assert result.loc[0, "artists"] == "A;B"  # already ';'-joined, untouched
        assert result.loc[0, "popularity"] == 50  # not overwritten
        assert result.loc[0, "track_genre"] == "rock"  # not overwritten
        assert result.loc[0, "year"] == 0  # added since this schema lacks it
