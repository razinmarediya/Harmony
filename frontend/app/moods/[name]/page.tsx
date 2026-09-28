"use client";

import { useEffect, useState } from "react";
import { useParams } from "next/navigation";
import Link from "next/link";
import { TrackRow } from "@/components/search/track-row";
import { Skeleton } from "@/components/ui/skeleton";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { fetchMood } from "@/lib/api";
import { ApiError, type Match } from "@/lib/types";
import { MOODS } from "@/app/moods/page";

export default function MoodPage() {
  const params = useParams<{ name: string }>();
  const slug = params.name;
  const mood = MOODS.find((m) => m.slug === slug);

  const [results, setResults] = useState<Match[]>([]);
  const [error, setError] = useState<string | null>(null);
  // The slug that `results`/`error` currently reflect -- isLoading is
  // derived from comparing this to the live slug, mirroring
  // TrackSearch's pattern, rather than an explicit setState(loading) call
  // at the top of the effect.
  const [resolvedFor, setResolvedFor] = useState<string | null>(null);
  const isLoading = resolvedFor !== slug;

  useEffect(() => {
    const controller = new AbortController();
    fetchMood(slug, 25, controller.signal)
      .then((res) => {
        setResults(res.results);
        setError(null);
        setResolvedFor(slug);
      })
      .catch((err) => {
        if (err instanceof DOMException && err.name === "AbortError") return;
        setResults([]);
        setError(err instanceof ApiError ? err.message : "Something went wrong.");
        setResolvedFor(slug);
      });
    return () => controller.abort();
  }, [slug]);

  return (
    <div className="max-w-3xl">
      <Link
        href="/moods"
        className="font-data text-muted-foreground text-xs uppercase tracking-widest hover:text-foreground"
      >
        &larr; Moods
      </Link>

      <header className="mt-4 mb-8">
        <h1 className="font-display text-4xl leading-tight tracking-tight sm:text-5xl">
          {mood?.name ?? slug}
        </h1>
        {mood && <p className="mt-1 text-muted-foreground">{mood.blurb}</p>}
      </header>

      {isLoading && (
        <div className="space-y-4">
          <Skeleton className="h-16 w-full" />
          <Skeleton className="h-16 w-full" />
          <Skeleton className="h-16 w-full" />
        </div>
      )}

      {!isLoading && error && (
        <Alert variant="destructive">
          <AlertTitle>Couldn&apos;t load this mood</AlertTitle>
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}

      {!isLoading &&
        !error &&
        results.map((match, index) => <TrackRow key={match.track_id} rank={index + 1} match={match} />)}
    </div>
  );
}
