import { afterEach, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { Hono } from "hono";
import { getAppBaseUrl, getBackendBaseUrl, getCookieDomain, isProduction } from "../server/lib/env";
import { createSession, SESSION_MAX_AGE_SECONDS } from "../server/lib/session";
import { authMiddleware, isPublicPath } from "../server/middleware/auth";

const saved = { ...process.env };
afterEach(() => {
  for (const key of Object.keys(process.env)) if (!(key in saved)) delete process.env[key];
  Object.assign(process.env, saved);
});

test("base URLs: priority, trimming, defaults", () => {
  for (const [read, names, fallback] of [
    [getBackendBaseUrl, ["BACKEND_API_URL", "VITE_API_URL", "NEXT_PUBLIC_API_URL"], "http://localhost:8080"],
    [getAppBaseUrl, ["APP_URL", "VITE_APP_URL", "NEXT_PUBLIC_APP_URL"], "http://localhost:5173"],
  ] as const) {
    for (const name of names) process.env[name] = ` https://${name.toLowerCase()}.test// `;
    for (const name of names) {
      expect(read()).toBe(`https://${name.toLowerCase()}.test`);
      process.env[name] = " ";
    }
    expect(read()).toBe(fallback);
  }
});

test("cookie domain and production flag", () => {
  process.env.COOKIE_DOMAIN = "";
  process.env.NEXT_PUBLIC_COOKIE_DOMAIN = " b.test ";
  expect(getCookieDomain()).toBe("b.test");
  process.env.COOKIE_DOMAIN = "a.test";
  expect(getCookieDomain()).toBe("a.test");
  expect(isProduction()).toBe(false);
  process.env.NODE_ENV = "production";
  expect(isProduction()).toBe(true);
});

test("session cookie attributes", async () => {
  process.env.NODE_ENV = "production";
  const app = new Hono().get("/", (c) => {
    // A verified payload carries iat/exp, which must not break re-signing.
    createSession(c, { userId: "u", email: "e", iat: 1, exp: 2 } as never);
    return c.text("");
  });
  const cookie = (await app.request("/")).headers.getSetCookie()[0];
  for (const part of ["HttpOnly", "Secure", "SameSite=Lax", `Max-Age=${SESSION_MAX_AGE_SECONDS}`]) expect(cookie).toContain(part);
});

test("page guard", async () => {
  const pages = new Hono().get("/make", (c) => {
    createSession(c, "u");
    return c.text("");
  });
  const cookie = (await pages.request("/make")).headers.getSetCookie()[0].split(";")[0];
  const guarded = new Hono().use("*", authMiddleware).get("*", (c) => c.text("page"));
  const visit = async (path: string, auth = "") => {
    const res = await guarded.request(`http://web.test${path}`, { headers: { Cookie: auth } });
    return res.headers.get("location") ?? res.status;
  };
  expect(await visit("/dashboard")).toBe("/login");
  expect(await visit("/dashboard", "el-learning-session=forged")).toBe("/login");
  expect(await visit("/dashboard", cookie)).toBe(200);
  expect(await visit("/login", cookie)).toBe("/dashboard");
  for (const open of ["/login", "/", "/app", "/api/user", "/assets/x", "/logo.png"]) expect(await visit(open)).toBe(200);
});

test("every route is public unless it is wrapped in ProtectedRoute", () => {
  const source = readFileSync(new URL("../src/App.tsx", import.meta.url), "utf8");
  const routes = [...source.matchAll(/(?:path|from): "(\/[^"]*)"/g)].map((m) => m[1]);
  expect(routes.length).toBeGreaterThan(30);
  expect(routes.filter((path) => !isPublicPath(path)).sort()).toEqual(["/dashboard", "/profile"]);
});
