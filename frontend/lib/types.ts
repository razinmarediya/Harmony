export interface SearchResult {
  track_id: string;
  track_name: string;
  artists: string;
  genre: string;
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

export class ApiError extends Error {
  status: number;

  constructor(message: string, status: number) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}
