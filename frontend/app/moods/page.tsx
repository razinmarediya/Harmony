import Link from "next/link";

// Slugs must match the Go server's moodProfiles map keys exactly.
export const MOODS = [
  { slug: "chill", name: "Chill", blurb: "Low energy, easy tempo" },
  { slug: "energetic", name: "Energetic", blurb: "High energy, built to move" },
  { slug: "focus", name: "Focus", blurb: "High instrumentalness, low distraction" },
  { slug: "late-night", name: "Late Night", blurb: "Slow, moody, low valence" },
  { slug: "spring", name: "Spring", blurb: "Bright and mid-tempo" },
  { slug: "summer", name: "Summer", blurb: "High energy, high valence" },
  { slug: "autumn", name: "Autumn", blurb: "Warm, mid-energy, acoustic-leaning" },
  { slug: "winter", name: "Winter", blurb: "Slow, acoustic, subdued" },
] as const;

export default function MoodsPage() {
  return (
    <div className="max-w-2xl">
      <header className="mb-10">
        <p className="font-data text-muted-foreground text-xs uppercase tracking-widest">Moods</p>
        <p className="mt-2 max-w-md text-muted-foreground">Pick a mood or a season. See what fits.</p>
      </header>

      {MOODS.map((mood) => (
        <Link
          key={mood.slug}
          href={`/moods/${mood.slug}`}
          className="group flex flex-col gap-1 border-border border-b py-5 transition-[transform,border-color] duration-150 hover:translate-x-px hover:border-b-primary sm:flex-row sm:items-baseline sm:justify-between sm:gap-4"
        >
          <span className="font-display text-3xl leading-tight tracking-tight sm:text-4xl">{mood.name}</span>
          <span className="font-data text-muted-foreground text-xs uppercase tracking-widest sm:shrink-0">
            {mood.blurb}
          </span>
        </Link>
      ))}
    </div>
  );
}
