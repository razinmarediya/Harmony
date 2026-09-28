import { ScrollArea } from "@/components/ui/scroll-area";
import { TrackRow } from "@/components/search/track-row";
import type { Match } from "@/lib/types";

interface ResultsTracklistProps {
  matches: Match[];
  searchMs: number;
  catalogSize: number;
}

export function ResultsTracklist({ matches, searchMs, catalogSize }: ResultsTracklistProps) {
  return (
    <div className="mt-8">
      <p className="font-data text-muted-foreground text-xs uppercase tracking-widest">
        Similar Tracks &mdash; {catalogSize.toLocaleString()} tracks searched in {searchMs.toFixed(2)}ms
      </p>

      <ScrollArea className="mt-4 max-h-[560px] pr-4">
        {matches.map((match, index) => (
          <TrackRow key={match.track_id} rank={index + 1} match={match} />
        ))}
      </ScrollArea>
    </div>
  );
}
