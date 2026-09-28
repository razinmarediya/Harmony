"use client";

import { ScoreBar } from "@/components/search/score-bar";
import { TrackRowBase } from "@/components/track-row-base";
import { Button } from "@/components/ui/button";
import { useLibrary } from "@/lib/library";
import type { Match } from "@/lib/types";

interface TrackRowProps {
  rank: number;
  match: Match;
}

export function TrackRow({ rank, match }: TrackRowProps) {
  const isTopMatch = rank === 1;
  const { addTrack, isSaved, loaded } = useLibrary();
  const saved = isSaved(match.track_id);

  function handleAdd() {
    addTrack({
      track_id: match.track_id,
      track_name: match.track_name,
      artists: match.artists,
      tempo_bpm: match.tempo_bpm,
      energy: match.energy,
      danceability: match.danceability,
      valence: match.valence,
    });
  }

  return (
    <TrackRowBase
      trackId={match.track_id}
      trackName={match.track_name}
      artists={match.artists}
      tempoBpm={match.tempo_bpm}
      energy={match.energy}
      danceability={match.danceability}
      valence={match.valence}
      index={String(rank).padStart(2, "0")}
      indexAccent={isTopMatch}
      trailing={
        <>
          <ScoreBar score={match.score} emphasized={isTopMatch} />
          <Button variant="ghost" size="sm" onClick={handleAdd} disabled={!loaded || saved} className="shrink-0">
            {saved ? "Added" : "Add"}
          </Button>
        </>
      }
    />
  );
}
