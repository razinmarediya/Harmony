"use client";

import { useState } from "react";
import { TrackSearch } from "@/components/search/track-search";
import { ResultsTracklist } from "@/components/search/results-tracklist";
import { Skeleton } from "@/components/ui/skeleton";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { fetchSimilar } from "@/lib/api";
import { ApiError, type SearchResult, type SimilarResponse } from "@/lib/types";

type ExperienceState =
  | { status: "idle" }
  | { status: "loading"; seed: SearchResult }
  | { status: "ready"; seed: SearchResult; data: SimilarResponse }
  | { status: "error"; seed: SearchResult; message: string };

export function SearchExperience() {
  const [state, setState] = useState<ExperienceState>({ status: "idle" });

  async function handleSelect(seed: SearchResult) {
    setState({ status: "loading", seed });
    try {
      const data = await fetchSimilar(seed.track_id, 10);
      setState({ status: "ready", seed, data });
    } catch (err) {
      const message = err instanceof ApiError ? err.message : "Something went wrong.";
      setState({ status: "error", seed, message });
    }
  }

  return (
    <div className="w-full">
      <TrackSearch onSelect={handleSelect} disabled={state.status === "loading"} />

      {state.status === "loading" && (
        <div className="mt-10 space-y-4">
          <Skeleton className="h-4 w-64" />
          <Skeleton className="h-16 w-full" />
          <Skeleton className="h-16 w-full" />
          <Skeleton className="h-16 w-full" />
        </div>
      )}

      {state.status === "error" && (
        <Alert variant="destructive" className="mt-10">
          <AlertTitle>Couldn&apos;t load similar tracks</AlertTitle>
          <AlertDescription>{state.message}</AlertDescription>
        </Alert>
      )}

      {state.status === "ready" && (
        <ResultsTracklist
          seedTrackName={state.data.seed_track}
          matches={state.data.results}
          searchMs={state.data.search_ms}
          catalogSize={state.data.catalog_size}
        />
      )}
    </div>
  );
}
