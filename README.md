# ManualMate

A small, self-hosted home for appliance manuals. Add an appliance and its manual; ManualMate indexes the pages and opens a new chat when ingestion finishes. Ask questions, inspect the supporting passages, and open the original page.

Deploy the frontend on Cloudflare Pages at `manualmate.gurveer.work` and the Go API on Render Free, with Neon for storage, Cloudflare Workers AI for embeddings and Groq for chat. Follow the [Render and Pages deployment guide](docs/render-pages.md).

For self-hosting, Go serves the frontend and API from one binary. Docker Compose provides PostgreSQL and Ollama for local embeddings and optional local chat.

## What is included

- Responsive appliance library, search, categories, and drag-and-drop PDF/TXT uploads.
- Durable ingestion queue, progress, retry, restart recovery, and automatic first chat.
- Per-appliance chat histories, additional conversations, source excerpts, and physical PDF page links.
- Page-preserving overlapping chunks, 384-dimensional embeddings, appliance-scoped vector + keyword retrieval, and grounded prompting.
- Private user accounts, revocable HttpOnly sessions, origin checks, bounded uploads, and private database/model ports.
- Docker Compose, optional Caddy HTTPS, memory/CPU limits, backups, tests, and CI.

**Create an account** with a unique username and a password of at least 12 characters. Usernames are case insensitive. Save your credentials in a password manager. There is no email recovery. Each account has its own library, original files, and conversations.

**Upgrading an existing installation?** Choose **Sign in**, enter `owner` and use the existing `APP_PASSWORD`. Startup assigns the original library to this reserved account. Earlier sessions expire on upgrade. Other users can register independently. Anyone who knew the old shared password can still sign in as `owner` until you rotate it.

## Start on your computer or VPS

Install Docker Engine and the Compose plugin using the [official Ubuntu instructions](https://docs.docker.com/engine/install/ubuntu/). You do not need Go or Node on the VPS.

```sh
cd manualmate
sh scripts/setup.sh
# Open .env and save APP_PASSWORD in your password manager.
docker compose up -d --build
docker compose logs -f models app
```

Open **http://localhost:8080**, create an account or sign in as `owner` with `APP_PASSWORD`, then click **Add appliance**. For a first test, upload `examples/coffee-machine.txt` and ask “How do I enable quiet mode?” The sample is fictional.

The first start downloads the models. The `models` container exits successfully after downloading; that is normal. The app waits for it before starting. Imports are processed one at a time. Keep the ingestion page open to see the new chat appear, or return later and open the appliance.

For a remote VPS without a domain yet, use an SSH tunnel from your computer:

```sh
ssh -L 8080:127.0.0.1:8080 your-user@your-vps
```

Then open `http://localhost:8080` on your computer. The default app port binds only to VPS loopback.

## Run natively on Windows

No Docker, WSL, or virtualization is required. Install Go 1.26.10+ and run this from the project folder in PowerShell:

```powershell
.\scripts\setup-windows.ps1
```

The setup script installs portable PostgreSQL 16, pgvector, Poppler, and a CPU-only Ollama build from conda-forge, generates `.env` if absent, downloads the two models, and starts the app. It does not install system services or change your system PATH. Open `http://localhost:8080` and create an account or sign in as `owner` with `APP_PASSWORD` from `.env`.

After setup, use these commands:

```powershell
.\scripts\start-windows.ps1
.\scripts\stop-windows.ps1
```

The launcher remembers the dependency location in `data/windows/runtime.json`. If you already installed the portable dependencies elsewhere, pass `-RuntimeRoot 'C:\path\to\windows-native'` on the first start. That directory must contain `runtime\Library\bin\pg_ctl.exe`, `pdftotext.exe`, and `ollama.exe`. The current Windows workspace uses dependencies in `../../work/windows-native`.

The app listens on loopback port 8080, PostgreSQL on 54329, and Ollama on 11434. Logs, database files, and model files are under `data/windows`; originals are under `data/uploads`. These paths and `.env` are ignored by Git. Windows development does not have Docker's CPU/memory ceilings. To rebuild changed Go/frontend code, stop and start the app again. The Windows launcher uses local HTTP; use the Ubuntu deployment instructions for a public HTTPS server.

## Choose chat mode

In the self-hosted defaults, embeddings run locally with **all-minilm:22m** (384 dimensions). Its model download is about 46 MB. The default local chat model is **qwen2.5:0.5b-instruct-q4_K_M**, about 398 MB. Both default model families use Apache 2.0 licenses. Model file size is not runtime RAM usage. See [MiniLM](https://ollama.com/library/all-minilm:22m), [Qwen](https://ollama.com/library/qwen2.5:0.5b-instruct-q4_K_M), and the upstream [MiniLM model card](https://huggingface.co/sentence-transformers/all-MiniLM-L6-v2) and [Qwen model card](https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct).

### A. Fully local, no account or API credits

Leave `.env` as generated:

```dotenv
LLM_PROVIDER=ollama
CHAT_MODEL=qwen2.5:0.5b-instruct-q4_K_M
EMBED_MODEL=all-minilm:22m
```

```sh
docker compose up -d --build
```

The 0.5B model is a resource compromise. It may refuse answerable questions, return malformed JSON, or misinterpret passages. It is best for simple lookups in English manuals. CPU answers may take tens of seconds or longer. Source validation checks that references exist; it cannot prove that an answer is true.

### B. Hosted chat to free up VPS resources

Your working Groq integration is supported. Set these values in `.env`:

```dotenv
LLM_PROVIDER=groq
GROQ_API_KEY=your_key_here
LLM_API_MODEL=qwen/qwen3.8-27b
```

```sh
docker compose -f compose.yaml -f compose.hosted.yaml up -d --build
```

Use an account on Groq's free plan and check its actual model access and quotas in the console. Free API access is rate-limited, and availability changes. ManualMate does not upgrade a plan or switch to another model automatically. The app cannot enforce a provider's billing settings; keep billing disabled if you need a strict zero-cost account. [Groq models](https://console.groq.com/docs/models), [rate limits](https://console.groq.com/docs/rate-limits), [Qwen model license](https://huggingface.co/Qwen/Qwen3.8-27B).

OpenRouter is also supported:

```dotenv
LLM_PROVIDER=openrouter
LLM_API_KEY=your_openrouter_key
LLM_API_MODEL=an_available_open_source_model_id:free
```

Replace the model placeholder with an actual model from the [current free catalog](https://openrouter.ai/collections/free-models), checking its license. The app requires a `:free` ID; it deliberately does not use a router that might change the underlying model/license. At the time of building, OpenRouter documents 20 requests/minute and 50/day without a credit purchase. Treat this as a small-project option, not guaranteed production capacity. The hosted adapter uses ordinary chat completions and validates the JSON answer itself; use a model that can follow a JSON-output prompt.

Use `compose.hosted.yaml` only with `groq` or `openrouter`. It reduces Ollama's cap because only the embedding model is needed. No local chat model is pulled on a fresh hosted-mode installation. If switching back to local chat, omit the hosted override and run `docker compose up -d --build` again.

**Self-hosted Compose with hosted chat.** the provider receives the question, at most one preceding question for a short follow-up, and up to three retrieved passages. Original files, the full manual, and embeddings stay on your VPS. API keys remain server-side. The UI indicates whether chat is local or hosted. Rate-limit and provider errors appear in the chat; there is no paid or cross-provider fallback.

## Resource budget

| Running service | Local-chat memory ceiling | Hosted-chat memory ceiling |
| --- | ---: | ---: |
| Ollama | 1,280 MiB | 384 MiB |
| PostgreSQL + pgvector | 256 MiB | 256 MiB |
| Go app + PDF extraction | 192 MiB | 192 MiB |
| Caddy, if enabled | 64 MiB | 64 MiB |
| **Total ceilings with HTTPS** | **1,792 MiB** | **896 MiB** |

The temporary model-download container has a separate 128 MiB cap. These are configuration limits, **not measured usage or a guarantee that every workload fits**. Budget separately for Ubuntu, Docker, filesystem cache, build-time processes, and your other project. Compose limits apply at runtime; building the Go image is not covered by these limits. Build during quiet hours or build on another machine and transfer the image if RAM is tight.

Ollama runs one model/request at a time, uses one inference thread, a 2,048-token chat context, and unloads idle models after 30 seconds. Local containers have a combined CPU ceiling of 1.6 cores with Caddy. Hosted mode lowers that to 1.1 cores. Idle services use less. A busy model returns a retryable message instead of building an unbounded question queue.

Reserve several GB of SSD space for Docker images/layers, PostgreSQL, and model caches. The Ollama runtime image includes libraries and is much larger than the two model files. Uploads are limited to 100 appliances, 10 MB per PDF / 4 MB per TXT, 300 pages, and 2,000 passages per manual. Logs rotate at 2 × 5 MB per service. Backups accumulate until you move or remove them.

Check on the actual VPS:

```sh
docker stats --no-stream
free -h
df -h
docker system df
```

If a service is OOM-killed, inspect `docker compose ps -a` and logs. Prefer hosted chat or smaller manuals before increasing memory ceilings on this shared 4 GB server. Do not blindly run `docker system prune --volumes`; it can destroy this or your other project's data.

## Publish on Ubuntu with HTTPS

1. Point a domain's DNS A record at your VPS. Use an AAAA record only if IPv6 is configured.
2. Set `.env`:

```dotenv
DOMAIN=manualmate.your-domain.com
APP_ORIGIN=https://manualmate.your-domain.com
COOKIE_SECURE=true
```

3. Allow inbound TCP 80/443 in the VPS/provider firewall; keep SSH available. Do not publish 5432 or 11434. Docker port publishing may bypass ordinary UFW rules, so verify the provider firewall too. The supplied app bind is loopback-only; DB and Ollama have no host ports.
4. Start the HTTPS profile:

```sh
# Local chat
docker compose --profile public up -d --build

# OR hosted chat
docker compose -f compose.yaml -f compose.hosted.yaml --profile public up -d --build
```

Caddy obtains and renews the certificate. If your other project already owns ports 80/443, do **not** start this Caddy profile. Add a hostname to your existing reverse proxy and proxy it to `127.0.0.1:8080`. Preserve the public host and configure its request/read timeout to at least 180 seconds and upload limit to 11 MB. `APP_ORIGIN` must exactly match the browser's origin, including a nonstandard port if used.

To use an existing containerized proxy, join it to this Compose network and route to `app:8080`, or use an appropriate host-gateway configuration. `127.0.0.1` inside another container points at that container, not at your VPS host.

Use a strong owner password. `.env` contains secrets; keep permissions at `600` and never commit it. The setup script generates a URL-safe PostgreSQL password. If changing it manually, use URL-safe characters or encode it correctly in the connection string; changing `.env` alone does not rotate an existing PostgreSQL role's password.

## How the pipeline works

```mermaid
flowchart LR
  A[Add appliance + manual] --> B[Save file + queued appliance]
  B --> C[Extract text per page]
  C --> D[Overlapping passages]
  D --> E[Configured embeddings]
  E --> F[PostgreSQL + pgvector]
  F --> G[Commit ready state + first chat]
```

```mermaid
flowchart LR
  Q[Question in appliance chat] --> E[Query embedding]
  E --> V[Scoped cosine search]
  Q --> K[Scoped keyword search]
  V --> R[Merge rankings: top 3 passages]
  K --> R
  R --> L[Ollama or hosted chat]
  L --> C[Validate cited passage IDs]
  C --> H[Save answer + source snapshots]
```

Chunks never cross physical pages. Windows are at most 650 Unicode characters with about 90 characters of overlap, adjusted at word boundaries. TXT form-feed characters can separate pages; ordinary TXT files are one page. Retrieval combines exact cosine similarity and PostgreSQL full-text search using reciprocal rank fusion. The 0.20 vector candidate floor is a heuristic, not a confidence percentage. Keyword matches also qualify. The model is asked to abstain if passages do not answer the question.

Each retrieval query filters by `appliance_id` **before** ranking. There is no memory-heavy ANN index at this size. Embedding identity is stored per appliance; the worker reindexes originals when the configured model changes. The schema is fixed at 384 dimensions. Changing to a differently sized embedding model requires a database migration and rebuilding all vectors; changing just the chat model does not.

Short follow-ups beginning with phrases like “and” or “what about” include the previous user question. This is intentionally bounded conversational context, not a separate LLM rewrite step or unlimited history window. Explicit, self-contained questions work best.

## Developer guide

```text
cmd/manualmate/         startup, graceful shutdown, instance lock
internal/config/       environment validation
internal/domain/       shared data shapes
internal/httpapi/      routes, sessions, uploads, chat orchestration
internal/ingest/       durable single-worker indexing pipeline
internal/rag/          PDF/TXT extraction and page-aware chunking
internal/ai/           Ollama / Cloudflare embeddings and chat adapters
internal/store/        SQL persistence, hybrid retrieval, schema
internal/web/static/   vanilla HTML, CSS, JavaScript
deploy/                HTTPS reverse proxy
scripts/               setup and consistent backups
examples/              fictional manual for smoke testing
```

The browser is dependency-free. Go embeds the frontend, so rebuild/restart after changing static files. Source comments explain constraints and intent; behavior stays in small packages. SQL remains visible rather than hidden behind an ORM. Startup applies the base schema and idempotent SQL migrations in one transaction.

For native development, install Go 1.26.10+, PostgreSQL with pgvector, Ollama, and Poppler (`pdftotext`). Copy `.env.example` and generate secrets, then set `DATABASE_URL`, `UPLOAD_DIR`, and `OLLAMA_URL` for your local services. The native executable reads process environment, not `.env` itself. Docker Compose loads `.env` automatically.

```sh
export DATABASE_URL='postgres://manualmate:your_password@localhost:5432/manualmate?sslmode=disable'
export APP_PASSWORD='a-long-development-password'
export SESSION_SECRET='a-random-secret-with-at-least-32-characters'
export APP_ORIGIN='http://localhost:8080'
ollama pull all-minilm:22m
ollama pull qwen2.5:0.5b-instruct-q4_K_M
go run ./cmd/manualmate
```

Only one app instance may use a database at a time. A PostgreSQL advisory lock enforces this; it allows safe recovery of interrupted imports without coordinating multiple workers. Sessions expire after 12 hours. Sign-out revokes the session in PostgreSQL and clears the cookie. Changing APP_PASSWORD or SESSION_SECRET invalidates all sessions. Questions and answers are saved together only after generation succeeds. Requests canceled before the save do not leave orphaned user messages.

### Tests

```sh
go test ./...
go vet ./...
node --check internal/web/static/app.js
```

The unit tests cover page preservation, Unicode chunking, invalid text, embedding dimensions, provider contracts, local inference limits, source validation, sessions, origin checks, and private routes. Provider tests use a local mock HTTP server; they do not consume API credits.

To run the real database lifecycle/retrieval test, create an **isolated test database** with the vector extension available:

```sh
TEST_DATABASE_URL='postgres://user:password@localhost:5432/manualmate_test?sslmode=disable' go test ./internal/store -v
```

Without that variable, integration tests are explicitly skipped. To include the HTTP upload-to-chat test, use the same variable with `go test ./...`. GitHub Actions is configured to provision a pgvector service and run both tests. A verification record and browser smoke-test checklist are in `docs/TESTING.md`.

### API surface

All `/api` routes except registration and login require the session cookie. Every mutation also requires `Origin` matching `APP_ORIGIN`.

| Method | Path | Purpose |
| --- | --- | --- |
| POST | `/api/register`, `/api/login`, `/api/logout` | Personal account session |
| GET | `/api/status` | Database availability + configured chat mode |
| GET / POST | `/api/appliances` | Library / multipart upload |
| DELETE | `/api/appliances/{id}` | Remove manual, vectors, chats |
| POST | `/api/appliances/{id}/retry` | Retry failed ingestion |
| GET | `/api/appliances/{id}/manual` | Authenticated original file |
| GET / POST | `/api/appliances/{id}/chats` | List / create conversation |
| GET / POST | `/api/chats/{id}/messages` | History / ask with `{"question":"…"}` |
| GET | `/healthz` | Process liveness for Docker |

`/healthz` is liveness, not a guarantee that a model can answer. `/api/status` checks the database and reports configuration. Model errors surface during indexing or chat.

## Backup and restore

```sh
sh scripts/backup.sh
```

The script stops the app, dumps PostgreSQL, archives originals, copies the secret configuration, and starts the app again. PostgreSQL and Ollama remain running. Copy the backup off the VPS using encryption. Model files can be downloaded again and are intentionally not backed up. Preserve Caddy's certificate volumes separately if desired.

Restore into a **fresh deployment**, not over a running database:

1. Put the backup's `config.env` at `.env` (permissions `600`). Verify the domain/provider settings.
2. Build the app image and start only the database: `docker compose build app && docker compose up -d db`.
3. Once healthy, restore the database and uploads:

```sh
docker compose exec -T db pg_restore -U manualmate -d manualmate --no-owner < backups/YOUR_BACKUP/database.dump
docker compose run --rm --no-deps -T --user root --entrypoint sh app -c 'tar -xzf - -C /data && chown -R 10001:10001 /data/uploads' < backups/YOUR_BACKUP/uploads.tar.gz
docker compose up -d
```

Use the hosted override/public profile again as applicable. Database file paths assume the supplied `/data/uploads` layout. Never run `docker compose down -v` unless you intend to remove all saved data.

## Current boundaries

- English, text-based PDF and UTF-8 TXT. No OCR, images, diagrams, table reconstruction, encrypted PDFs, or web scraping. Large PDFs may need splitting on this VPS.
- Physical PDF page indexes may differ from printed page labels. Citations always use physical page numbers.
- Generation is not streamed; the UI shows progress while the request completes. Reloading a chat retrieves saved history, with the most recent 200 messages displayed. The conversation selector displays the 100 most recent chats.
- A small local model can hallucinate even with valid citations. Read the source, especially for maintenance or repair. There are no automatic appliance controls.
- Registration is open. Each account has its own 100-appliance limit. All accounts share database capacity and AI quotas.

See `docs/TESTING.md` for the verification record and deployment acceptance checklist.
