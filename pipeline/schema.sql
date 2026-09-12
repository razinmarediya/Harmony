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

-- Cleaning queries the pipeline runs against this table before exporting
-- feature vectors:
--   1. Drop exact duplicate (artists, track_name) pairs, keeping the most
--      popular version of each.
--   2. Drop tracks with a zero-vector of audio features (bad ingest rows).
--   3. Collapse near-duplicate remaster/live versions using track_genre +
--      track_name + artists as a fuzzy key (handled in Python; SQL narrows
--      the candidate set first).
