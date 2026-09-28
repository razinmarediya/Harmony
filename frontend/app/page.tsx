import { SearchExperience } from "@/components/search/search-experience";

export default function Home() {
  return (
    <div className="max-w-3xl">
      <header className="mb-12">
        <p className="font-data text-muted-foreground text-xs uppercase tracking-widest">Discover</p>
        <p className="mt-2 max-w-md text-muted-foreground">Search a song. See what sounds like it.</p>
      </header>

      <SearchExperience />
    </div>
  );
}
