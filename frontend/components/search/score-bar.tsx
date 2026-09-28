"use client";

import { useEffect, useState } from "react";

interface ScoreBarProps {
  score: number;
  emphasized?: boolean;
}

export function ScoreBar({ score, emphasized }: ScoreBarProps) {
  // Cosine similarity over unit-normalized vectors isn't guaranteed to
  // land in [0, 1] -- a very dissimilar pair can score negative. Clamp
  // before turning it into a bar width.
  const pct = Math.max(0, Math.min(1, score)) * 100;

  // Animate the bar in once on mount, rather than rendering at full width
  // immediately -- starts at 0 and transitions to the real value on the
  // next paint.
  const [width, setWidth] = useState(0);
  useEffect(() => {
    const id = requestAnimationFrame(() => setWidth(pct));
    return () => cancelAnimationFrame(id);
  }, [pct]);

  return (
    <div className="h-1 w-20 bg-border/50">
      <div
        className={`h-full transition-[width] duration-700 ease-out ${emphasized ? "bg-primary" : "bg-muted-foreground/60"}`}
        style={{ width: `${width}%` }}
      />
    </div>
  );
}
