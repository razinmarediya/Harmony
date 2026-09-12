import { Badge } from "@/components/ui/badge";
import { ScoreBar } from "@/components/search/score-bar";
import { StatReadout } from "@/components/search/stat-readout";
import type { Match } from "@/lib/types";
import { cn } from "@/lib/utils";

interface TrackRowProps {
  rank: number;
  match: Match;
}

export function TrackRow({ rank, match }: TrackRowProps) {
  const isTopMatch = rank === 1;

  return (
    <div className="flex items-center gap-4 py-4">
      <span
        className={cn(
          "font-data w-6 text-lg tabular-nums",
          isTopMatch ? "text-primary" : "text-muted-foreground"
        )}
      >
        {String(rank).padStart(2, "0")}
      </span>

      <div className="min-w-0 flex-1">
        <p className="font-display truncate text-lg leading-snug">{match.track_name}</p>
        <div className="mt-0.5 flex items-center gap-2">
          <p className="truncate text-sm text-muted-foreground">{match.artists}</p>
          <Badge variant="secondary" className="shrink-0">
            {match.genre}
          </Badge>
        </div>
      </div>

      <div className="hidden shrink-0 items-center gap-5 sm:flex">
        <StatReadout label="BPM" value={Math.round(match.tempo_bpm).toString()} />
        <StatReadout label="NRG" value={`${match.energy}%`} />
        <StatReadout label="Mood" value={`${match.valence}%`} accentClassName="text-mood" />
      </div>

      <ScoreBar score={match.score} emphasized={isTopMatch} />
    </div>
  );
}
