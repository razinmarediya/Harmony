"use client";

import { useState } from "react";
import { LibraryRow } from "@/components/library/library-row";
import { RecommendedTracks } from "@/components/library/recommended-tracks";
import { useLibrary } from "@/lib/library";

export default function LibraryPage() {
  const { playlist, loaded, removeTrack, rename } = useLibrary();
  const [editingName, setEditingName] = useState(false);
  const [nameDraft, setNameDraft] = useState("");

  function startEditing() {
    setNameDraft(playlist.name);
    setEditingName(true);
  }

  function commitName() {
    rename(nameDraft);
    setEditingName(false);
  }

  return (
    <div className="max-w-3xl">
      <header className="mb-10">
        {editingName ? (
          <input
            autoFocus
            value={nameDraft}
            onChange={(e) => setNameDraft(e.target.value)}
            onBlur={commitName}
            onKeyDown={(e) => {
              if (e.key === "Enter") commitName();
              if (e.key === "Escape") setEditingName(false);
            }}
            className="font-display w-full border-0 border-primary border-b-2 bg-transparent text-4xl leading-tight tracking-tight outline-none sm:text-5xl"
          />
        ) : (
          <button
            type="button"
            onClick={startEditing}
            className="font-display text-left text-4xl leading-tight tracking-tight hover:text-primary sm:text-5xl"
          >
            {playlist.name}
          </button>
        )}
        <p className="font-data mt-2 text-muted-foreground text-xs uppercase tracking-widest">
          {playlist.tracks.length} {playlist.tracks.length === 1 ? "track" : "tracks"}
        </p>
      </header>

      {loaded && playlist.tracks.length === 0 && (
        <p className="text-muted-foreground">Nothing here yet. Search a song and add it.</p>
      )}

      {playlist.tracks.map((track, index) => (
        <LibraryRow key={track.track_id} rank={index + 1} track={track} onRemove={removeTrack} />
      ))}

      {loaded && <RecommendedTracks trackIds={playlist.tracks.map((t) => t.track_id)} />}
    </div>
  );
}
