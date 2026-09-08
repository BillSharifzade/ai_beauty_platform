import { NextRequest, NextResponse } from "next/server";

/*
 * The browser only ever talks to this route. It hides where the API actually
 * lives, keeps the session cookie httpOnly, and means no internal endpoint is
 * reachable from a page.
 *
 * It does not hide request bodies from the person making them: their own
 * browser sends them, and DevTools shows them. That is not what a BFF is for.
 */

const BACKEND_URL = process.env.BACKEND_URL ?? "http://localhost:8520";

const TIMEOUT_MS = 60_000;

async function proxy(request: NextRequest, path: string[]) {
  const target = `${BACKEND_URL}/${path.join("/")}${request.nextUrl.search}`;

  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), TIMEOUT_MS);

  const headers = new Headers();

  // A CSV upload is not JSON. Pass the caller's type through rather than
  // forcing one, or the import arrives as an unparseable body.
  headers.set(
    "Content-Type",
    request.headers.get("content-type") ?? "application/json",
  );

  const cookie = request.headers.get("cookie");
  if (cookie) headers.set("cookie", cookie);

  const method = request.method;
  const hasBody = method !== "GET" && method !== "HEAD" && method !== "DELETE";

  try {
    // Bytes, not text. A photograph or a voice note is not valid UTF-8, and
    // decoding it to a string replaces every byte the decoder does not
    // recognise with U+FFFD — the file arrives at the backend structurally
    // intact and internally shredded, which the model then reports as an
    // unsupported image or corrupted audio.
    const response = await fetch(target, {
      method,
      headers,
      body: hasBody ? await request.arrayBuffer() : undefined,
      signal: controller.signal,
      cache: "no-store",
      redirect: "manual",
    });

    // Bytes on the way back too, for the same reason: decoding to a string
    // would shred any response that is not UTF-8 text.
    const buf = await response.arrayBuffer();

    const out = new NextResponse(buf, {
      status: response.status,
      headers: {
        // The backend's own type, not ours. Overwriting it labelled every
        // response JSON, including the ones that are not.
        "Content-Type":
          response.headers.get("content-type") ?? "application/json; charset=utf-8",
      },
    });

    const setCookie = response.headers.getSetCookie?.() ?? [];
    for (const value of setCookie) {
      out.headers.append("set-cookie", value);
    }

    return out;
  } catch (error) {
    const aborted = error instanceof Error && error.name === "AbortError";

    return NextResponse.json(
      {
        error: aborted
          ? "Сервис не ответил вовремя"
          : "Не удалось связаться с сервисом",
        code: "UNAVAILABLE",
      },
      { status: 503 },
    );
  } finally {
    clearTimeout(timeout);
  }
}

type Context = { params: Promise<{ path: string[] }> };

async function handle(request: NextRequest, context: Context) {
  const { path } = await context.params;
  return proxy(request, path);
}

export const GET = handle;
export const POST = handle;
export const PUT = handle;
export const PATCH = handle;
export const DELETE = handle;
