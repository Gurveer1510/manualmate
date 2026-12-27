# Deploy ManualMate at manualmate.gurveer.work

Cloudflare Pages serves the frontend. Its small Function forwards `/api/*` to the Render Go service, including authenticated PDF range requests. The browser uses one HTTPS origin for login, chat and source links. Neon stores the original PDF/TXT bytes, vectors and chat history. Cloudflare Workers AI receives passage text and search queries for embeddings. Groq receives the question and retrieved passages for chat.

## 1. Prepare the accounts

Create a Neon Free project near the Render region. Copy the **direct** PostgreSQL connection string with the supplied TLS settings. Switch off connection pooling in Neon's Connect dialog. The import queue uses a session-level advisory lock while a job runs. Use a database role that can create the `vector` extension and tables. Select the Free plans for Cloudflare Workers and Groq. [Neon pgvector](https://neon.com/docs/extensions/pgvector) · [Cloudflare model](https://developers.cloudflare.com/workers-ai/models/bge-small-en-v1.5/) · [Groq model limits](https://console.groq.com/docs/rate-limits)

## 2. Create the Render backend

In Render, select **New → Blueprint**, connect the GitHub repo and choose the branch containing `render.yaml`. The blueprint provisions one Free Docker web service. Render supplies the port and TLS, and the image includes Poppler. Enter these values in Render when prompted.

| Render variable | Value |
| --- | --- |
| `DATABASE_URL` | Direct Neon URL from step 1 |
| `APP_PASSWORD` | Password for the reserved `owner` account, 12–72 bytes |
| `CLOUDFLARE_ACCOUNT_ID` | The account that will run Workers AI |
| `CLOUDFLARE_API_TOKEN` | Token scoped to that account with Workers AI permission to run inference (use Cloudflare's **Workers AI** API token template) |
| `GROQ_API_KEY` | Key from your Groq Free project |

Render generates `SESSION_SECRET`. Keep its value across redeployments to preserve signed sessions. The blueprint selects BGE Small for 384-dimensional embeddings and `openai/gpt-oss-20b` for chat. You can change `LLM_API_MODEL` to a model available to your Groq project.

After the first deployment, open the assigned Render URL with `/healthz` appended. Expect `{"status":"ok"}`. Copy the HTTPS origin displayed by Render for the next step.

## 3. Connect Cloudflare Pages and DNS

Create a **Pages** project with Git integration, select this repository and set the production branch to the branch containing these changes. Use these build settings.

| Pages setting | Value |
| --- | --- |
| Framework preset | None |
| Root directory | Repository root (leave blank) |
| Build command | `exit 0` |
| Build output directory | `internal/web/static` |
| Production variable `RENDER_API_ORIGIN` | Actual Render HTTPS origin, such as `https://manualmate-api-xxxx.onrender.com`, without a trailing slash or path |

Keep the project root at the repository root so Pages discovers `functions/api/[[path]].js`. Use a Functions compatibility date of 2025-09-01 or later. Deploy after setting the variable. All database and AI credentials belong on Render. [Pages Functions routing](https://developers.cloudflare.com/pages/functions/routing/)

In the Pages project open **Custom domains → Set up a custom domain** and add **manualmate.gurveer.work**. Follow the offered DNS setup. If DNS is managed elsewhere, add a CNAME named `manualmate` pointing to the project's actual `<project>.pages.dev` hostname at your authoritative DNS provider. Wait for the domain and its certificate to become active. The blueprint sets `APP_ORIGIN` to the custom domain, so use that hostname to sign in. [Pages custom domains](https://developers.cloudflare.com/pages/configuration/custom-domains/)

## 4. Verify the deployed flow

1. Visit `https://manualmate.gurveer.work/api/status` in a signed-out browser. A JSON 401 confirms the Pages Function reaches the private API.
2. Create an account and upload the bundled `examples/coffee-machine.txt`. When it is ready, ask “How do I enable quiet mode?” Open the cited original.
3. Upload a text-based PDF, ask a question about a later page, and open the page link. Restart the Render service, reload the chat, and reopen the same link. Both the bytes and the conversation should survive.

**Cost and access.** A small demo can run for ₹0 within all providers' free allowances. Render Free sleeps after 15 minutes without inbound traffic. The first API request may take about a minute to wake it. A Pages Function invocation counts against the Workers allowance. Database storage includes originals, passages, vectors and messages. Check usage in each account. Visitors can create their own accounts. Sign in as `owner` with `APP_PASSWORD` to access any pre-upgrade uploads and chats. All accounts share the hosting and AI allowances. [Render Free](https://render.com/docs/free) · [Neon plans](https://neon.com/docs/introduction/plans) · [Workers AI allowance](https://developers.cloudflare.com/workers-ai/platform/pricing/)

## Move an existing Compose library

For a fresh demo, upload directly after deployment. To keep existing chats and page links, back up your database and upload volume first. On the original host, check out this version and run the following during a maintenance window while the original volume is available.

```sh
docker compose build app
docker compose stop app
docker compose run --rm --no-deps app migrate-originals
docker compose exec -T db pg_dump -U manualmate -d manualmate -Fc > manualmate-cloud.dump
```

The migration copies each original into the database and keeps the old files. It can resume after an interruption. Resolve any missing-file errors before taking the dump. Restore into an **empty** Neon database before connecting Render, using a compatible PostgreSQL client and the direct connection URL from step 1.

```sh
pg_restore --no-owner --no-acl --exit-on-error --dbname="$DATABASE_URL" manualmate-cloud.dump
```

On startup the worker reindexes manuals whose stored embedding model differs from the configured model. It retains appliance IDs and chats and replaces the old vectors when each import finishes. Reindexing consumes Workers AI allowance. If a job hits a quota, use **Retry** after the quota resets.
