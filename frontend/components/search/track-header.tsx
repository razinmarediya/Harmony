"use client";

import { CoverTile } from "@/components/discover/cover-tile";
import { FeatureBars } from "@/components/search/feature-bars";
import { StatReadout } from "@/components/search/stat-readout";
import { Button } from "@/components/ui/button";
import { useLibrary } from "@/lib/library";
import type { SearchResult } from "@/lib/types";

interface TrackHeaderProps {
  track: SearchResult;
}

export function TrackHeader({ track }: TrackHeaderProps) {
  const { addTrack, isSaved, loaded } = useLibrary();
  const saved = isSaved(track.track_id);
  const spotifyUrl = `https://open.spotify.com/track/${track.track_id}`;
  const embedUrl = `https://open.spotify.com/embed/track/${track.track_id}`;

  function handleAdd() {
    addTrack({
      track_id: track.track_id,
      track_name: track.track_name,
      artists: track.artists,
      tempo_bpm: track.tempo_bpm,
      energy: track.energy,
      danceability: track.danceability,
      valence: track.valence,
    });
  }

  return (
    <div className="border-border border-b pb-8">
      <div className="flex items-start gap-5">
        <CoverTile trackId={track.track_id} size={120} className="mt-1" />

        <div className="min-w-0 flex-1">
          <h2 className="font-display text-4xl leading-tight tracking-tight sm:text-5xl">{track.track_name}</h2>
          <p className="mt-1 text-lg text-muted-foreground">{track.artists}</p>

          <div className="mt-5 flex flex-wrap items-center gap-6">
            <StatReadout label="BPM" value={Math.round(track.tempo_bpm).toString()} />
            <StatReadout label="Energy" value={`${track.energy}%`} />
            <StatReadout label="Dance" value={`${track.danceability}%`} />
            <StatReadout label="Mood" value={`${track.valence}%`} accentClassName="text-mood" />
          </div>

          <div className="mt-5 flex flex-wrap items-center gap-5">
            <Button onClick={handleAdd} disabled={!loaded || saved} size="sm">
              {saved ? "In your library" : "Add to library"}
            </Button>
            <a
              href={spotifyUrl}
              target="_blank"
              rel="noreferrer"
              className="font-data text-muted-foreground text-xs uppercase tracking-widest underline decoration-border underline-offset-4 hover:text-foreground"
            >
              Open in Spotify
            </a>
          </div>
        </div>
      </div>

      <div className="mt-8 grid gap-x-10 gap-y-6 sm:grid-cols-2">
        <FeatureBars
          tempoBpm={track.tempo_bpm}
          energy={track.energy}
          danceability={track.danceability}
          valence={track.valence}
        />
        <iframe
          title={`Spotify player for ${track.track_name}`}
          src={embedUrl}
          width="100%"
          height="152"
          style={{ border: 0 }}
          allow="encrypted-media"
          loading="lazy"
        />
      </div>
    </div>
  );
}
