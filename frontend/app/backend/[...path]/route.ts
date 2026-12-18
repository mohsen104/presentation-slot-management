import { NextRequest } from "next/server";

// Keep the browser on the same origin. Only application resources used by the UI are proxied.
const resources = /^(?:auth\/(?:login|register|logout|refresh)|me\/presentation-(?:bookings|waitlist)|presentation-(?:rounds|rooms|slots|bookings|waitlist)(?:\/[a-f0-9-]{36})?(?:\/(?:slots(?:\/generate)?|publish|bookings|waitlist|events|cancel|reschedule))?|notifications(?:\/read-all)?)$/;

type Context = { params: Promise<{ path: string[] }> };

async function proxy(request: NextRequest, { params }: Context) {
  const { path } = await params;
  const resource = path.join("/");
  if (!resources.test(resource)) return Response.json({ message: "Resource not found." }, { status: 404 });

  const base = (process.env.BACKEND_API_URL ?? "http://127.0.0.1:8000/api/v1").replace(/\/$/, "");
  const headers = new Headers({ Accept: "application/json" });
  for (const name of ["authorization", "content-type", "idempotency-key"]) {
    const value = request.headers.get(name);
    if (value) headers.set(name, value);
  }

  let body: string | undefined;
  if (request.body) {
    const reader = request.body.getReader();
    const decoder = new TextDecoder();
    let bytes = 0;
    body = "";
    try {
      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        bytes += value.byteLength;
        if (bytes > 65536) {
          await reader.cancel();
          return Response.json({ message: "Request body is too large." }, { status: 413 });
        }
        body += decoder.decode(value, { stream: true });
      }
      body += decoder.decode();
    } finally { reader.releaseLock(); }
  }

  try {
    const upstream = await fetch(base + "/" + resource + request.nextUrl.search, {
      method: request.method, headers, body, cache: "no-store", redirect: "manual",
      signal: AbortSignal.any([request.signal, AbortSignal.timeout(20000)]),
    });
    return new Response(upstream.body, {
      status: upstream.status,
      headers: { "Content-Type": upstream.headers.get("content-type") ?? "application/json", "Cache-Control": "no-store" },
    });
  } catch {
    return Response.json({ message: "The scheduling API is unavailable. Check that the backend is running." }, { status: 502 });
  }
}

export { proxy as GET, proxy as POST, proxy as DELETE, proxy as PATCH };
