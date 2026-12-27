// Pages serves static assets. Only /api requests reach this function.
export async function onRequest({ request, env }) {
  let upstream;
  try {
    upstream = new URL(env.RENDER_API_ORIGIN);
    if (upstream.protocol !== "https:" || upstream.origin !== env.RENDER_API_ORIGIN) {
      throw new Error();
    }
  } catch {
    return Response.json({ error: "Configure RENDER_API_ORIGIN in Pages." }, { status: 503 });
  }

  const incoming = new URL(request.url);
  upstream.pathname = incoming.pathname;
  upstream.search = incoming.search;
  const headers = new Headers();
  for (const name of ["Origin", "Content-Type", "Range", "If-Range", "If-Modified-Since", "X-ManualMate-User"]) {
    if (request.headers.has(name)) headers.set(name, request.headers.get(name));
  }
  const session = (request.headers.get("Cookie") || "").split(";")
    .map(cookie => cookie.trim()).find(cookie => cookie.startsWith("manualmate_session="));
  if (session) headers.set("Cookie", session);

  try {
    return await fetch(upstream, {
      method: request.method,
      headers,
      body: request.body,
      redirect: "manual",
      cache: "no-store",
    });
  } catch {
    return Response.json({ error: "ManualMate could not reach Render. Try again shortly." }, { status: 502 });
  }
}
