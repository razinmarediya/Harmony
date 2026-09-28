"use client";

import { useCallback, useEffect, useState } from "react";
import type { LibraryTrack, Playlist } from "./types";

const STORAGE_KEY = "harmony.library.v1";
const DEFAULT_PLAYLIST: Playlist = { name: "My Library", tracks: [] };

// Every read/write is wrapped in try/catch -- localStorage can throw in
// private browsing, when disabled by the user, or on quota errors, and
// none of that should crash the page. On any failure this just falls
// back to an empty in-memory playlist for the session.

function readPlaylist(): Playlist {
  if (typeof window === "undefined") return DEFAULT_PLAYLIST;
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return DEFAULT_PLAYLIST;
    const parsed = JSON.parse(raw) as Partial<Playlist>;
    if (!parsed || !Array.isArray(parsed.tracks)) return DEFAULT_PLAYLIST;
    return { name: parsed.name || DEFAULT_PLAYLIST.name, tracks: parsed.tracks };
  } catch {
    return DEFAULT_PLAYLIST;
  }
}

function writePlaylist(playlist: Playlist): void {
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(playlist));
  } catch {
    // Storage unavailable or full -- the in-memory React state set by the
    // caller still reflects the change for the rest of this session.
  }
}

/**
 * Reactive access to the single on-device playlist. Reads once on mount
 * (client-only -- localStorage doesn't exist during SSR), then every
 * mutation updates both localStorage and this hook's local state so
 * callers re-render immediately without a storage-event listener.
 */
export function useLibrary() {
  const [playlist, setPlaylist] = useState<Playlist>(DEFAULT_PLAYLIST);
  const [loaded, setLoaded] = useState(false);

  useEffect(() => {
    // localStorage doesn't exist during SSR, so the initial render always
    // shows DEFAULT_PLAYLIST; reading the real value must happen after
    // mount, in an effect, or the client's first render would diverge
    // from the server-rendered HTML and React would flag a hydration
    // mismatch. This is the one deliberate exception to "don't setState
    // synchronously in an effect".
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setPlaylist(readPlaylist());
    setLoaded(true);
  }, []);

  const addTrack = useCallback((track: LibraryTrack) => {
    setPlaylist((prev) => {
      if (prev.tracks.some((t) => t.track_id === track.track_id)) return prev;
      const next = { ...prev, tracks: [...prev.tracks, track] };
      writePlaylist(next);
      return next;
    });
  }, []);

  const removeTrack = useCallback((trackId: string) => {
    setPlaylist((prev) => {
      const next = { ...prev, tracks: prev.tracks.filter((t) => t.track_id !== trackId) };
      writePlaylist(next);
      return next;
    });
  }, []);

  const rename = useCallback((name: string) => {
    setPlaylist((prev) => {
      const next = { ...prev, name: name.trim() || DEFAULT_PLAYLIST.name };
      writePlaylist(next);
      return next;
    });
  }, []);

  const isSaved = useCallback((trackId: string) => playlist.tracks.some((t) => t.track_id === trackId), [playlist]);

  return { playlist, loaded, addTrack, removeTrack, rename, isSaved };
}
