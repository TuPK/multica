import { afterEach, describe, expect, it, vi } from "vitest";
import { fetchLatestDaemonVersion } from "./latest-version";

function stubFetch(response: Partial<Response> & { json?: () => Promise<unknown> }) {
  const fn = vi.fn().mockResolvedValue(response);
  vi.stubGlobal("fetch", fn);
  return fn;
}

// The module caches the answer for 10 minutes. Move the clock forward between
// cases so each one reads its own response.
let clock = Date.now();
function advanceClock() {
  clock += 60 * 60 * 1000;
  vi.spyOn(Date, "now").mockReturnValue(clock);
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("fetchLatestDaemonVersion", () => {
  it("returns the version from the manifest as a tag", async () => {
    advanceClock();
    stubFetch({ ok: true, json: async () => ({ version: "1.261216.54", files: [] }) });
    await expect(fetchLatestDaemonVersion()).resolves.toBe("v1.261216.54");
  });

  it("returns null when the manifest is missing", async () => {
    advanceClock();
    stubFetch({ ok: false, status: 404, json: async () => ({}) });
    await expect(fetchLatestDaemonVersion()).resolves.toBeNull();
  });

  it("returns null for an HTML page instead of JSON", async () => {
    advanceClock();
    stubFetch({
      ok: true,
      json: async () => {
        throw new SyntaxError("Unexpected token <");
      },
    });
    await expect(fetchLatestDaemonVersion()).resolves.toBeNull();
  });

  it("returns null when the manifest has no release version", async () => {
    advanceClock();
    stubFetch({ ok: true, json: async () => ({ files: [] }) });
    await expect(fetchLatestDaemonVersion()).resolves.toBeNull();
  });

  it("returns null when the network fails", async () => {
    advanceClock();
    stubFetch({});
    vi.mocked(fetch).mockRejectedValueOnce(new TypeError("Failed to fetch"));
    await expect(fetchLatestDaemonVersion()).resolves.toBeNull();
  });

  it("reuses a successful answer for ten minutes", async () => {
    advanceClock();
    const fn = stubFetch({ ok: true, json: async () => ({ version: "1.261216.54" }) });
    await fetchLatestDaemonVersion();
    await fetchLatestDaemonVersion();
    expect(fn).toHaveBeenCalledTimes(1);
  });
});
