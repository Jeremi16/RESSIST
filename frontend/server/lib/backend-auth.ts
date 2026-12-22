// Port lib/backend-auth.ts (next/headers cookies()/headers() -> hono Context).
// Alur: refresh_token (httpOnly cookie) -> POST BACKEND/v1/auth/refresh
// -> Bearer access_token -> fetch BACKEND/v1/... (+ rotasi refresh_token).
import { getCookie, setCookie } from "hono/cookie";
import type { Context } from "hono";
import { COOKIE_NAME, REFRESH_COOKIE_NAME, SESSION_MAX_AGE_SECONDS, clearSession } from "./session";
import { getBackendBaseUrl, getCookieDomain, isProduction } from "./env";

export interface BackendAuthCallResult {
  status: number;
  body: unknown;
  rotatedRefreshToken?: string;
}

/** Nilai mentah cookie `name` dari semua header Set-Cookie backend. */
export function readSetCookie(headers: Headers, name: string): string | undefined {
  // WAJIB baca semuanya: backend bisa mengirim beberapa Set-Cookie dan token
  // hasil rotasi hilang (= sesi mati saat grace habis) kalau hanya baca satu.
  for (const line of headers.getSetCookie()) {
    const pair = line.split(";", 1)[0];
    const eq = pair.indexOf("=");
    if (pair.slice(0, eq).trim() === name) return pair.slice(eq + 1).trim() || undefined;
  }
  return undefined;
}

/** Terapkan rotasi/hapus cookie auth backend ke response Hono. */
export function applyBackendAuthCookies(
  c: Context,
  result: Pick<BackendAuthCallResult, "status" | "rotatedRefreshToken">,
): void {
  const domain = getCookieDomain();

  if (result.status === 401) {
    // Mirror lib/backend-auth.ts: sesi dianggap invalid saat backend 401.
    clearSession(c);
    return;
  }

  if (!result.rotatedRefreshToken) return;

  setCookie(c, REFRESH_COOKIE_NAME, result.rotatedRefreshToken, {
    httpOnly: true,
    path: "/",
    secure: isProduction(),
    sameSite: "lax",
    maxAge: SESSION_MAX_AGE_SECONDS,
    ...(domain ? { domain } : {}),
  });
}

// Deduplikasi refresh concurrent per refresh_token (port Map di backend-auth.ts)
type RefreshSuccess = { accessToken: string; rotatedRefreshToken?: string };
// unauthorized=true HANYA saat backend balas 401 (token invalid/expired/
// reuse = sesi benar-benar mati). unauthorized=false = transient
// (429/5xx/network) — sesi HARUS dipertahankan, jangan hapus cookie.
type RefreshFailure = { unauthorized: boolean; status: number };

const refreshPromises = new Map<
  string,
  Promise<RefreshSuccess | RefreshFailure>
>();

// Cache access token per refresh_token agar BFF tidak me-refresh ke backend
// di setiap /api/* (sebelumnya tiap request = 1 rotasi = rawan race).
// Diisi juga di bawah token HASIL rotasi, karena cookie browser berganti ke
// token baru setelah rotasi — tanpa ini cache tidak pernah hit dua kali.
// TTL 50 menit < access TTL backend (60 menit) agar tidak pernah pakai token basi.
const ACCESS_CACHE_TTL_MS = 50 * 60 * 1000;
const accessCache = new Map<
  string,
  { accessToken: string; rotatedRefreshToken?: string; exp: number }
>();

function getCachedAccess(
  refreshToken: string,
): { accessToken: string; rotatedRefreshToken?: string } | null {
  const hit = accessCache.get(refreshToken);
  if (!hit) return null;
  if (hit.exp <= Date.now()) {
    accessCache.delete(refreshToken);
    return null;
  }
  return { accessToken: hit.accessToken, rotatedRefreshToken: hit.rotatedRefreshToken };
}

function putCachedAccess(
  keys: string[],
  value: { accessToken: string; rotatedRefreshToken?: string },
): void {
  if (accessCache.size > 2000) {
    const now = Date.now();
    for (const [k, v] of accessCache) {
      if (v.exp <= now) accessCache.delete(k);
    }
    if (accessCache.size > 2000) accessCache.clear();
  }
  const exp = Date.now() + ACCESS_CACHE_TTL_MS;
  for (const k of keys) {
    accessCache.set(k, { ...value, exp });
  }
}

/** Lupakan access token milik sesi ini (logout, atau ditolak backend). */
export function forgetAccess(refreshToken: string): void {
  const accessToken = accessCache.get(refreshToken)?.accessToken;
  refreshPromises.delete(refreshToken);
  accessCache.delete(refreshToken);
  // Entri yang sama juga tersimpan di bawah token sebelum/sesudah rotasi.
  for (const [key, value] of accessCache) {
    if (value.accessToken === accessToken) {
      accessCache.delete(key);
      refreshPromises.delete(key);
    }
  }
}

async function refreshAccessToken(
  c: Context,
  refreshToken: string | undefined,
): Promise<RefreshSuccess | RefreshFailure> {
  if (!refreshToken) {
    console.warn("[refreshAccessToken] No refresh_token cookie found");
    return { unauthorized: true, status: 401 };
  }

  const cached = getCachedAccess(refreshToken);
  if (cached) return cached;

  if (refreshPromises.has(refreshToken)) {
    return refreshPromises.get(refreshToken)!;
  }

  const promise = (async (): Promise<RefreshSuccess | RefreshFailure> => {
    try {
      const response = await fetch(`${getBackendBaseUrl()}/v1/auth/refresh`, {
        method: "POST",
        headers: {
          Cookie: `${REFRESH_COOKIE_NAME}=${refreshToken}`,
          "User-Agent": c.req.header("user-agent") || "ressist-frontend",
          "X-Forwarded-For": c.req.header("x-forwarded-for") || "",
        },
      });

      if (response.status === 401) {
        console.error(`[refreshAccessToken] Backend rejected session (401)`);
        return { unauthorized: true, status: 401 };
      }
      if (!response.ok) {
        // Transient (429 rate-limit / 5xx): JANGAN anggap sesi mati.
        console.error(`[refreshAccessToken] Transient failure: status ${response.status}`);
        // 5xx backend dipetakan ke 502 agar beda dari error BFF sendiri (500).
        return { unauthorized: false, status: response.status >= 500 ? 502 : response.status };
      }

      const payload = (await response.json()) as { access_token?: string };
      if (!payload.access_token) {
        console.error(`[refreshAccessToken] 200 without access_token (shape drift)`);
        return { unauthorized: false, status: 502 };
      }

      const result: RefreshSuccess = {
        accessToken: payload.access_token,
        rotatedRefreshToken: readSetCookie(response.headers, REFRESH_COOKIE_NAME),
      };
      // Index di bawah token lama DAN token baru (kalau rotasi) agar request
      // berikut (yang bawa cookie baru) tetap hit cache.
      putCachedAccess(
        result.rotatedRefreshToken
          ? [refreshToken, result.rotatedRefreshToken]
          : [refreshToken],
        result,
      );
      return result;
    } catch (error) {
      // Network error / backend down: transient, sesi dipertahankan.
      console.error("Refresh token error:", error);
      return { unauthorized: false, status: 502 };
    } finally {
      setTimeout(() => {
        refreshPromises.delete(refreshToken);
      }, 5000);
    }
  })();

  refreshPromises.set(refreshToken, promise);
  return promise;
}

function refreshFailed(failure: RefreshFailure): BackendAuthCallResult {
  // Sesi benar-benar mati (backend 401): hapus cookie via pemanggil.
  if (failure.unauthorized) return { status: 401, body: { error: "Unauthorized" } };
  // Transient (429/5xx/network): teruskan status asli agar UI tampil
  // "coba lagi", BUKAN auto-logout. applyBackendAuthCookies hanya
  // menghapus cookie saat 401, jadi sesi tetap utuh.
  return { status: failure.status, body: { error: "Upstream error" } };
}

export async function callBackendAsUser(
  c: Context,
  path: string,
  init: {
    method?: "GET" | "POST" | "PUT" | "DELETE";
    body?: unknown;
  } = {},
): Promise<BackendAuthCallResult> {
  const cookieToken = getCookie(c, REFRESH_COOKIE_NAME);
  const fromCache = !!cookieToken && getCachedAccess(cookieToken) !== null;
  let refreshed = await refreshAccessToken(c, cookieToken);
  if (!("accessToken" in refreshed)) return refreshFailed(refreshed);

  const send = (accessToken: string) =>
    fetch(`${getBackendBaseUrl()}${path}`, {
      method: init.method || "GET",
      headers: {
        Authorization: `Bearer ${accessToken}`,
        "Content-Type": "application/json",
      },
      ...(init.body !== undefined ? { body: JSON.stringify(init.body) } : {}),
    });

  let response: Response;
  try {
    response = await send(refreshed.accessToken);
    if (response.status === 401 && fromCache && cookieToken) {
      // Access token di cache sudah tidak laku (mis. secret dirotasi), tapi
      // refresh token bisa saja masih sah: coba sekali lagi sebelum 401
      // menghapus sesi. Pakai token hasil rotasi, bukan yang lama: memakai
      // ulang token lama dianggap pencurian oleh backend.
      const latest = refreshed.rotatedRefreshToken ?? cookieToken;
      forgetAccess(cookieToken);
      refreshed = await refreshAccessToken(c, latest);
      if (!("accessToken" in refreshed)) return refreshFailed(refreshed);
      response = await send(refreshed.accessToken);
    }
  } catch (error) {
    // Backend tak terjangkau: transient, sesi dipertahankan. Token hasil
    // rotasi tetap diteruskan agar browser tidak tertinggal di token lama.
    console.error(`[bff] ${path} unreachable:`, error);
    return {
      status: 502,
      body: { error: "Upstream error" },
      rotatedRefreshToken:
        "accessToken" in refreshed ? refreshed.rotatedRefreshToken : undefined,
    };
  }

  let parsedBody: unknown = null;
  try {
    parsedBody = await response.json();
  } catch {
    parsedBody = null;
  }

  return {
    status: response.status,
    body: parsedBody,
    rotatedRefreshToken: refreshed.rotatedRefreshToken,
  };
}
