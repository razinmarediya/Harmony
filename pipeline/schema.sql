-- Schema for the Spotify tracks catalog.
-- Loaded by pipeline/clean_and_export.py, served by the Go recommendation API.

CREATE TABLE IF NOT EXISTS tracks (
    track_id          TEXT PRIMARY KEY,
    artists           TEXT NOT NULL,
    album_name        TEXT,
    track_name        TEXT NOT NULL,
    popularity        SMALLINT,
    duration_ms       INTEGER,
    explicit          BOOLEAN,
    danceability      REAL,
    energy            REAL,
    key               SMALLINT,
    loudness          REAL,
    mode              SMALLINT,
    speechiness       REAL,
    acousticness      REAL,
    instrumentalness  REAL,
    liveness          REAL,
    valence           REAL,
    tempo             REAL,
    time_signature    SMALLINT,
    track_genre       TEXT
);

CREATE INDEX IF NOT EXISTS idx_tracks_genre ON tracks (track_genre);
CREATE INDEX IF NOT EXISTS idx_tracks_artists ON tracks (artists);

-- The pipeline builds the cleaned table with CREATE TABLE ... AS SELECT
-- DISTINCT ON (artists, track_name) from the raw staging table (see
-- clean_with_sql in clean_and_export.py), which:
--   1. Drops rows whose audio features are all zero (bad ingest rows).
--   2. Keeps one row per (artists, track_name), preferring the highest
--      popularity, then the most recent release year.
-- This file documents the resulting columns for anyone querying it directly.
