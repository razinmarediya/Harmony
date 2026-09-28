// A simple bar chart of the track's real audio features, in place of a
// waveform (there's no audio to draw one from). Flat ink bars, mono
// labels, no gradients.

interface FeatureBarsProps {
  tempoBpm: number;
  energy: number;
  danceability: number;
  valence: number;
}

export function FeatureBars({ tempoBpm, energy, danceability, valence }: FeatureBarsProps) {
  const rows: Array<{ label: string; pct: number }> = [
    { label: "Energy", pct: energy },
    { label: "Danceability", pct: danceability },
    { label: "Mood", pct: valence },
  ];

  return (
    <div className="space-y-3">
      {rows.map((row) => (
        <div key={row.label} className="flex items-center gap-3">
          <span className="font-data w-28 shrink-0 text-muted-foreground text-xs uppercase tracking-widest">
            {row.label}
          </span>
          <div className="h-2 flex-1 bg-border/50">
            <div className="h-full bg-foreground" style={{ width: `${row.pct}%` }} />
          </div>
          <span className="font-data w-8 shrink-0 text-right text-muted-foreground text-xs tabular-nums">
            {row.pct}
          </span>
        </div>
      ))}
      <div className="flex items-center gap-3">
        <span className="font-data w-28 shrink-0 text-muted-foreground text-xs uppercase tracking-widest">
          Tempo
        </span>
        <span className="font-data text-sm tabular-nums">{Math.round(tempoBpm)} BPM</span>
      </div>
    </div>
  );
}
