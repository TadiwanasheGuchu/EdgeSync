import type { NextRequest } from "next/server";

type Params = { params: Promise<{ segments: string[] }> };

async function forward(request: NextRequest, context: Params) {
  const { segments } = await context.params;
  if (segments[0] !== "tenants" || segments.length < 3 ||
      !segments.every((segment) => /^[a-zA-Z0-9-]{1,64}$/.test(segment))) {
    return Response.json({ code: "invalid_request" }, { status: 400 });
  }
  const authorization = request.headers.get("Authorization");
  if (!authorization?.startsWith("Bearer ") || authorization.length > 16384) {
    return Response.json({ code: "invalid_credentials" }, { status: 401 });
  }
  let payload: Uint8Array<ArrayBuffer> | undefined;
  if (request.body) {
    const reader = request.body.getReader();
    const limit = 32768;
    payload = new Uint8Array(limit);
    let size = 0;
    for (;;) {
      const part = await reader.read();
      if (part.done) break;
      if (size + part.value.length > limit) {
        await reader.cancel();
        return Response.json({ code: "limit_exceeded" }, { status: 413 });
      }
      payload.set(part.value, size);
      size += part.value.length;
    }
    payload = payload.subarray(0, size);
  }
  const upstream = new URL(`/v1/admin/${segments.join("/")}`, process.env.EDGESYNC_API_URL ?? "http://127.0.0.1:8086");
  upstream.search = request.nextUrl.search;
  try {
    const response = await fetch(upstream, {
      method: request.method,
      headers: { Authorization: authorization, ...(payload ? { "Content-Type": "application/json" } : {}) },
      body: payload,
      cache: "no-store",
      redirect: "error",
      signal: AbortSignal.any([request.signal, AbortSignal.timeout(17000)]),
    });
    return new Response(response.body, {
      status: response.status,
      headers: { "Content-Type": "application/json", "Cache-Control": "no-store" },
    });
  } catch {
    return Response.json({ code: "api_unavailable" }, { status: 503 });
  }
}

export const GET = forward;
export const POST = forward;
export const PUT = forward;
