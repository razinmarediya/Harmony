# Deploying Harmony

The production setup is two pieces:

| Piece | Host | Config |
|---|---|---|
| Next.js frontend | Vercel (`harmony` project) | `NEXT_PUBLIC_API_BASE_URL` = the API's URL |
| Go API | Render, free plan | [`render.yaml`](../render.yaml) |

## How the API gets its data

The catalog exports (`features.json` + `vectors.bin`, ~297 MB) are too large
for Git, and the source dataset has no license that allows redistribution,
so they are **not** in this repository or baked into the Docker image. At
startup the server:

1. Binds its port right away. `/health` returns 200, and the API returns
   `503 Retry-After` while it warms up (the frontend retries quietly).
2. Downloads one gzipped archive from **private** storage, authenticated
   with a read-only token (`DATA_ARCHIVE_URL`, `DATA_ARCHIVE_TOKEN`).
3. Verifies its SHA-256 against `DATA_ARCHIVE_SHA256` and refuses to start
   on a mismatch, so a tampered or corrupted file is never loaded.
4. Extracts only allowlisted file names (no path traversal, no symlinks,
   size-capped), loads the catalog (~210 MiB live heap), and `/ready`
   turns 200.

The token is only a runtime environment variable. It never appears in the
image, the repository, or build logs, and Go's HTTP client drops it if the
storage host redirects elsewhere (GitHub redirects downloads to a signed
URL).

## One-time setup

### 1. Package the data

From the repo root, with the pipeline's output in `server/data/`:

```bash
scripts/package-data.sh
# archive: dist/harmony-data.tar.gz (85M)
# sha256:  <64 hex characters>   <- keep this
```

### 2. Store it privately on GitHub

1. Create a new **private** repository, e.g. `harmony-data`.
2. Create a release in it (any tag, e.g. `v1`) and attach
   `dist/harmony-data.tar.gz` as an asset.
3. Create a **fine-grained personal access token**
   (GitHub → Settings → Developer settings → Fine-grained tokens) with:
   - Repository access: *Only select repositories* → `harmony-data`
   - Permissions: *Contents: Read-only* (nothing else)
   - An expiry date (rotate it when it expires)
4. Look up the asset's API URL (replace `TOKEN` and the owner):

   ```bash
   curl -s -H "Authorization: Bearer TOKEN" \
     https://api.github.com/repos/razinmarediya/harmony-data/releases/latest \
     | grep '"url": ".*/releases/assets/'
   ```

   It looks like
   `https://api.github.com/repos/razinmarediya/harmony-data/releases/assets/123456789`.

### 3. Configure Render

In the `harmony-recommender` service → **Environment**, set:

| Key | Value |
|---|---|
| `DATA_ARCHIVE_URL` | the asset API URL from step 2.4 |
| `DATA_ARCHIVE_SHA256` | the sha256 from step 1 |
| `DATA_ARCHIVE_TOKEN` | the fine-grained token from step 2.3 |

The other variables (CORS origin, rate limits, memory limit) come from
`render.yaml`. If the service was created by hand rather than from the
blueprint, add them from that file too, and set the health check path to
`/ready`.

### 4. Deploy

Merge into `main`. Render rebuilds from `server/Dockerfile`, and Vercel
rebuilds the frontend. The first start takes a minute or two on the free
plan: watch the Render logs for `loaded 1141362 tracks` and `ready`.

Check it:

```bash
curl https://harmony-recommender.onrender.com/ready        # ready
curl "https://harmony-recommender.onrender.com/similar?track_id=1vKPXMa7aboVE5XlCjIDNV&k=1" | jq .catalog_size   # 1141362
```

## Updating the data

Re-run the pipeline and `scripts/package-data.sh`, upload the new archive as
a new release asset, then update `DATA_ARCHIVE_URL` and `DATA_ARCHIVE_SHA256`
on Render together. Changing environment variables triggers a redeploy.

## Free-plan behavior

- The service sleeps after 15 minutes without traffic. The next visit
  triggers a cold start (download, verify, load), which takes about a minute
  or two, and the frontend shows a slow first load instead of an error.
- It gets a fraction of one CPU, so a search takes noticeably longer than
  the benchmark numbers in the README, which were measured on 12 cores.
  `MAX_CONCURRENT_SCANS` and the rate limits keep it responsive under load.
