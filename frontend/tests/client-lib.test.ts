import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { docsSidebar } from "../components/docs-sidebar";
import { FALLBACK_NAME, FALLBACK_RELEASE, FALLBACK_SHA256, FALLBACK_SIZE_BYTES, FALLBACK_VERSION, fetchLatest, formatDate, formatSize } from "../lib/latest-release";
import { PUBLIC_API_URL } from "../lib/public-api-url";
import { cn } from "../lib/utils";
import { apiFetch } from "../src/lib/api-client";
import { mapErrorToMessage } from "../src/lib/login-errors";
import { isCompletedTask, isMendatangTask, isMissedTask, isOverdueTask, isTerlewatTask } from "../src/lib/tasks";

const realFetch = globalThis.fetch;
const realTimeout = globalThis.setTimeout;
let replies: (Response | Error)[] = [];
let requests: RequestInit[] = [];

beforeEach(() => {
  requests = [];
  globalThis.fetch = (async (_: string, init: RequestInit) => {
    requests.push(init);
    const reply = replies.shift()!;
    if (reply instanceof Error) throw reply;
    return reply;
  }) as unknown as typeof fetch;
  globalThis.setTimeout = ((fn: () => void) => realTimeout(fn, 0)) as unknown as typeof setTimeout;
});
afterEach(() => {
  globalThis.fetch = realFetch;
  globalThis.setTimeout = realTimeout;
});

describe("apiFetch", () => {
  const status = async (...queue: (Response | Error)[]) => {
    replies = queue;
    return (await apiFetch("/api/x", { method: "POST" })).status;
  };
  test("retries a 401 once and nothing else", async () => {
    expect(await status(new Response("", { status: 401 }), new Response("", { status: 200 }))).toBe(200);
    expect(requests).toHaveLength(2);
    expect(requests[1]).toEqual({ credentials: "same-origin", method: "POST" });
    expect(await status(new Response("", { status: 401 }), new Response("", { status: 401 }))).toBe(401);
    expect(await status(new Response("", { status: 401 }), new Error("offline"))).toBe(401);
    requests = [];
    expect(await status(new Response("", { status: 500 }))).toBe(500);
    expect(requests).toHaveLength(1);
  });
  test("network errors reach the caller", () => {
    replies = [new Error("offline")];
    expect(apiFetch("/api/x")).rejects.toThrow("offline");
  });
});

test("every task belongs to exactly one column", () => {
  const past = new Date(Date.now() - 1000).toISOString();
  const future = new Date(Date.now() + 60_000).toISOString();
  for (const [task, column] of [
    [{ status: "pending", deadline: future }, "mendatang"],
    [{ status: "pending", deadline: past }, "terlewat"],
    [{ status: "missed", deadline: future }, "terlewat"],
    [{ status: "completed", deadline: past }, "selesai"],
    [{ completed: true, deadline: past }, "selesai"],
    [{ deadline: "bukan tanggal" }, "mendatang"],
    [{}, "mendatang"],
  ] as const) {
    const columns = [isMendatangTask(task) && "mendatang", isTerlewatTask(task) && "terlewat", isCompletedTask(task) && "selesai"];
    expect(columns.filter(Boolean)).toEqual([column]);
  }
  expect(isMissedTask({ status: "missed" })).toBe(true);
  expect(isOverdueTask({ status: "completed", deadline: past })).toBe(false);
});

test("login errors", () => {
  expect(mapErrorToMessage("email_domain_not_allowed")).toContain("student.itera.ac.id");
  expect(mapErrorToMessage("oauth_error: access_denied")).toContain("Akses ditolak");
  expect(mapErrorToMessage("oauth_error: access_denied - user said no")).toContain("Akses ditolak");
  expect(mapErrorToMessage("oauth_error: other")).toContain("Terjadi kesalahan saat login");
  expect(mapErrorToMessage("server_unreachable")).toContain("tidak terjangkau");
  expect(mapErrorToMessage("")).toContain("Terjadi kesalahan");
});

test("every reason the backend redirects with has a message", () => {
  const handler = readFileSync(new URL("../../backend/internal/modules/auth/handler.go", import.meta.url), "utf8");
  // redirectError(c, "x") directly, or fmt.Errorf("x") passed on as err.Error().
  const reasons = [...handler.matchAll(/(?:redirectError\(c, |fmt\.Errorf\()"([a-z_]+)"/g)].map((m) => m[1]);
  expect(reasons).toContain("state_mismatch");
  expect(reasons).toContain("exchange_failed");
  for (const reason of reasons) expect(mapErrorToMessage(reason)).not.toBe(reason);
});

describe("latest release", () => {
  const asset = (name: string, extra = {}) => ({ name, browser_download_url: `https://dl/${name}`, size: 5, ...extra });
  const latest = (body: unknown, status = 200) => {
    replies = [new Response(JSON.stringify(body), { status })];
    return fetchLatest();
  };
  const sha = "a".repeat(64);

  test("picks the APK with the highest version code and its checksum", async () => {
    const release = await latest({
      tag_name: "v9", published_at: "2030-01-02", html_url: "https://h",
      assets: [asset("SHA256SUMS.txt"), asset("r-code9.apk"), asset("r-code10.APK", { digest: `sha256:${sha}` })],
    });
    expect(release).toEqual({ version: "v9", name: "r-code10.APK", url: "https://dl/r-code10.APK", sizeBytes: 5, releasedIso: "2030-01-02", htmlUrl: "https://h", sha256: sha, live: true });
  });
  test("shows a checksum only when it is known", async () => {
    expect((await latest({ assets: [asset("x.apk")] }))!.sha256).toBeNull();
    expect((await latest({ assets: [asset("x.apk", { digest: "md5:1" })] }))!.sha256).toBeNull();
    expect((await latest({ assets: [asset(FALLBACK_NAME)] }))!.sha256).toBe(FALLBACK_SHA256);
  });
  test("no usable release", async () => {
    expect(await latest({}, 403)).toBeNull();
    expect(await latest({})).toBeNull();
    expect(await latest({ assets: [{ name: "x.apk" }] })).toBeNull();
  });
  test("the fallback matches the version in the Android project", () => {
    const gradle = readFileSync(new URL("../../mobile-kmp/androidApp/build.gradle.kts", import.meta.url), "utf8");
    const code = /versionCode = (\d+)/.exec(gradle)![1];
    const name = /versionName = "([^"]+)"/.exec(gradle)![1];
    expect(FALLBACK_VERSION).toBe(`v${name}`);
    expect(FALLBACK_NAME).toBe(`ressist-${name}-code${code}-release.apk`);
    expect(FALLBACK_RELEASE.url).toEndWith(`/${FALLBACK_VERSION}/${FALLBACK_NAME}`);
  });
  test("formatting", () => {
    expect(formatSize(1024 * 1024 * 3)).toBe("3.00 MB");
    for (const bad of [0, -1, NaN]) expect(formatSize(bad)).toBe(formatSize(FALLBACK_SIZE_BYTES));
    expect(formatDate("2030-01-02T12:00:00Z")).toBe("2 Januari 2030");
    expect(formatDate("x")).toBe(formatDate(""));
  });
});

test("small helpers", () => {
  expect(cn("px-2", false && "x", "px-4")).toBe("px-4");
  const groups = docsSidebar([{ label: "A", to: "#a" }]);
  expect(groups.find((g) => g.title === "Di halaman ini")!.links).toEqual([{ label: "A", to: "#a", anchor: true }]);
});

test("contoh curl memakai domain API yang sama dengan aplikasi Android rilis", () => {
  const gradle = readFileSync(new URL("../../mobile-kmp/androidApp/build.gradle.kts", import.meta.url), "utf8");
  expect(gradle).toContain(`"\\"${PUBLIC_API_URL}\\""`);
});
