import {
  ApiError,
  type MoodResponse,
  type RecommendResponse,
  type SearchResponse,
  type SearchResult,
  type SimilarResponse,
} from "./types";

const API_BASE_URL = process.env.NEXT_PUBLIC_API_BASE_URL ?? "http://localhost:8080";

// The Go server's error responses are plain text (http.Error), never
// JSON -- res.text() here, not res.json(), or a bad request throws a
// second, confusing parse error instead of surfacing the real message.
async function handle<T>(res: Response): Promise<T> {
  if (!res.ok) {
    if (res.status === 429) {
      throw new ApiError("Too many requests. Give it a few seconds and try again.", res.status);
    }
    if (res.status === 503) {
      throw new ApiError("The server is starting up. Please try again in a minute.", res.status);
    }
    const message = await res.text();
    throw new ApiError(message || res.statusText, res.status);
  }
  return res.json() as Promise<T>;
}

// The API answers 503 + Retry-After while it boots (the free host sleeps
// when idle, and loading 1.1M tracks takes a while). Retry those quietly
// for up to ~2 minutes so a cold start reads as a slow first load rather
// than an error. Any other status is returned to the caller immediately.
const MAX_WARMUP_WAIT_MS = 120_000;

async function fetchWithWarmup(input: string, init: RequestInit = {}): Promise<Response> {
  const deadline = Date.now() + MAX_WARMUP_WAIT_MS;
  for (;;) {
    const res = await fetch(input, init);
    if (res.status !== 503 || Date.now() >= deadline) return res;
    const retryAfter = Number(res.headers.get("Retry-After")) || 5;
    const delay = Math.min(Math.max(retryAfter, 1), 15) * 1000;
    await new Promise<void>((resolve, reject) => {
      const timer = setTimeout(resolve, delay);
      init.signal?.addEventListener(
        "abort",
        () => {
          clearTimeout(timer);
          reject(init.signal?.reason ?? new DOMException("Aborted", "AbortError"));
        },
        { once: true }
      );
    });
  }
}

export function searchTracks(
  query: string,
  limit = 8,
  signal?: AbortSignal
): Promise<SearchResponse> {
  const params = new URLSearchParams({ q: query, limit: String(limit) });
  return fetchWithWarmup(`${API_BASE_URL}/search?${params.toString()}`, { signal }).then((r) =>
    handle<SearchResponse>(r)
  );
}

export function fetchSimilar(
  trackId: string,
  k = 10,
  signal?: AbortSignal
): Promise<SimilarResponse> {
  const params = new URLSearchParams({ track_id: trackId, k: String(k) });
  return fetchWithWarmup(`${API_BASE_URL}/similar?${params.toString()}`, { signal }).then((r) =>
    handle<SimilarResponse>(r)
  );
}

export function fetchTrack(trackId: string, signal?: AbortSignal): Promise<SearchResult> {
  const params = new URLSearchParams({ track_id: trackId });
  return fetchWithWarmup(`${API_BASE_URL}/track?${params.toString()}`, { signal }).then((r) => handle<SearchResult>(r));
}

export function fetchMood(name: string, k = 25, signal?: AbortSignal): Promise<MoodResponse> {
  const params = new URLSearchParams({ name, k: String(k) });
  return fetchWithWarmup(`${API_BASE_URL}/mood?${params.toString()}`, { signal }).then((r) => handle<MoodResponse>(r));
}

export function recommend(trackIds: string[], k = 10, signal?: AbortSignal): Promise<RecommendResponse> {
  return fetchWithWarmup(`${API_BASE_URL}/recommend`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ track_ids: trackIds, k }),
    signal,
  }).then((r) => handle<RecommendResponse>(r));
}
