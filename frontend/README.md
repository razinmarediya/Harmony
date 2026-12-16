# Harmony frontend

The Next.js (App Router) UI for Harmony, built with shadcn/ui and Tailwind CSS v4.

| Route | What it does |
|---|---|
| `/` | Search the catalog by title or artist |
| `/track/[id]` | A track's audio profile and its nearest neighbors |
| `/library` | Saved tracks (stored in the browser) plus recommendations for the whole set |
| `/moods`, `/moods/[name]` | Tracks closest to a mood or season profile |

## Development

```bash
npm install
cp .env.example .env.local   # NEXT_PUBLIC_API_BASE_URL, defaults to http://localhost:8080
npm run dev                  # http://localhost:3000
```

The pages call the Go API directly, so start it first (see the [root README](../README.md)).

```bash
npm run lint
npx tsc --noEmit
npm run build
```
