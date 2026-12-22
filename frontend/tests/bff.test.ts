import { afterEach, beforeEach, describe, expect, spyOn, test } from "bun:test";
import jwt from "jsonwebtoken";
import { app } from "../server/app";
import { readSetCookie } from "../server/lib/backend-auth";
import { SESSION_SECRET } from "../server/lib/session";

type Call = { url: string; method: string; headers: Headers; body?: string };
type Reply = Response | Error | ((call: Call) => Response | Error);

const realFetch = globalThis.fetch;
let calls: Call[] = [];
let backend: Record<string, Reply> = {};
let logs: string[] = [];
let sequence = 0;

const json = (body: unknown, status = 200, cookies: string[] = []) => {
  const headers = new Headers({ "Content-Type": "application/json" });
  for (const cookie of cookies) headers.append("Set-Cookie", cookie);
  return new Response(JSON.stringify(body), { status, headers });
};

/** Unique per test: the BFF caches access tokens per refresh token. */
const freshToken = () => `rt${++sequence}`;

const refreshOk = (access: string, rotated?: string) => () =>
  json({ access_token: access }, 200, rotated ? ["other=1; Path=/", `refresh_token=${rotated}; Path=/; HttpOnly`] : []);

const session = (payload: object = { userId: "u1", email: "a@b" }, secret = SESSION_SECRET) =>
  `el-learning-session=${jwt.sign(payload, secret, { expiresIn: 60 })}`;

function send(method: string, path: string, cookie = "", body?: string) {
  return app.request(`http://web.test/api${path}`, { method, headers: { Cookie: cookie }, body });
}

const paths = () => calls.map((c) => `${c.method} ${c.url.replace("https://api.test", "")}`);
const cleared = (res: Response, name: string) =>
  res.headers.getSetCookie().some((line) => line.startsWith(`${name}=;`) && line.includes("Max-Age=0"));

beforeEach(() => {
  process.env.BACKEND_API_URL = "https://api.test/";
  process.env.APP_URL = "https://web.test/";
  delete process.env.COOKIE_DOMAIN;
  calls = [];
  backend = {};
  logs = [];
  for (const level of ["log", "warn", "error"] as const) {
    spyOn(console, level).mockImplementation((...args: unknown[]) => void logs.push(args.map(String).join(" ")));
  }
  globalThis.fetch = (async (input: string, init: RequestInit = {}) => {
    const call = { url: String(input), method: init.method ?? "GET", headers: new Headers(init.headers), body: init.body as string };
    calls.push(call);
    const reply = backend[new URL(call.url).pathname];
    if (!reply) throw new Error(`unexpected call ${call.url}`);
    const result = typeof reply === "function" ? reply(call) : reply;
    if (result instanceof Error) throw result;
    return result.clone();
  }) as unknown as typeof fetch;
});

afterEach(() => {
  globalThis.fetch = realFetch;
  delete process.env.COOKIE_DOMAIN;
});

test("readSetCookie finds exactly the named cookie", () => {
  const headers = new Headers();
  headers.append("Set-Cookie", "old_refresh_token=no; Path=/");
  headers.append("Set-Cookie", "x=refresh_token=no; Path=/");
  headers.append("Set-Cookie", "refresh_token=a=b; Path=/; HttpOnly");
  expect(readSetCookie(headers, "refresh_token")).toBe("a=b");
  expect(readSetCookie(headers, "missing")).toBeUndefined();
  expect(readSetCookie(new Headers({ "Set-Cookie": "refresh_token=; Max-Age=0" }), "refresh_token")).toBeUndefined();
});

describe("proxy", () => {
  test("refreshes once, forwards the bearer token and passes the reply through", async () => {
    const token = freshToken();
    backend = { "/v1/auth/refresh": refreshOk("at"), "/v1/user": json({ id: "u" }) };
    for (let i = 0; i < 2; i++) {
      const res = await send("GET", "/user", `refresh_token=${token}`);
      expect(res.status).toBe(200);
      expect(await res.json()).toEqual({ id: "u" });
    }
    expect(paths()).toEqual(["POST /v1/auth/refresh", "GET /v1/user", "GET /v1/user"]);
    expect(calls[0].headers.get("cookie")).toBe(`refresh_token=${token}`);
    expect(calls[1].headers.get("authorization")).toBe("Bearer at");
  });

  test("simultaneous requests share one refresh", async () => {
    const cookie = `refresh_token=${freshToken()}`;
    backend = { "/v1/auth/refresh": refreshOk("at"), "/v1/user": json({}), "/v1/courses": json([]) };
    await Promise.all([send("GET", "/user", cookie), send("GET", "/courses", cookie), send("GET", "/user", cookie)]);
    expect(paths().filter((p) => p.endsWith("/refresh"))).toHaveLength(1);
  });

  test("a rotated token reaches the browser and extends the session", async () => {
    process.env.COOKIE_DOMAIN = "web.test";
    const next = freshToken();
    backend = { "/v1/auth/refresh": refreshOk("at", next), "/v1/user": json({}) };
    const res = await send("GET", "/user", `refresh_token=${freshToken()}; ${session()}`);
    const cookies = res.headers.getSetCookie();
    expect(cookies).toHaveLength(2);
    expect(cookies[0]).toContain(`refresh_token=${next};`);
    expect(cookies[1]).toStartWith("el-learning-session=");
    for (const cookie of cookies) {
      expect(cookie).toContain("Domain=web.test");
      expect(cookie).toContain("HttpOnly");
    }
    await send("GET", "/user", `refresh_token=${next}`);
    expect(paths().filter((p) => p.endsWith("/refresh"))).toHaveLength(1);
  });

  test("only a 401 ends the session", async () => {
    for (const [reply, status] of [
      [json({}, 429), 429],
      [json({}, 500), 502],
      [json({}), 502],
      [new Error("ECONNREFUSED"), 502],
    ] as [Reply, number][]) {
      backend = { "/v1/auth/refresh": reply };
      const res = await send("GET", "/user", `refresh_token=${freshToken()}; ${session()}`);
      expect(res.status).toBe(status);
      expect(res.headers.getSetCookie()).toEqual([]);
    }
    backend = { "/v1/auth/refresh": json({}, 401) };
    const res = await send("GET", "/user", `refresh_token=${freshToken()}`);
    expect(res.status).toBe(401);
    expect(cleared(res, "refresh_token") && cleared(res, "el-learning-session")).toBe(true);
  });

  test("without a refresh cookie nothing is sent to the backend", async () => {
    expect((await send("GET", "/user")).status).toBe(401);
    expect(calls).toEqual([]);
  });

  test("a network failure after the refresh keeps the session and the rotated token", async () => {
    const next = freshToken();
    backend = { "/v1/auth/refresh": refreshOk("at", next), "/v1/user": new Error("ECONNRESET") };
    const res = await send("GET", "/user", `refresh_token=${freshToken()}`);
    expect(res.status).toBe(502);
    expect(res.headers.getSetCookie()[0]).toContain(`refresh_token=${next};`);
  });

  test("a rejected cached access token is refreshed once, with the newest refresh token", async () => {
    const first = freshToken();
    const second = freshToken();
    let round = 0;
    let accepted = "at1";
    backend = {
      "/v1/auth/refresh": () => refreshOk(`at${++round}`, round === 1 ? second : undefined)(),
      "/v1/user": (call) => json({}, call.headers.get("authorization") === `Bearer ${accepted}` ? 200 : 401),
    };
    expect((await send("GET", "/user", `refresh_token=${first}`)).status).toBe(200);
    accepted = "at2";
    expect((await send("GET", "/user", `refresh_token=${first}`)).status).toBe(200);
    const refreshes = calls.filter((c) => c.url.endsWith("/refresh"));
    expect(refreshes.map((c) => c.headers.get("cookie"))).toEqual([`refresh_token=${first}`, `refresh_token=${second}`]);

    accepted = "none";
    calls = [];
    expect((await send("GET", "/user", `refresh_token=${second}`)).status).toBe(401);
    expect(calls).toHaveLength(3); // rejected, refreshed, rejected again
  });

  test("bodies, methods and ids", async () => {
    const cookie = `refresh_token=${freshToken()}`;
    const ok = json({});
    backend = {
      "/v1/auth/refresh": refreshOk("at"), "/v1/user": ok, "/v1/calendar/test": ok, "/v1/api-keys": ok,
      "/v1/api-keys/..%2Fuser": ok, "/v1/assignments/complete": ok, "/v1/calendar/preview": ok,
    };
    await send("PUT", "/user", cookie, `{"class_code":"RA"}`);
    await send("POST", "/test-calendar", cookie, `{"test_moodle":true}`);
    await send("POST", "/api-keys", cookie, `{"name":"k"}`);
    await send("DELETE", "/api-keys/..%2Fuser", cookie);
    await send("POST", "/assignments/complete", cookie, `{"assignment_id":"a","extra":1}`);
    await send("GET", "/test-calendar?force=true&sort=deadline_desc&x=1", cookie);
    await send("GET", "/test-calendar?force=yes", cookie);
    expect(paths().slice(1)).toEqual([
      "PUT /v1/user", "POST /v1/calendar/test", "POST /v1/api-keys", "DELETE /v1/api-keys/..%2Fuser",
      "POST /v1/assignments/complete", "GET /v1/calendar/preview?force=true&sort=deadline_desc", "GET /v1/calendar/preview",
    ]);
    expect(calls[1].body).toBe(`{"class_code":"RA"}`);
    expect(calls[5].body).toBe(`{"assignment_id":"a"}`);
  });

  test("a malformed body is the client's fault", async () => {
    for (const [method, path] of [["PUT", "/user"], ["POST", "/test-calendar"], ["POST", "/api-keys"], ["POST", "/assignments/complete"]]) {
      for (const body of ["{", "", "null", "[]", `"x"`]) {
        expect((await send(method, path, "refresh_token=x", body)).status).toBe(400);
      }
    }
    expect((await send("POST", "/assignments/complete", "", "{}")).status).toBe(400);
    expect(calls).toEqual([]);
  });
});

describe("google login", () => {
  test("forwards the state cookie and the redirect", async () => {
    backend = {
      "/v1/auth/google/login": new Response(null, {
        status: 307, headers: { Location: "https://accounts.google.com/x?state=S3CRET", "Set-Cookie": "oauth_state=S3CRET; Path=/" },
      }),
    };
    const res = await send("GET", "/auth/google/login");
    expect(res.status).toBe(302);
    expect(res.headers.get("location")).toBe("https://accounts.google.com/x?state=S3CRET");
    expect(res.headers.getSetCookie()[0]).toMatch(/^oauth_state=S3CRET;.*HttpOnly/);
    expect(logs.join()).not.toContain("S3CRET");
  });

  test("skips OAuth only for a valid session", async () => {
    const res = await send("GET", "/auth/google/login", session());
    expect(res.headers.get("location")).toBe("https://web.test/dashboard");
    backend = { "/v1/auth/google/login": new Response(null, { status: 307, headers: { Location: "https://g.test" } }) };
    const forged = await send("GET", "/auth/google/login", session({ userId: "x" }, "another-secret-another-secret-12"));
    expect(forged.headers.get("location")).toBe("https://g.test");
  });

  test("callback passes the query and cookies on, stores the token, drops the state", async () => {
    backend = {
      "/v1/auth/google/callback": json({}, 307, ["refresh_token=NEW; Path=/", "oauth_state=; Max-Age=0"]),
    };
    (backend["/v1/auth/google/callback"] as Response).headers.set("Location", "https://web.test/login?auth=success");
    const res = await send("GET", "/auth/google/callback?code=c%2F1&state=s", "oauth_state=s");
    expect(calls[0].url).toBe("https://api.test/v1/auth/google/callback?code=c%2F1&state=s");
    expect(calls[0].headers.get("cookie")).toBe("oauth_state=s");
    expect(res.headers.get("location")).toBe("https://web.test/login?auth=success");
    expect(res.headers.getSetCookie()[0]).toContain("refresh_token=NEW;");
    expect(cleared(res, "oauth_state")).toBe(true);
  });

  test("a failed state check never logs cookies", async () => {
    backend = { "/v1/auth/google/callback": new Response(null, { status: 307, headers: { Location: "https://web.test/login?reason=state_mismatch" } }) };
    await send("GET", "/auth/google/callback?state=x", "oauth_state=S3CRET; refresh_token=S3CRET");
    expect(logs.join()).toContain("state_mismatch");
    expect(logs.join()).not.toContain("S3CRET");
  });

  test("an unreachable backend sends the user back to the login page", async () => {
    backend = { "/v1/auth/google/login": new Error("down"), "/v1/auth/google/callback": new Error("down") };
    for (const path of ["/auth/google/login", "/auth/google/callback?code=c"]) {
      const res = await send("GET", path);
      expect(res.status).toBe(302);
      expect(res.headers.get("location")).toBe("https://web.test/login?reason=server_unreachable");
    }
  });

  test("legacy aliases", async () => {
    for (const path of ["/auth/google", "/auth/login"]) {
      expect((await send("GET", path)).headers.get("location")).toBe("/api/auth/google/login");
    }
    expect((await send("POST", "/auth/login")).status).toBe(400);
    expect((await send("POST", "/auth/register")).status).toBe(400);
  });
});

describe("session", () => {
  test("status reflects the session cookie", async () => {
    const status = async (cookie: string) => (await (await send("GET", "/auth/status", cookie)).json()).authenticated;
    expect(await status(session())).toBe(true);
    expect(await status("")).toBe(false);
    expect(await status("el-learning-session=garbage")).toBe(false);
    const expired = jwt.sign({ userId: "u", exp: 1 }, SESSION_SECRET);
    expect(await status(`el-learning-session=${expired}`)).toBe(false);
  });

  test("sync creates the session and keeps the cookie domain", async () => {
    process.env.COOKIE_DOMAIN = "web.test";
    const next = freshToken();
    backend = { "/v1/auth/refresh": refreshOk("at", next), "/v1/auth/me": json({ id: "u1", email: "a@b" }) };
    const res = await send("POST", "/auth/backend/sync", `refresh_token=${freshToken()}`);
    expect(await res.json()).toEqual({ success: true });
    const cookies = res.headers.getSetCookie();
    expect(cookies.find((c) => c.startsWith("refresh_token="))).toMatch(new RegExp(`=${next};.*Domain=web.test`));
    const token = cookies.find((c) => c.startsWith("el-learning-session="))!.split(/[=;]/)[1];
    expect(jwt.verify(token, SESSION_SECRET)).toMatchObject({ userId: "u1", email: "a@b" });
  });

  test("sync logs the user out on 401 only", async () => {
    expect((await send("POST", "/auth/backend/sync")).status).toBe(401);
    for (const [refresh, me, status] of [
      [json({}, 429), json({}), 429],
      [json({}, 503), json({}), 502],
      [refreshOk("at"), new Error("down"), 502],
      [refreshOk("at"), json({}, 500), 500],
      [refreshOk("at"), json({}), 502],
      [json({}, 401), json({}), 401],
    ] as [Reply, Reply, number][]) {
      backend = { "/v1/auth/refresh": refresh, "/v1/auth/me": me };
      const res = await send("POST", "/auth/backend/sync", `refresh_token=${freshToken()}`);
      expect(res.status).toBe(status);
      expect(cleared(res, "refresh_token")).toBe(status === 401);
    }
  });

  test("logout revokes, clears both cookie scopes and forgets the access token", async () => {
    process.env.COOKIE_DOMAIN = "web.test";
    const token = freshToken();
    const next = freshToken();
    backend = { "/v1/auth/refresh": refreshOk("at", next), "/v1/user": json({}), "/v1/auth/logout": new Error("down") };
    await send("GET", "/user", `refresh_token=${token}`);
    const res = await send("POST", "/auth/logout", `refresh_token=${next}`);
    expect(res.status).toBe(200); // best effort: logout works while the backend is down
    expect(res.headers.getSetCookie()).toHaveLength(4);
    expect(calls.at(-1)!.headers.get("cookie")).toBe(`refresh_token=${next}`);

    backend["/v1/auth/refresh"] = json({}, 401);
    for (const old of [token, next]) {
      expect((await send("GET", "/user", `refresh_token=${old}`)).status).toBe(401);
    }
    const page = await send("GET", "/auth/logout");
    expect(page.headers.get("location")).toBe("https://web.test/login");
  });
});
