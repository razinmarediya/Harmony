import { Fragment } from "react";
import { Separator } from "@/components/ui/separator";
import { ScrollArea } from "@/components/ui/scroll-area";
import { TrackRow } from "@/components/search/track-row";
import type { Match } from "@/lib/types";

interface ResultsTracklistProps {
  seedTrackName: string;
  matches: Match[];
  searchMs: number;
  catalogSize: number;
}

export function ResultsTracklist({
  seedTrackName,
  matches,
  searchMs,
  catalogSize,
}: ResultsTracklistProps) {
  return (
    <div className="mt-10">
      <p className="font-data text-xs tracking-widest text-muted-foreground uppercase">
        Similar to &ldquo;{seedTrackName}&rdquo; &mdash; {catalogSize.toLocaleString()} tracks
        searched in {searchMs.toFixed(2)}ms
      </p>

      <ScrollArea className="mt-4 max-h-[560px] pr-4">
        {matches.map((match, index) => (
          <Fragment key={match.track_id}>
            <TrackRow rank={index + 1} match={match} />
            {index < matches.length - 1 && <Separator />}
          </Fragment>
        ))}
      </ScrollArea>
    </div>
  );
}
