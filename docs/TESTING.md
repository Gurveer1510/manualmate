# Verification and acceptance

## Build verification record

Verified during implementation:

- All Go tests and `go vet ./...` passed with Go 1.26.10. An earlier Windows Go 1.26.0 rerun crashed during runtime initialization; the project now pins the patched toolchain.
- Docker Compose configuration validation passed for local and hosted/public configurations. All pinned container image tags were found in the official registry.
- Database lifecycle and upload-to-chat integration tests passed against PGlite's PostgreSQL build with pgvector. This included actual SQL storage/retrieval, ingestion, first-chat creation, source persistence, original-file access, and deletion. Model HTTP responses were test doubles.
- PGlite tests used `default_query_exec_mode=simple_protocol` because its connection multiplexer shares prepared statement state. Production uses pgx's ordinary prepared-query mode against native PostgreSQL.
- Browser checks with a mock API passed for sign-in, desktop/mobile layouts, appliance upload, processing-to-chat transition, question submission, expandable source cards, and creating another conversation.
- `chat-preview.png` is a browser screenshot with sample data and a mock answer. It is not evidence of real-model answer quality.

Not verified here: the complete Docker stack (the local Docker engine was unavailable), real Ollama/hosted inference, live PDF extraction, backup/restore on Ubuntu, and actual VPS memory/latency. Run the checklist below before exposing the deployment. Container memory ceilings are configured limits, not benchmarks.

## Automated checks

The Render and Pages update was tested with native PostgreSQL 16, pgvector and Poppler. The integration suite covers filesystem and database uploads, migration of an existing original, indexing with mocked Workers AI and Groq responses, reindexing after a model change, and a citation on page two of a PDF. Set `TEST_DATABASE_URL` to a disposable PostgreSQL database and put `pdftotext` on PATH to include the PDF case.

A local check with the compiled Pages Function in workerd also exercised sign-in, rejected origins, multipart upload, chat, backend restart, PDF range reads and sign-out. For live provider and custom-domain checks, follow the [deployment guide](render-pages.md).

Run `go test ./...`, `go vet ./...`, and `node --check internal/web/static/app.js`.

Unit tests use fake model HTTP responses. They validate requests, decoding, limits, and source mapping; they do not measure answer quality. `TestDatabaseLifecycle` and `TestApplianceUploadToChat` require `TEST_DATABASE_URL` and otherwise report a skip. CI supplies a native pgvector database; its first run has not been observed here.

## Browser / deployment checklist

1. Sign in; a wrong password is rejected. Unauthenticated manual URLs return 401.
2. Add an appliance with `examples/coffee-machine.txt`. See queued/processing state and automatic transition into a new, empty chat.
3. Ask “How do I enable quiet mode?” Expect a source mentioning three seconds and a source card for page 1.
4. Ask “How do I change the display brightness?” Expect the Display button and the original source text.
5. Ask “What is the Wi-Fi password?” Expect abstention; no invented instructions or citation.
6. Add a second manual with different instructions and ask the same question. Sources must belong only to the selected appliance.
7. Start a new conversation. The old one stays in the selector. Reload the page and verify persistence.
8. Test a multipage text PDF; the source's `#page=` should open the correct physical page.
9. Upload an image-only or locked PDF. Expect an actionable failure and retry control.
10. Restart the app while indexing. The job should resume from the beginning and create only one initial chat.
11. Remove an appliance; its file, vectors, and chats should disappear.
12. Test at mobile width, keyboard-only navigation, and with reduced motion enabled.
13. On the VPS, check `docker stats --no-stream` while indexing and generating. Test with your other project under its normal load.
14. In hosted mode, test an invalid API key and a rate-limited response. The UI should retain the question for retry. No provider fallback should occur.
15. Back up, restore into a fresh database/volume, and verify both history and source downloads.

## Provider evaluation

Use a small set of questions whose answers you know. Record supported answers, correct abstentions, wrong sources, and latency separately. Model confidence is not exposed because cosine similarity and valid source IDs do not establish factual correctness. Do not increase thresholds based on one example.
