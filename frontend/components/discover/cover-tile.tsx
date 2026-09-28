// There's no cover art in the data. Instead, each track gets a flat,
// two-color geometric tile deterministically derived from its track_id --
// same track always renders the same tile, no network request, no
// gradients (riso-print flat-fill look, matching the rest of the palette).

const SHAPES = ["circle", "half-circle", "stripes", "grid", "quarter-arc"] as const;
type Shape = (typeof SHAPES)[number];

// Riso-print-style 8-color set, harmonized with paper/ink/vermilion rather
// than arbitrary hues -- includes vermilion and ink themselves so some
// tiles echo the site's own accent, plus paper for two-tone contrast.
const PALETTE = [
  "#D9432B", // vermilion
  "#1B1712", // ink
  "#C99A2E", // ochre
  "#3F6E52", // pine
  "#4C6B8A", // dusty blue (not blue-violet)
  "#D97B6C", // coral
  "#8A8172", // muted
  "#F1EBDD", // paper
];

// FNV-1a-ish 32-bit hash -- deterministic, no crypto needed.
function hashString(input: string): number {
  let h = 2166136261;
  for (let i = 0; i < input.length; i++) {
    h ^= input.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}

function pickTile(trackId: string): { shape: Shape; bg: string; fg: string } {
  const h = hashString(trackId);
  const shape = SHAPES[h % SHAPES.length];
  const bgIdx = (h >>> 8) % PALETTE.length;
  let fgIdx = (h >>> 16) % PALETTE.length;
  if (fgIdx === bgIdx) fgIdx = (fgIdx + 1) % PALETTE.length;
  return { shape, bg: PALETTE[bgIdx], fg: PALETTE[fgIdx] };
}

interface CoverTileProps {
  trackId: string;
  size?: number;
  className?: string;
}

export function CoverTile({ trackId, size = 40, className }: CoverTileProps) {
  const { shape, bg, fg } = pickTile(trackId);

  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 100 100"
      className={className}
      style={{ borderRadius: 2, flexShrink: 0 }}
      aria-hidden
    >
      <rect width="100" height="100" fill={bg} />
      {shape === "circle" && <circle cx="50" cy="50" r="32" fill={fg} />}
      {shape === "half-circle" && <circle cx="50" cy="100" r="55" fill={fg} />}
      {shape === "stripes" && (
        <>
          <rect x="0" y="8" width="100" height="14" fill={fg} />
          <rect x="0" y="43" width="100" height="14" fill={fg} />
          <rect x="0" y="78" width="100" height="14" fill={fg} />
        </>
      )}
      {shape === "grid" && (
        <>
          <rect x="8" y="8" width="38" height="38" fill={fg} />
          <rect x="54" y="54" width="38" height="38" fill={fg} />
        </>
      )}
      {shape === "quarter-arc" && <circle cx="0" cy="0" r="70" fill={fg} />}
    </svg>
  );
}
