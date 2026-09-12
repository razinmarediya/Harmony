interface ScoreBarProps {
  score: number;
  emphasized?: boolean;
}

export function ScoreBar({ score, emphasized }: ScoreBarProps) {
  // Cosine similarity over z-score-normalized vectors isn't guaranteed to
  // land in [0, 1] -- a very dissimilar pair can score negative. Clamp
  // before turning it into a bar width.
  const pct = Math.max(0, Math.min(1, score)) * 100;

  return (
    <div className="h-1 w-20 bg-border/40">
      <div
        className={emphasized ? "h-full bg-primary" : "h-full bg-muted-foreground/60"}
        style={{ width: `${pct}%` }}
      />
    </div>
  );
}
