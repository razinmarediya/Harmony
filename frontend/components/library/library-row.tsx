"use client";

import { TrackRowBase } from "@/components/track-row-base";
import { Button } from "@/components/ui/button";
import type { LibraryTrack } from "@/lib/types";

interface LibraryRowProps {
  rank: number;
  track: LibraryTrack;
  onRemove: (trackId: string) => void;
}

export function LibraryRow({ rank, track, onRemove }: LibraryRowProps) {
  return (
    <TrackRowBase
      trackId={track.track_id}
      trackName={track.track_name}
      artists={track.artists}
      tempoBpm={track.tempo_bpm}
      energy={track.energy}
      danceability={track.danceability}
      valence={track.valence}
      index={String(rank).padStart(2, "0")}
      allowTileAccent={false}
      trailing={
        <Button variant="ghost" size="sm" onClick={() => onRemove(track.track_id)} className="shrink-0">
          Remove
        </Button>
      }
    />
  );
}
