"use client";

import { useCallback, useSyncExternalStore } from "react";
import type { LibraryTrack, Playlist } from "./types";

const STORAGE_KEY = "harmony.library.v1";
const DEFAULT_PLAYLIST: Playlist = { name: "My Library", tracks: [] };

// Every read/write is wrapped in try/catch -- localStorage can throw in
// private browsing, when disabled by the user, or on quota errors, and
// none of that should crash the page. On any failure this falls back to
// an in-memory-only playlist for the session.

// Always returns a fresh object, never the DEFAULT_PLAYLIST singleton --
// see the getSnapshot/getServerSnapshot note below for why that reference
// distinction matters even when the resulting playlist is empty.
function readFromStorage(): Playlist {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return { name: DEFAULT_PLAYLIST.name, tracks: [] };
    const parsed = JSON.parse(raw) as Partial<Playlist>;
    if (!parsed || !Array.isArray(parsed.tracks)) return { name: DEFAULT_PLAYLIST.name, tracks: [] };
    return { name: parsed.name || DEFAULT_PLAYLIST.name, tracks: parsed.tracks };
  } catch {
    return { name: DEFAULT_PLAYLIST.name, tracks: [] };
  }
}

function writeToStorage(playlist: Playlist): void {
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(playlist));
  } catch {
    // Storage unavailable or full -- `cache` below still reflects the
    // change for every mounted component for the rest of this session.
  }
}

// A single module-level cache shared by every component, rather than each
// useLibrary() call holding its own independent useState copy. That was
// the bug: with N components each holding their own snapshot (one per
// rendered track row, easily a dozen on a single results list), adding a
// track in one row wrote a correct new playlist to localStorage, but every
// *other* already-mounted row still held its pre-add snapshot -- clicking
// Add in one of those next would overwrite storage with its stale
// snapshot, silently dropping the earlier addition. useSyncExternalStore
// (React's primitive for exactly this class of problem) fixes it: every
// component reads the same `cache` and every write notifies every
// subscriber, so there's only ever one in-memory copy to go stale.
let cache: Playlist = DEFAULT_PLAYLIST;
let cacheLoaded = false;
const listeners = new Set<() => void>();

function getSnapshot(): Playlist {
  if (!cacheLoaded) {
    // readFromStorage() always returns a fresh object (see above), so this
    // is guaranteed to differ by reference from getServerSnapshot()'s
    // DEFAULT_PLAYLIST below -- useSyncExternalStore decides whether to
    // re-render by comparing references (Object.is), and an *empty*
    // real playlist would otherwise be indistinguishable from the SSR
    // placeholder (same shape, and reusing the DEFAULT_PLAYLIST constant
    // for both would make them the literal same object), silently
    // skipping the post-hydration re-render that flips `loaded` to true.
    cache = readFromStorage();
    cacheLoaded = true;
  }
  return cache;
}

// SSR has no localStorage, so the server (and the client's very first,
// pre-hydration render) must render this fixed default -- useSyncExternalStore
// handles reconciling that with the real client value after mount itself,
// no manual effect/eslint-disable needed for the hydration transition.
function getServerSnapshot(): Playlist {
  return DEFAULT_PLAYLIST;
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

function update(updater: (prev: Playlist) => Playlist): void {
  cache = updater(cache);
  writeToStorage(cache);
  for (const listener of listeners) listener();
}

export function useLibrary() {
  const playlist = useSyncExternalStore(subscribe, getSnapshot, getServerSnapshot);
  // True once a real client read has happened (getSnapshot flips
  // cacheLoaded on its first call) rather than a separate mount effect.
  const loaded = cacheLoaded;

  const addTrack = useCallback((track: LibraryTrack) => {
    update((prev) => {
      if (prev.tracks.some((t) => t.track_id === track.track_id)) return prev;
      return { ...prev, tracks: [...prev.tracks, track] };
    });
  }, []);

  const removeTrack = useCallback((trackId: string) => {
    update((prev) => ({ ...prev, tracks: prev.tracks.filter((t) => t.track_id !== trackId) }));
  }, []);

  const rename = useCallback((name: string) => {
    update((prev) => ({ ...prev, name: name.trim() || DEFAULT_PLAYLIST.name }));
  }, []);

  const isSaved = useCallback((trackId: string) => playlist.tracks.some((t) => t.track_id === trackId), [playlist]);

  return { playlist, loaded, addTrack, removeTrack, rename, isSaved };
}
