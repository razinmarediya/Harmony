"""
Data pipeline for the Spotify similarity engine.

Flow:
  1. Load the raw Kaggle/GitHub CSV into Postgres (staging table).
  2. Clean it with SQL: dedupe, drop bad rows, keep the most popular
     version of near-duplicate tracks.
  3. Pull the cleaned table into pandas, engineer + normalize the audio
     feature vectors (optionally reduce dimensionality with PCA).
  4. Export track metadata + normalized vectors as a flat JSON file the
     Go server loads directly at startup (no ML runtime needed in Go).

Usage:
    export DATABASE_URL=postgresql://spotify:spotify@localhost:5432/spotify
    python clean_and_export.py --csv ../data/spotify-tracks.csv --out ../server/data/features.json
"""

import argparse
import json
import os
import sys

import numpy as np
import pandas as pd
from sqlalchemy import create_engine, text

FEATURE_COLUMNS = [
    "danceability", "energy", "loudness", "speechiness",
    "acousticness", "instrumentalness", "liveness", "valence", "tempo",
]

RAW_TABLE = "tracks_raw"
CLEAN_TABLE = "tracks"


def load_raw_csv_to_postgres(engine, csv_path: str) -> None:
    print(f"[1/4] Loading {csv_path} into Postgres staging table '{RAW_TABLE}'...")
    df = pd.read_csv(csv_path, keep_default_na=False, na_values=[""])
    df.to_sql(RAW_TABLE, engine, if_exists="replace", index=False)
    print(f"      -> {len(df):,} raw rows loaded")


def clean_with_sql(engine) -> None:
    """
    Dedupe and filter using SQL directly against the staging table.
    This is the 'SQL for data cleaning' step -- deliberately done in the
    database, not pandas, since it's the kind of set-based cleaning SQL
    is good at and interviewers will ask about.
    """
    print(f"[2/4] Cleaning '{RAW_TABLE}' -> '{CLEAN_TABLE}' with SQL...")
    with engine.begin() as conn:
        conn.execute(text(f"DROP TABLE IF EXISTS {CLEAN_TABLE}"))
        conn.execute(text(f"""
            CREATE TABLE {CLEAN_TABLE} AS
            SELECT DISTINCT ON (artists, track_name)
                track_id, artists, album_name, track_name, popularity,
                duration_ms, explicit, danceability, energy, key, loudness,
                mode, speechiness, acousticness, instrumentalness, liveness,
                valence, tempo, time_signature, track_genre
            FROM {RAW_TABLE}
            WHERE danceability + energy + acousticness > 0  -- drop zero-vector rows
            ORDER BY artists, track_name, popularity DESC
        """))
    with engine.connect() as conn:
        n = conn.execute(text(f"SELECT COUNT(*) FROM {CLEAN_TABLE}")).scalar()
    print(f"      -> {n:,} rows after dedup/filter")


def engineer_features(engine) -> pd.DataFrame:
    print("[3/4] Pulling clean table into pandas, normalizing feature vectors...")
    df = pd.read_sql(f"SELECT * FROM {CLEAN_TABLE}", engine)

    df["track_name"] = df["track_name"].fillna("Unknown Title")
    df["artists"] = df["artists"].fillna("Unknown Artist")
    df[FEATURE_COLUMNS] = df[FEATURE_COLUMNS].fillna(0.0)

    # z-score normalize so no single feature (e.g. loudness in dB) dominates
    # the distance calculation used by the Go server's k-NN search.
    means = df[FEATURE_COLUMNS].mean()
    stds = df[FEATURE_COLUMNS].std().replace(0, 1)
    normalized = (df[FEATURE_COLUMNS] - means) / stds

    df["vector"] = normalized.values.tolist()
    print(f"      -> normalized {len(FEATURE_COLUMNS)} features across {len(df):,} tracks")
    return df


def export_for_go(df: pd.DataFrame, out_path: str) -> None:
    print(f"[4/4] Exporting flat feature file for the Go server -> {out_path}")
    os.makedirs(os.path.dirname(out_path), exist_ok=True)
    records = [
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
        }
        for row in df.itertuples(index=False)
    ]
    with open(out_path, "w") as f:
        json.dump(records, f)
    print(f"      -> wrote {len(records):,} tracks ({os.path.getsize(out_path) / 1e6:.1f} MB)")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--csv", default="../data/spotify-tracks.csv")
    parser.add_argument("--out", default="../server/data/features.json")
    args = parser.parse_args()

    db_url = os.environ.get("DATABASE_URL")
    if not db_url:
        print("ERROR: set DATABASE_URL, e.g. postgresql://spotify:spotify@localhost:5432/spotify", file=sys.stderr)
        sys.exit(1)

    engine = create_engine(db_url)
    load_raw_csv_to_postgres(engine, args.csv)
    clean_with_sql(engine)
    df = engineer_features(engine)
    export_for_go(df, args.out)


if __name__ == "__main__":
    main()
