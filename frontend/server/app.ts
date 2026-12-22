// Hono BFF — port 19 app/api/**/route.ts (Next.js) ke Hono.
// Dipakai dua mode:
// - Lokal: bun run server/index.ts (port 3001, di-proxy vite.config.ts)
// - Vercel: api/index.ts (Functions, Node runtime — tanpa API Bun)
import { Hono, type Context } from "hono";
import { deleteCookie, getCookie, setCookie } from "hono/cookie";
import {
  applyBackendAuthCookies,
  callBackendAsUser,
  forgetAccess,
  readSetCookie,
} from "./lib/backend-auth";
import {
  REFRESH_COOKIE_NAME,
  SESSION_MAX_AGE_SECONDS,
  clearSession,
  createSession,
  verifySession,
} from "./lib/session";
import { getAppBaseUrl, getBackendBaseUrl, getCookieDomain, isProduction } from "./lib/env";

export const app = new Hono().basePath("/api");

// Exception tak tertangkap: log agar terlihat di runtime logs, balas JSON.
app.onError((err, c) => {
  console.error(`[bff] unhandled ${c.req.method} ${c.req.path}:`, err);
  return c.json({ error: "Internal server error" }, 500);
});

// ---------- helper: proxy generik ----------
async function proxy(
  c: Context,
  path: string,
  init?: { method?: "GET" | "POST" | "PUT" | "DELETE"; body?: unknown },
) {
  const result = await callBackendAsUser(c, path, init);
  applyBackendAuthCookies(c, result);
  if (result.status !== 401 && result.rotatedRefreshToken) {
    // Sliding sesi frontend: backend merotasi refresh → perpanjang
    // el-learning-session juga agar keduanya kedaluwarsa bersamaan.
    // Sebelumnya sesi frontend mati duluan setelah 3 hari walau backend
    // masih valid (terasa "tiba-tiba logout").
    const sess = verifySession(c);
    if (sess) createSession(c, sess);
  }
  if (result.status >= 500) {
    console.error(`[bff] ${path} -> ${result.status}`, JSON.stringify(result.body)?.slice(0, 300));
  }
  return c.json(result.body, result.status as 200);
}

/** Body JSON, atau null bila bukan objek JSON yang sah. */
async function jsonBody(c: Context): Promise<Record<string, unknown> | null> {
  const body: unknown = await c.req.json().catch(() => null);
  return body !== null && typeof body === "object" && !Array.isArray(body)
    ? (body as Record<string, unknown>)
    : null;
}

async function proxyJson(c: Context, path: string, method: "POST" | "PUT") {
  const body = await jsonBody(c);
  if (!body) return c.json({ error: "Invalid JSON body" }, 400);
  return proxy(c, path, { method, body });
}

// ---------- assignments ----------
app.get("/assignments", (c) => proxy(c, "/v1/assignments", { method: "GET" }));

app.post("/assignments/complete", async (c) => {
  const body = await jsonBody(c);
  if (!body) return c.json({ error: "Invalid JSON body" }, 400);
  if (!body.assignment_id) {
    return c.json({ error: "assignment_id is required" }, 400);
  }
  return proxy(c, "/v1/assignments/complete", {
    method: "POST",
    body: { assignment_id: body.assignment_id },
  });
});

// ---------- courses ----------
app.get("/courses", (c) => proxy(c, "/v1/courses", { method: "GET" }));

// ---------- user ----------
app.get("/user", (c) => proxy(c, "/v1/user", { method: "GET" }));

app.put("/user", (c) => proxyJson(c, "/v1/user", "PUT"));

app.post("/user/google/disconnect", (c) =>
  proxy(c, "/v1/user/google/disconnect", { method: "POST" }),
);

app.post("/user/telegram/verify-code", (c) =>
  proxy(c, "/v1/user/telegram/verify-code", { method: "POST" }),
);

// ---------- calendar ----------
app.get("/test-calendar", (c) => {
  const query = new URLSearchParams();
  if (c.req.query("force") === "true") query.set("force", "true");
  const sort = c.req.query("sort");
  if (sort) query.set("sort", sort);
  const path = query.size
    ? `/v1/calendar/preview?${query.toString()}`
    : "/v1/calendar/preview";
  return proxy(c, path, { method: "GET" });
});

app.post("/test-calendar", (c) => proxyJson(c, "/v1/calendar/test", "POST"));

// ---------- telegram ----------
app.post("/telegram/test-briefing", (c) =>
  proxy(c, "/v1/telegram/test-briefing", { method: "POST" }),
);

app.post("/telegram/test-reminder", (c) =>
  proxy(c, "/v1/telegram/test-reminder", { method: "POST" }),
);

// ---------- auth: google ----------
// Beda domain (frontend vercel.app, backend railway.app) fix:
// Backend set-cookie di domain backend tidak akan terbawa ke frontend.
// Jadi login & callback di-proxy via BFF agar cookie di-set di domain frontend.
// Lihat: handler.go:347 setCookie domain=COOKIE_DOMAIN -> butuh proxy.

const authCookieAttrs = (maxAge: number) => ({
  httpOnly: true,
  path: "/",
  secure: isProduction(),
  sameSite: "lax" as const,
  maxAge,
  ...(getCookieDomain() ? { domain: getCookieDomain() } : {}),
});

/** Backend tak terjangkau saat navigasi penuh: tampilkan pesan, bukan JSON. */
function loginFailed(c: Context, error: unknown) {
  console.error("[auth] backend unreachable:", error);
  return c.redirect(`${getAppBaseUrl()}/login?reason=server_unreachable`, 302);
}

app.get("/auth/google/login", async (c) => {
  // Sudah punya sesi? Lewati OAuth — langsung ke dashboard.
  // Menutup jalur navigasi langsung (bookmark, back-button) yang tidak
  // lewat cek client-side di halaman login.
  if (verifySession(c) !== null) {
    return c.redirect(`${getAppBaseUrl()}/dashboard`, 302);
  }
  const backendUrl = `${getBackendBaseUrl()}/v1/auth/google/login`;
  let res: Response;
  try {
    res = await fetch(backendUrl, {
      method: "GET",
      redirect: "manual",
      headers: {
        "User-Agent": c.req.header("user-agent") || "ressist-frontend",
        "X-Forwarded-For": c.req.header("x-forwarded-for") || "",
      },
    });
  } catch (error) {
    return loginFailed(c, error);
  }

  // Forward oauth_state cookie dari backend ke domain frontend
  const state = readSetCookie(res.headers, "oauth_state");
  if (state) setCookie(c, "oauth_state", state, authCookieAttrs(600));

  const location = res.headers.get("location");
  if (location) {
    return c.redirect(location, 302);
  }
  // fallback: biarkan browser redirect langsung ke backend
  return c.redirect(backendUrl, 302);
});

app.get("/auth/google/callback", async (c) => {
  const target = new URL(`${getBackendBaseUrl()}/v1/auth/google/callback`);
  const incoming = new URL(c.req.url);
  incoming.searchParams.forEach((value, key) => {
    target.searchParams.append(key, value);
  });

  // Forward cookies (oauth_state) dari frontend ke backend
  const cookieHeader = c.req.header("cookie") ?? "";
  let res: Response;
  try {
    res = await fetch(target.toString(), {
      method: "GET",
      redirect: "manual",
      headers: {
        Cookie: cookieHeader,
        "User-Agent": c.req.header("user-agent") || "ressist-frontend",
        "X-Forwarded-For": c.req.header("x-forwarded-for") || "",
      },
    });
  } catch (error) {
    return loginFailed(c, error);
  }

  // Capture refresh_token yang di-set backend, lalu set ulang di domain frontend
  const refreshToken = readSetCookie(res.headers, REFRESH_COOKIE_NAME);
  if (refreshToken) {
    setCookie(c, REFRESH_COOKIE_NAME, refreshToken, authCookieAttrs(SESSION_MAX_AGE_SECONDS));
  }
  // State sekali pakai: apa pun hasilnya, login berikutnya membuat yang baru.
  const domain = getCookieDomain();
  deleteCookie(c, "oauth_state", { path: "/", ...(domain ? { domain } : {}) });

  const location = res.headers.get("location");
  if (location) {
    if (location.includes("state_mismatch")) {
      // Jangan log nilainya: header cookie memuat token sesi.
      console.error(`[auth/callback] state_mismatch: state cookie ${getCookie(c, "oauth_state") ? "present" : "missing"}`);
    }
    return c.redirect(location, 302);
  }

  // fallback kalau backend tidak redirect (mis. error json)
  try {
    const body = (await res.text()) as string;
    if (body) return c.html(body, res.status as 200);
  } catch {
    // ignore
  }
  return c.redirect(`${getAppBaseUrl()}/login`, 302);
});

// Alias lama /api/auth/google -> login
app.get("/auth/google", (c) => c.redirect("/api/auth/google/login", 302));

// Stub: login/register password tidak ada (OAuth-only)
app.get("/auth/login", (c) => c.redirect("/api/auth/google/login", 302));
app.post("/auth/login", (c) =>
  c.json({ error: "Use Google OAuth login instead" }, 400),
);
app.post("/auth/register", (c) =>
  c.json({ error: "Registration is handled through Google OAuth only" }, 400),
);

// ---------- auth: logout ----------
async function revokeBackendSession(c: Context) {
  const refreshToken = getCookie(c, REFRESH_COOKIE_NAME);
  if (!refreshToken) return;
  forgetAccess(refreshToken);
  try {
    await fetch(`${getBackendBaseUrl()}/v1/auth/logout`, {
      method: "POST",
      headers: { Cookie: `${REFRESH_COOKIE_NAME}=${refreshToken}` },
    });
  } catch {
    // best effort
  }
}

app.get("/auth/logout", async (c) => {
  await revokeBackendSession(c);
  clearSession(c);
  return c.redirect(`${getAppBaseUrl()}/login`, 302);
});

app.post("/auth/logout", async (c) => {
  await revokeBackendSession(c);
  clearSession(c);
  return c.json({ success: true, message: "Logged out successfully" });
});

// ---------- auth: status ----------
// Cek ringan khusus UI (navbar, halaman login): hanya verifikasi cookie sesi
// frontend, TANPA memanggil backend (tanpa rotasi refresh, tanpa beban DB).
// Selalu 200 agar client tidak perlu membedakan 401 vs network error.
app.get("/auth/status", (c) => {
  return c.json({ authenticated: verifySession(c) !== null });
});

// ---------- auth: backend sync ( dipakai Login ?auth=success ) ----------
app.post("/auth/backend/sync", async (c) => {
  // Refresh, dedupe, cache, dan bedanya "sesi mati" vs "backend sibuk"
  // ditangani callBackendAsUser; hanya 401 yang menghapus cookie.
  const result = await callBackendAsUser(c, "/v1/auth/me");
  applyBackendAuthCookies(c, result);
  if (result.status !== 200) {
    return c.json({ error: "failed to sync backend session" }, result.status as 401);
  }
  const me = result.body as { id?: string; email?: string } | null;
  if (!me?.id) return c.json({ error: "backend user profile is invalid" }, 502);

  createSession(c, { userId: me.id, email: me.email || "" });
  return c.json({ success: true });
});

// ---------- auth: LMS sync latar (dipicu Login setelah navigate, tanpa await) ----------
// Dipisah dari /auth/backend/sync agar login → dashboard instan.
// Response mengikuti /v1/auth/sync: { synced, newAssignmentsCount, newAssignments }.
app.post("/auth/backend/sync-lms", (c) =>
  proxy(c, "/v1/auth/sync", { method: "POST" }),
);

// ---------- api keys (manage via website, JWT only) ----------
app.get("/api-keys", (c) => proxy(c, "/v1/api-keys", { method: "GET" }));
app.post("/api-keys", (c) => proxyJson(c, "/v1/api-keys", "POST"));
app.delete("/api-keys/:id", (c) =>
  proxy(c, `/v1/api-keys/${encodeURIComponent(c.req.param("id"))}`, { method: "DELETE" }),
);

export default app;
