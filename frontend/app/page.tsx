import { SearchExperience } from "@/components/search/search-experience";
import { RadialGlow } from "@/components/atmosphere/radial-glow";

export default function Home() {
  return (
    <main className="relative mx-auto max-w-3xl px-6 py-20 sm:py-28">
      <RadialGlow />

      <header className="mb-16">
        <h1 className="font-display text-5xl tracking-tight sm:text-6xl">Harmony</h1>
        <p className="mt-3 max-w-md text-lg text-muted-foreground">
          Find your next favorite track by sound, not popularity &mdash; matched on tempo,
          energy, danceability, and mood.
        </p>
      </header>

      <SearchExperience />
    </main>
  );
}
