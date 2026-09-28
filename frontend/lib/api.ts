import {
  ApiError,
  type MoodResponse,
  type RecommendResponse,
  type SearchResponse,
  type SearchResult,
  type SimilarResponse,
} from "./types";

const API_BASE_URL = process.env.NEXT_PUBLIC_API_BASE_URL ?? "http://localhost:8080";

// The Go server's 400/404 responses are plain text (http.Error), never
// JSON -- res.text() here, not res.json(), or a bad request throws a
// second, confusing parse error instead of surfacing the real message.
async function handle<T>(res: Response): Promise<T> {
  if (!res.ok) {
    const message = await res.text();
    throw new ApiError(message || res.statusText, res.status);
  }
  return res.json() as Promise<T>;
}

export function searchTracks(
  query: string,
  limit = 8,
  signal?: AbortSignal
): Promise<SearchResponse> {
  const params = new URLSearchParams({ q: query, limit: String(limit) });
  return fetch(`${API_BASE_URL}/search?${params.toString()}`, { signal }).then((r) =>
    handle<SearchResponse>(r)
  );
}

export function fetchSimilar(
  trackId: string,
  k = 10,
  signal?: AbortSignal
): Promise<SimilarResponse> {
  const params = new URLSearchParams({ track_id: trackId, k: String(k) });
  return fetch(`${API_BASE_URL}/similar?${params.toString()}`, { signal }).then((r) =>
    handle<SimilarResponse>(r)
  );
}

export function fetchTrack(trackId: string, signal?: AbortSignal): Promise<SearchResult> {
  const params = new URLSearchParams({ track_id: trackId });
  return fetch(`${API_BASE_URL}/track?${params.toString()}`, { signal }).then((r) => handle<SearchResult>(r));
}

export function fetchMood(name: string, k = 25, signal?: AbortSignal): Promise<MoodResponse> {
  const params = new URLSearchParams({ name, k: String(k) });
  return fetch(`${API_BASE_URL}/mood?${params.toString()}`, { signal }).then((r) => handle<MoodResponse>(r));
}

export function recommend(trackIds: string[], k = 10, signal?: AbortSignal): Promise<RecommendResponse> {
  return fetch(`${API_BASE_URL}/recommend`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ track_ids: trackIds, k }),
    signal,
  }).then((r) => handle<RecommendResponse>(r));
}
