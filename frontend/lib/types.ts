export interface SearchResult {
  track_id: string;
  track_name: string;
  artists: string;
  genre: string;
  tempo_bpm: number;
  energy: number;
  danceability: number;
  valence: number;
}

export interface SearchResponse {
  query: string;
  results: SearchResult[];
  count: number;
}

export interface Match {
  track_id: string;
  track_name: string;
  artists: string;
  genre: string;
  score: number;
  tempo_bpm: number;
  energy: number;
  danceability: number;
  valence: number;
}

export interface SimilarResponse {
  track_id: string;
  seed_track: string;
  results: Match[];
  search_ms: number;
  catalog_size: number;
}

export interface MoodResponse {
  name: string;
  results: Match[];
}

export interface RecommendResponse {
  track_ids: string[];
  results: Match[];
}

// The persisted shape in My Library -- everything a row needs to render
// without refetching. No `genre`: the current catalog has no genre data
// (every track reads "Unknown"), so it's not worth persisting.
export interface LibraryTrack {
  track_id: string;
  track_name: string;
  artists: string;
  tempo_bpm: number;
  energy: number;
  danceability: number;
  valence: number;
}

export interface Playlist {
  name: string;
  tracks: LibraryTrack[];
}

export class ApiError extends Error {
  status: number;

  constructor(message: string, status: number) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}
