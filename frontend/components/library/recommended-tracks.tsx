"use client";

import { useEffect, useState } from "react";
import { TrackRow } from "@/components/search/track-row";
import { recommend } from "@/lib/api";
import { ApiError, type Match } from "@/lib/types";

interface RecommendedTracksProps {
  trackIds: string[];
}

export function RecommendedTracks({ trackIds }: RecommendedTracksProps) {
  // Joined to a stable primitive for the effect dependency -- trackIds
  // itself is a new array reference every render (playlist.tracks.map).
  const key = trackIds.join(",");

  const [results, setResults] = useState<Match[]>([]);
  const [error, setError] = useState<string | null>(null);
  // The key that `results`/`error` currently reflect -- isLoading is
  // derived by comparing this to the live key (same pattern as
  // TrackSearch/MoodPage), not an explicit setState(loading) call.
  const [resolvedFor, setResolvedFor] = useState<string | null>(null);
  const isLoading = key !== "" && resolvedFor !== key;

  useEffect(() => {
    if (key === "") return;

    const controller = new AbortController();
    recommend(trackIds, 10, controller.signal)
      .then((res) => {
        setResults(res.results);
        setError(null);
        setResolvedFor(key);
      })
      .catch((err) => {
        if (err instanceof DOMException && err.name === "AbortError") return;
        setError(err instanceof ApiError ? err.message : "Something went wrong.");
        setResolvedFor(key);
      });
    return () => controller.abort();
    // `key` is the real dependency (a stable primitive derived from
    // trackIds); trackIds itself is a fresh array reference every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);

  if (key === "") return null;

  return (
    <div className="mt-12 border-border border-t pt-8">
      <p className="font-data text-muted-foreground text-xs uppercase tracking-widest">
        Recommended for this playlist
      </p>

      {isLoading && <p className="mt-4 text-muted-foreground text-sm">Loading...</p>}
      {!isLoading && error && <p className="mt-4 text-muted-foreground text-sm">{error}</p>}
      {!isLoading &&
        !error &&
        results.map((match, index) => <TrackRow key={match.track_id} rank={index + 1} match={match} />)}
    </div>
  );
}
