// There's no cover art in the data. Instead, each track gets a flat,
// deterministic geometric tile derived from its track_id -- same track
// always renders the same tile, no network request, no gradients
// (riso-print flat-fill look, matching the rest of the palette).

const SHAPES = ["circle", "half-circle", "stripes", "grid", "quarter-arc", "ring"] as const;
type Shape = (typeof SHAPES)[number];

// References the theme tokens directly (inline SVG can read CSS custom
// properties) rather than duplicating hex values here -- if the palette
// changes again, this follows automatically. Only 4 tones total: the
// background, the two text tones, and the one accent -- no separate
// tile-only color set.
const BACKGROUND = "var(--color-background)";
const FOREGROUND = "var(--color-foreground)";
const MUTED = "var(--color-muted-foreground)";
const ACCENT = "var(--color-primary)";
const NEUTRALS = [BACKGROUND, FOREGROUND, MUTED];

// FNV-1a-ish 32-bit hash -- deterministic, no crypto needed.
function hashString(input: string): number {
  let h = 2166136261;
  for (let i = 0; i < input.length; i++) {
    h ^= input.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}

function pickTile(trackId: string, allowAccent: boolean): { shape: Shape; bg: string; fg: string } {
  const h = hashString(trackId);
  const shape = SHAPES[h % SHAPES.length];

  const bgIdx = (h >>> 8) % NEUTRALS.length;
  let fgIdx = (h >>> 16) % NEUTRALS.length;
  if (fgIdx === bgIdx) fgIdx = (fgIdx + 1) % NEUTRALS.length;
  let bg = NEUTRALS[bgIdx];
  let fg = NEUTRALS[fgIdx];

  // The accent shows up rarely (~1 in 6 tiles), as either the fill or the
  // mark, never both -- "used sparingly" means most tiles stay neutral,
  // not that the accent is just another equally-likely color in rotation.
  // Contexts with no ranking at all (My Library) disable this entirely --
  // the accent means "#1 ranked result" elsewhere, and a track's tile
  // color is deterministic from its id, not from anything rank-related,
  // so on an unranked page it must never appear even by chance.
  if (allowAccent && (h >>> 24) % 6 === 0) {
    if ((h >>> 28) % 2 === 0) fg = ACCENT;
    else bg = ACCENT;
  }

  return { shape, bg, fg };
}

interface CoverTileProps {
  trackId: string;
  size?: number;
  className?: string;
  /** True only for the #1 ranked row in a list -- draws an accent ring
   *  around the tile itself. Not related to the "ring" shape variant,
   *  which is just one of the deterministic internal patterns. */
  accented?: boolean;
  /** False on pages with no ranking (My Library) -- suppresses the tile's
   *  own occasional deterministic accent color, since the accent has no
   *  meaning there at all. Default true (Discover/Moods/Recommended). */
  allowAccent?: boolean;
}

export function CoverTile({ trackId, size = 40, className, accented, allowAccent = true }: CoverTileProps) {
  const { shape, bg, fg } = pickTile(trackId, allowAccent);

  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 100 100"
      className={className}
      style={{ borderRadius: 2, flexShrink: 0 }}
      aria-hidden
    >
      {/* Every tile gets a hairline border so it stays legible even when
          its own fill happens to be the same near-black as the page; the
          #1 row's border switches to a thicker accent ring instead. */}
      <rect
        width="100"
        height="100"
        fill={bg}
        stroke={accented ? ACCENT : "var(--color-border)"}
        strokeWidth={accented ? 6 : 1.5}
      />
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
      {shape === "ring" && (
        // A record label: an outlined circle plus a small center dot.
        <>
          <circle cx="50" cy="50" r="36" fill="none" stroke={fg} strokeWidth="4" />
          <circle cx="50" cy="50" r="6" fill={fg} />
        </>
      )}
    </svg>
  );
}
