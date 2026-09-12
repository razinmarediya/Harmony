# Phase 1: Repo Foundations Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Put the existing Harmony codebase under real version control with large/generated files excluded, and stand up a CI workflow that actually builds and vets the Go server and compiles the Python pipeline (the README currently checks off "CI: GitHub Actions" but no `.github` folder exists).

**Architecture:** No application code changes. This phase adds repo-hygiene config (`.gitignore`), performs the initial git commit of existing source, and adds a GitHub Actions workflow with two jobs (`go`, `python`) that run on every push/PR.

**Tech Stack:** git, GitHub Actions, Go 1.22 (`go vet`, `go build`), Python 3.11 (`py_compile`).

**Spec:** No separate spec file — scope was defined directly in conversation (see "Phase 1 — Repo foundations" from the project roadmap discussion). Project description lives in the conversation history: Harmony is a music-similarity web app; this phase only covers version control + CI, not app features.

## Global Constraints

- Do NOT commit `data/spotify-tracks.csv` (19MB), `server/data/features.json` (26MB), or `server/recommender` (7MB compiled binary) — all are either raw/regenerated data or build output.
- Go version for CI must match `server/go.mod` (`go 1.22`).
- Python version for CI must be 3.11 (matches `pipeline/Dockerfile`'s `python:3.11-slim` base image).
- Never use `git add -A` or `git add .` — stage files explicitly so the large/generated files above can't sneak in even if `.gitignore` has a gap.

---

## File Structure

- Create: `.gitignore` — repo root, excludes data/build artifacts across the whole tree.
- Create: `.github/workflows/ci.yml` — two jobs, `go` (vet + build in `server/`) and `python` (compile-check in `pipeline/`).

No existing files are modified.

---

### Task 1: Initialize git and commit the existing codebase

**Files:**
- Create: `.gitignore`

**Interfaces:**
- Consumes: nothing (first task).
- Produces: an initialized git repo on `main` with one commit containing all current source files except data/build artifacts. Task 2 commits on top of this.

- [ ] **Step 1: Confirm there is no existing `.git` directory**

Run: `cd "C:/spotify-recommender" && git status`
Expected: `fatal: not a git repository (or any of the parent directories): .git`

- [ ] **Step 2: Create `.gitignore`**

```gitignore
# Data files (raw input + pipeline-generated output; regenerate via the pipeline)
/data/spotify-tracks.csv
/server/data/features.json

# Compiled binaries
/server/recommender
/server/recommender.exe
*.exe
*.test

# Python
__pycache__/
*.pyc
.venv/
venv/

# OS
.DS_Store
Thumbs.db
```

- [ ] **Step 3: Initialize the repository**

Run: `cd "C:/spotify-recommender" && git init -b main`
Expected: `Initialized empty Git repository in C:/spotify-recommender/.git/`

- [ ] **Step 4: Stage files explicitly (not `git add -A`/`.`)**

Run:
```bash
cd "C:/spotify-recommender"
git add .gitignore README.md docker-compose.yml
git add pipeline/Dockerfile pipeline/clean_and_export.py pipeline/requirements.txt pipeline/schema.sql
git add server/Dockerfile server/go.mod server/main.go
```

- [ ] **Step 5: Verify the large/generated files are NOT staged**

Run: `cd "C:/spotify-recommender" && git status`
Expected: staged files listed under "Changes to be committed" are exactly the files added in Step 4; `data/spotify-tracks.csv`, `server/data/features.json`, and `server/recommender` must appear under "Untracked files" (or not appear at all), never under "Changes to be committed".

- [ ] **Step 6: Commit**

```bash
cd "C:/spotify-recommender"
git commit -m "Initial commit: pipeline, Go similarity server, docker-compose"
```

---

### Task 2: Add GitHub Actions CI

**Files:**
- Create: `.github/workflows/ci.yml`

**Interfaces:**
- Consumes: `server/go.mod` (Go version `1.22`), `pipeline/clean_and_export.py`, `pipeline/requirements.txt`.
- Produces: a CI workflow named `CI` with jobs `go` and `python`, triggered on push/PR to `main`. Later phases (backend/frontend work) will extend this workflow rather than replace it.

- [ ] **Step 1: Verify the Go build currently succeeds locally (this is what CI will check)**

Run: `cd "C:/spotify-recommender/server" && go vet ./... && go build -o /tmp/recommender-ci-check .`
Expected: both commands exit 0 with no output (aside from Go's normal build output). If `go vet` reports anything, fix it before continuing — CI must start green.

- [ ] **Step 2: Verify the Python file currently compiles locally (this is what CI will check)**

Run: `cd "C:/spotify-recommender/pipeline" && python -m py_compile clean_and_export.py`
Expected: exits 0, no output, and `__pycache__/clean_and_export.cpython-311.pyc` (or similar) is produced — this is why `__pycache__/` is in `.gitignore` from Task 1.

- [ ] **Step 3: Create the workflow file**

```yaml
name: CI

on:
  push:
    branches: [main]
  pull_request:
    branches: [main]

jobs:
  go:
    runs-on: ubuntu-latest
    defaults:
      run:
        working-directory: server
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: '1.22'
      - run: go vet ./...
      - run: go build ./...

  python:
    runs-on: ubuntu-latest
    defaults:
      run:
        working-directory: pipeline
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-python@v5
        with:
          python-version: '3.11'
      - run: python -m py_compile clean_and_export.py
```

- [ ] **Step 4: Stage and commit**

```bash
cd "C:/spotify-recommender"
git add .github/workflows/ci.yml
git commit -m "Add GitHub Actions CI: Go vet/build, Python compile check"
```

- [ ] **Step 5: Note the remaining manual step**

This workflow only runs once the repo is pushed to GitHub. Push with:
```bash
git remote add origin <your-github-repo-url>
git push -u origin main
```
Then confirm the `CI` workflow shows a green check under the repo's "Actions" tab. (No code step here — this is an action for you to take with your own GitHub remote, not something to script blindly.)

---

## Self-Review

**1. Spec coverage:** Both roadmap items from Phase 1 are covered — real git history (Task 1) and a real, passing CI workflow replacing the false checkbox in the README (Task 2).

**2. Placeholder scan:** No TBD/TODO markers. `<your-github-repo-url>` in Task 2 Step 5 is an intentional user-supplied value, not a missing detail — it's explicitly called out as a manual action, not scripted.

**3. Type consistency:** N/A — no functions/types introduced in this phase.
