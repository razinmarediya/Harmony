"use client";

import { useEffect, useState } from "react";
import { Command as CommandPrimitive } from "cmdk";
import { searchTracks } from "@/lib/api";
import { useDebouncedValue } from "@/lib/use-debounced-value";
import type { SearchResult } from "@/lib/types";
import { cn } from "@/lib/utils";

interface TrackSearchProps {
  onSelect: (result: SearchResult) => void;
  disabled?: boolean;
}

export function TrackSearch({ onSelect, disabled }: TrackSearchProps) {
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<SearchResult[]>([]);
  const [error, setError] = useState<string | null>(null);
  // The query that `results`/`error` currently reflect. isLoading is
  // derived from comparing this to the live debounced query, rather than
  // tracked as its own state set synchronously in the effect body.
  const [resolvedFor, setResolvedFor] = useState<string | null>(null);
  const debouncedQuery = useDebouncedValue(query, 250);
  const trimmedQuery = debouncedQuery.trim();
  const isLoading = trimmedQuery.length >= 2 && resolvedFor !== trimmedQuery;

  useEffect(() => {
    if (trimmedQuery.length < 2) return;

    const controller = new AbortController();
    searchTracks(trimmedQuery, 8, controller.signal)
      .then((res) => {
        setResults(res.results);
        setError(null);
        setResolvedFor(trimmedQuery);
      })
      .catch((err) => {
        if (err instanceof DOMException && err.name === "AbortError") return;
        setResults([]);
        setError("Couldn't reach the server.");
        setResolvedFor(trimmedQuery);
      });

    return () => controller.abort();
  }, [trimmedQuery]);

  function handleSelect(result: SearchResult) {
    setQuery("");
    setResults([]);
    onSelect(result);
  }

  const showDropdown = query.trim().length >= 2;

  return (
    // shouldFilter={false}: results are already server-filtered by /search,
    // cmdk's default client-side fuzzy filter would otherwise re-filter
    // (and likely empty out) the list against the raw keystroke.
    <CommandPrimitive shouldFilter={false} className="relative w-full">
      <CommandPrimitive.Input
        value={query}
        onValueChange={setQuery}
        disabled={disabled}
        placeholder="Search for a song you like..."
        className="font-display h-auto w-full border-0 border-b-2 border-border bg-transparent px-0 py-4 text-4xl leading-tight text-foreground placeholder:text-muted-foreground/50 outline-none focus:border-primary md:text-6xl"
        // cmdk sets an inline caret-color style on the client once it
        // attaches its internal selection logic, which the server render
        // can't know about -- a real but harmless hydration mismatch on
        // this one style property, not a content bug.
        suppressHydrationWarning
      />

      {showDropdown && (
        <CommandPrimitive.List className="absolute inset-x-0 top-full z-10 mt-2 max-h-80 overflow-y-auto rounded-md border border-border bg-card shadow-lg">
          {isLoading && (
            <div className="font-data px-4 py-3 text-sm text-muted-foreground">Searching...</div>
          )}
          {!isLoading && error && (
            <div className="px-4 py-3 text-sm text-destructive">{error}</div>
          )}
          {!isLoading && !error && results.length === 0 && (
            <CommandPrimitive.Empty className="px-4 py-3 text-sm text-muted-foreground">
              No tracks found.
            </CommandPrimitive.Empty>
          )}
          {!isLoading && results.map((result) => (
            <CommandPrimitive.Item
              key={result.track_id}
              value={result.track_id}
              onSelect={() => handleSelect(result)}
              className={cn(
                "flex cursor-pointer items-center justify-between gap-3 px-4 py-3",
                "data-[selected=true]:bg-accent"
              )}
            >
              <div className="min-w-0">
                <p className="truncate text-sm">{result.track_name}</p>
                <p className="truncate text-xs text-muted-foreground">{result.artists}</p>
              </div>
              <span className="font-data shrink-0 text-[10px] tracking-widest text-muted-foreground uppercase">
                {result.genre}
              </span>
            </CommandPrimitive.Item>
          ))}
        </CommandPrimitive.List>
      )}
    </CommandPrimitive>
  );
}
