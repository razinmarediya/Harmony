import type { ReactNode } from "react";
import Link from "next/link";
import { CoverTile } from "@/components/discover/cover-tile";
import { StatReadout } from "@/components/search/stat-readout";
import { cn } from "@/lib/utils";

// Shared row shell for both the Discover "Similar Tracks" list and the My
// Library tracklist -- table-like: index, cover tile, title/artist on the
// left, mono stats + a trailing action (score bar/add button, or a remove
// button) on the right. A hairline divides rows; hover nudges the row 1px
// and turns that hairline vermilion.
interface TrackRowBaseProps {
  trackId: string;
  trackName: string;
  artists: string;
  tempoBpm: number;
  energy: number;
  danceability: number;
  valence: number;
  index: string;
  indexAccent?: boolean;
  /** False on pages with no ranking (My Library) -- also suppresses the
   *  cover tile's own occasional deterministic accent color. Default true. */
  allowTileAccent?: boolean;
  trailing: ReactNode;
}

export function TrackRowBase({
  trackId,
  trackName,
  artists,
  tempoBpm,
  energy,
  danceability,
  valence,
  index,
  indexAccent,
  allowTileAccent = true,
  trailing,
}: TrackRowBaseProps) {
  return (
    <div
      className={cn(
        "group flex items-center gap-4 border-border border-b py-4",
        "transition-[transform,border-color] duration-150 hover:translate-x-px hover:border-b-primary",
      )}
    >
      <span
        className={cn(
          "font-data w-6 shrink-0 text-lg tabular-nums",
          indexAccent ? "text-primary" : "text-muted-foreground",
        )}
      >
        {index}
      </span>

      <CoverTile trackId={trackId} size={36} accented={indexAccent} allowAccent={allowTileAccent} />

      <div className="min-w-0 flex-1">
        <Link
          href={`/track/${trackId}`}
          className="font-display block truncate text-lg leading-snug hover:text-primary"
        >
          {trackName}
        </Link>
        <p className="truncate text-muted-foreground text-sm">{artists}</p>
      </div>

      <div className="hidden shrink-0 items-center gap-5 lg:flex">
        <StatReadout label="BPM" value={Math.round(tempoBpm).toString()} accent={indexAccent} />
        <StatReadout label="NRG" value={`${energy}%`} accent={indexAccent} />
        <StatReadout label="Dance" value={`${danceability}%`} accent={indexAccent} />
        <StatReadout label="Mood" value={`${valence}%`} accent={indexAccent} />
      </div>

      {trailing}
    </div>
  );
}
