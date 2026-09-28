"use client";

import { useEffect, useState } from "react";
import { useParams } from "next/navigation";
import Link from "next/link";
import { TrackHeader } from "@/components/search/track-header";
import { ResultsTracklist } from "@/components/search/results-tracklist";
import { Skeleton } from "@/components/ui/skeleton";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { fetchTrack, fetchSimilar } from "@/lib/api";
import { ApiError, type SearchResult, type SimilarResponse } from "@/lib/types";

// The same header-block + similar-tracks view Discover shows inline after
// selecting a search result, but reachable as a real URL from any track
// name elsewhere in the app (Similar Tracks rows, Moods results, Library
// rows) -- fetches the track's own stats via GET /track (neither /search
// nor /similar's response can supply an arbitrary track's own stats
// outside of a text search) plus /similar for the tracklist below it.
export default function TrackPage() {
  const params = useParams<{ id: string }>();
  const trackId = params.id;

  const [seed, setSeed] = useState<SearchResult | null>(null);
  const [data, setData] = useState<SimilarResponse | null>(null);
  const [error, setError] = useState<string | null>(null);
  // The id that `seed`/`data`/`error` currently reflect -- isLoading is
  // derived from comparing this to the live trackId, matching the pattern
  // already used by TrackSearch/MoodPage/RecommendedTracks.
  const [resolvedFor, setResolvedFor] = useState<string | null>(null);
  const isLoading = resolvedFor !== trackId;

  useEffect(() => {
    const controller = new AbortController();
    Promise.all([fetchTrack(trackId, controller.signal), fetchSimilar(trackId, 10, controller.signal)])
      .then(([seedResult, similar]) => {
        setSeed(seedResult);
        setData(similar);
        setError(null);
        setResolvedFor(trackId);
      })
      .catch((err) => {
        if (err instanceof DOMException && err.name === "AbortError") return;
        setError(err instanceof ApiError ? err.message : "Something went wrong.");
        setResolvedFor(trackId);
      });
    return () => controller.abort();
  }, [trackId]);

  return (
    <div className="max-w-3xl">
      <Link
        href="/"
        className="font-data text-muted-foreground text-xs uppercase tracking-widest hover:text-foreground"
      >
        &larr; Discover
      </Link>

      {isLoading && (
        <div className="mt-8 space-y-4">
          <Skeleton className="h-32 w-full" />
          <Skeleton className="h-16 w-full" />
          <Skeleton className="h-16 w-full" />
        </div>
      )}

      {!isLoading && error && (
        <Alert variant="destructive" className="mt-8">
          <AlertTitle>Couldn&apos;t load this track</AlertTitle>
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}

      {!isLoading && !error && seed && (
        <div className="mt-8">
          <TrackHeader track={seed} />
        </div>
      )}

      {!isLoading && !error && data && (
        <ResultsTracklist matches={data.results} searchMs={data.search_ms} catalogSize={data.catalog_size} />
      )}
    </div>
  );
}
