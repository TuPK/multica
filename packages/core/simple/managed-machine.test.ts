// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiClient } from "../api/client";

describe("ApiClient.ensureManagedMachine", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("returns unavailable when the response is malformed", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        new Response(JSON.stringify({ status: "bogus", reason: 123 }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      ),
    );
    const client = new ApiClient("https://example.test");
    await expect(client.ensureManagedMachine()).resolves.toEqual({
      status: "unavailable",
      reason: "",
    });
  });

  it("returns unavailable on 404 (flag off)", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        new Response(JSON.stringify({ error: "not found" }), {
          status: 404,
          headers: { "Content-Type": "application/json" },
        }),
      ),
    );
    const client = new ApiClient("https://example.test");
    await expect(client.ensureManagedMachine()).resolves.toEqual({
      status: "unavailable",
      reason: "",
    });
  });

  it("parses a valid preparing response", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        new Response(JSON.stringify({ status: "preparing", reason: "launching" }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      ),
    );
    const client = new ApiClient("https://example.test");
    await expect(client.ensureManagedMachine()).resolves.toEqual({
      status: "preparing",
      reason: "launching",
    });
  });
});
