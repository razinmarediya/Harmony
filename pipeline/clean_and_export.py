"""
Data pipeline for the Harmony similarity engine.

Flow:
  1. Load the raw CSV (1.2M rows) into a Postgres staging table.
  2. Clean it with SQL: drop zero-vector rows and dedupe on
     (artists, track_name), keeping one canonical version of each track.
  3. Pull the cleaned table into pandas and z-score normalize the 9 audio
     features into one numpy matrix.
  4. Cluster the z-scored vectors with k-means (scikit-learn).
  5. Export unit-normalized vectors as a flat little-endian float32 file,
     plus track metadata, normalization stats, and cluster summaries as
     JSON -- everything the Go server loads at startup.

Usage:
    export DATABASE_URL=postgresql://spotify:spotify@localhost:5432/spotify
    python clean_and_export.py --csv ../data/spotify-12m-songs/tracks_features.csv
"""

import argparse
import ast
import json
import os
import sys

import numpy as np
import pandas as pd
from sklearn.cluster import KMeans
from sklearn.metrics import silhouette_score
from sqlalchemy import create_engine, text

FEATURE_COLUMNS = [
    "danceability", "energy", "loudness", "speechiness",
    "acousticness", "instrumentalness", "liveness", "valence", "tempo",
]

RAW_TABLE = "tracks_raw"
CLEAN_TABLE = "tracks"


def parse_artists(raw):
    """
    Normalizes an `artists` cell to the ';'-joined convention the rest of
    the pipeline (and the Go server's /search) expects. Source CSVs vary:
    some already use "A;B", others (e.g. the 1.2M-song dataset) store a
    Python-list-repr string like "['A', 'B']". Malformed list strings fall
    back to the raw value rather than crashing a million-row run; an empty
    list becomes None so the existing fillna("Unknown Artist") catches it
    the same way a genuinely-missing cell would.
    """
    if not isinstance(raw, str):
        return raw
    s = raw.strip()
    if s.startswith("[") and s.endswith("]"):
        try:
            parsed = ast.literal_eval(s)
        except (ValueError, SyntaxError):
            return raw
        if isinstance(parsed, (list, tuple)):
            joined = ";".join(str(a) for a in parsed)
            return joined if joined else None
    return raw


def normalize_raw_columns(df: pd.DataFrame) -> pd.DataFrame:
    """
    Adapts source-CSV-specific column names/conventions to the schema
    clean_with_sql's fixed SELECT list expects, so the SQL step doesn't
    need to change per dataset. Safe to run on a CSV that already matches
    the expected schema -- rename() ignores missing keys, and each added
    column is only added if genuinely absent.
    """
    df = df.rename(columns={"id": "track_id", "name": "track_name", "album": "album_name"})
    if "artists" in df.columns:
        df["artists"] = df["artists"].apply(parse_artists)
    if "popularity" not in df.columns:
        df["popularity"] = 0
    if "track_genre" not in df.columns:
        df["track_genre"] = "Unknown"
    if "year" not in df.columns:
        df["year"] = 0
    return df


def load_raw_csv_to_postgres(engine, csv_path: str) -> None:
    print(f"[1/6] Loading {csv_path} into Postgres staging table '{RAW_TABLE}'...")
    df = pd.read_csv(csv_path, keep_default_na=False, na_values=[""])
    df = normalize_raw_columns(df)
    # chunksize+method="multi" batches INSERTs instead of one row at a time --
    # the difference between minutes and hours at ~1.2M rows.
    df.to_sql(RAW_TABLE, engine, if_exists="replace", index=False, chunksize=10_000, method="multi")
    print(f"      -> {len(df):,} raw rows loaded")


def clean_with_sql(engine) -> None:
    """
    Dedupe and filter using SQL directly against the staging table.
    This is the 'SQL for data cleaning' step -- deliberately done in the
    database, not pandas, since it's the kind of set-based cleaning SQL
    is good at and interviewers will ask about.
    """
    print(f"[2/6] Cleaning '{RAW_TABLE}' -> '{CLEAN_TABLE}' with SQL...")
    with engine.begin() as conn:
        conn.execute(text(f"DROP TABLE IF EXISTS {CLEAN_TABLE}"))
        conn.execute(text(f"""
            CREATE TABLE {CLEAN_TABLE} AS
            SELECT DISTINCT ON (artists, track_name)
                track_id, artists, album_name, track_name, popularity,
                duration_ms, explicit, danceability, energy, key, loudness,
                mode, speechiness, acousticness, instrumentalness, liveness,
                valence, tempo, time_signature, track_genre, year
            FROM {RAW_TABLE}
            WHERE danceability + energy + acousticness > 0  -- drop zero-vector rows
            -- year DESC tie-breaks datasets with no real popularity signal
            -- (falls back to a no-op tie when popularity is present and distinct)
            ORDER BY artists, track_name, popularity DESC, year DESC
        """))
    with engine.connect() as conn:
        n = conn.execute(text(f"SELECT COUNT(*) FROM {CLEAN_TABLE}")).scalar()
    print(f"      -> {n:,} rows after dedup/filter")


def engineer_features(engine) -> tuple[pd.DataFrame, np.ndarray, pd.Series, pd.Series]:
    print("[3/6] Pulling clean table into pandas, normalizing feature vectors...")
    df = pd.read_sql(f"SELECT * FROM {CLEAN_TABLE}", engine)

    df["track_name"] = df["track_name"].fillna("Unknown Title")
    df["artists"] = df["artists"].fillna("Unknown Artist")
    df[FEATURE_COLUMNS] = df[FEATURE_COLUMNS].fillna(0.0)

    # z-score normalize so no single feature (e.g. loudness in dB) dominates
    # the distance calculation used by the Go server's k-NN search. means/
    # stds are returned too (not just used locally) so they can be exported
    # for the Go server's /mood endpoint, which needs to convert a raw
    # target feature profile into this same normalized space at request
    # time rather than only ever normalizing rows that pass through here.
    means = df[FEATURE_COLUMNS].mean()
    stds = df[FEATURE_COLUMNS].std().replace(0, 1)
    # Kept as a single numpy matrix rather than a df["vector"] column of
    # 1.2M individual Python lists -- cheaper at this scale, and avoids
    # every downstream step re-materializing it via df["vector"].tolist().
    matrix = ((df[FEATURE_COLUMNS] - means) / stds).to_numpy()
    print(f"      -> normalized {len(FEATURE_COLUMNS)} features across {len(df):,} tracks")
    return df, matrix, means, stds


def cluster_tracks(df: pd.DataFrame, matrix: np.ndarray, k: int) -> pd.DataFrame:
    """K-means over the already-normalized vectors from engineer_features."""
    print(f"[4/6] Clustering into {k} groups with k-means over the normalized vectors...")
    km = KMeans(n_clusters=k, n_init=10, random_state=42)
    df = df.copy()
    df["cluster_id"] = km.fit_predict(matrix)

    sample_n = min(5000, len(matrix))
    score = silhouette_score(matrix, df["cluster_id"].values, sample_size=sample_n, random_state=42)
    print(f"      -> silhouette score ({sample_n}-point sample): {score:.3f}")
    return df


def unit_normalize(matrix: np.ndarray) -> np.ndarray:
    """
    L2-normalizes each row to unit length, as a copy -- callers that still
    need the original (e.g. clustering, which should keep running on the
    z-scored-only vectors so its behavior/silhouette score is unaffected)
    keep using their own matrix. Once every vector has unit length, cosine
    similarity between two of them is just their dot product, letting the
    Go server drop the sqrt(normA)*sqrt(normB) division from every
    pairwise comparison.
    """
    norms = np.linalg.norm(matrix, axis=1, keepdims=True)
    norms[norms == 0] = 1  # avoid divide-by-zero; a zero vector stays zero
    return matrix / norms


def export_vectors_binary(matrix: np.ndarray, out_path: str) -> None:
    print(f"[5/6] Exporting unit-normalized vectors (binary float32) -> {out_path}")
    os.makedirs(os.path.dirname(out_path), exist_ok=True)
    matrix.astype(np.float32).tofile(out_path)
    print(f"      -> wrote {len(matrix):,} vectors ({os.path.getsize(out_path) / 1e6:.1f} MB)")


def export_normalization(means: pd.Series, stds: pd.Series, out_path: str) -> None:
    """
    Writes the per-feature z-score means/stds so the Go server can convert
    a raw feature profile (a /mood target) into this catalog's normalized
    space the same way this pipeline does, without re-deriving statistics
    the pipeline already computed.
    """
    print(f"Exporting normalization stats -> {out_path}")
    os.makedirs(os.path.dirname(out_path), exist_ok=True)
    payload = {
        "features": list(FEATURE_COLUMNS),
        "means": [float(means[c]) for c in FEATURE_COLUMNS],
        "stds": [float(stds[c]) for c in FEATURE_COLUMNS],
    }
    with open(out_path, "w") as f:
        json.dump(payload, f)


def export_for_go(df: pd.DataFrame, out_path: str) -> None:
    print(f"[5/6] Exporting track metadata for the Go server -> {out_path}")
    os.makedirs(os.path.dirname(out_path), exist_ok=True)
    records = [
        {
            "track_id": row.track_id,
            "track_name": row.track_name,
            "artists": row.artists,
            "genre": row.track_genre,
            "tempo_bpm": round(row.tempo, 1),
            "energy": round(row.energy * 100),
            "danceability": round(row.danceability * 100),
            "valence": round(row.valence * 100),
            "cluster_id": int(row.cluster_id),
        }
        for row in df.itertuples(index=False)
    ]
    with open(out_path, "w") as f:
        json.dump(records, f)
    print(f"      -> wrote {len(records):,} tracks ({os.path.getsize(out_path) / 1e6:.1f} MB)")


def summarize_clusters(df: pd.DataFrame, k: int) -> dict:
    print(f"[6/6] Summarizing {k} clusters...")
    clusters = []
    for cluster_id, group in df.groupby("cluster_id"):
        # ["popularity", "year"]: falls back to "5 most recent" when
        # popularity is a constant placeholder (datasets without one).
        samples = group.nlargest(5, ["popularity", "year"])[["track_id", "track_name", "artists"]]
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


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--csv", default="../data/spotify-12m-songs/tracks_features.csv")
    parser.add_argument("--out", default="../server/data/features.json")
    parser.add_argument("--vectors-out", default="../server/data/vectors.bin")
    parser.add_argument("--normalization-out", default="../server/data/normalization.json")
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
    df, matrix, means, stds = engineer_features(engine)
    df = cluster_tracks(df, matrix, args.k_clusters)  # clusters on z-scored (not unit) vectors
    export_vectors_binary(unit_normalize(matrix), args.vectors_out)
    export_normalization(means, stds, args.normalization_out)
    export_for_go(df, args.out)
    clusters_summary = summarize_clusters(df, args.k_clusters)
    with open(args.clusters_out, "w") as f:
        json.dump(clusters_summary, f)
    print(f"      -> wrote {len(clusters_summary['clusters'])} cluster summaries -> {args.clusters_out}")


if __name__ == "__main__":
    main()
