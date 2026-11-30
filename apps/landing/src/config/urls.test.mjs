import assert from "node:assert/strict";
import { describe, it } from "node:test";
import {
  DEFAULT_APP_URL,
  DEFAULT_PLATFORM_URL,
  getLandingUrls,
  normalizeBaseUrl,
  resolveLandingUrls,
} from "./urls.ts";

describe("normalizeBaseUrl", () => {
  it("strips trailing slashes and falls back on empty or unsafe URLs", () => {
    assert.equal(normalizeBaseUrl("https://app.delegora.io.vn/", DEFAULT_APP_URL), "https://app.delegora.io.vn");
    assert.equal(normalizeBaseUrl("  http://localhost:30000/  ", DEFAULT_APP_URL), "http://localhost:30000");
    assert.equal(normalizeBaseUrl("", DEFAULT_APP_URL), DEFAULT_APP_URL);
    assert.equal(normalizeBaseUrl(undefined, DEFAULT_PLATFORM_URL), DEFAULT_PLATFORM_URL);
    assert.equal(normalizeBaseUrl("javascript:alert(1)", DEFAULT_APP_URL), DEFAULT_APP_URL);
  });
});

describe("resolveLandingUrls", () => {
  it("defaults to localhost:30000 and localhost:30001", () => {
    assert.deepEqual(resolveLandingUrls({}), {
      appOrigin: "http://localhost:30000",
      platformOrigin: "http://localhost:30001",
      appLogin: "http://localhost:30000/login",
      appSignup: "http://localhost:30000/signup",
      platformLogin: "http://localhost:30001",
    });
  });

  it("uses production PUBLIC_APP_URL and PUBLIC_PLATFORM_URL", () => {
    assert.deepEqual(
      resolveLandingUrls({
        PUBLIC_APP_URL: "https://app.delegora.io.vn/",
        PUBLIC_PLATFORM_URL: "https://platform.delegora.io.vn/",
      }),
      {
        appOrigin: "https://app.delegora.io.vn",
        platformOrigin: "https://platform.delegora.io.vn",
        appLogin: "https://app.delegora.io.vn/login",
        appSignup: "https://app.delegora.io.vn/signup",
        platformLogin: "https://platform.delegora.io.vn",
      },
    );
  });

  it("reads process env overrides via getLandingUrls", () => {
    const prevApp = process.env.PUBLIC_APP_URL;
    const prevPlatform = process.env.PUBLIC_PLATFORM_URL;
    try {
      process.env.PUBLIC_APP_URL = "https://app.delegora.io.vn";
      process.env.PUBLIC_PLATFORM_URL = "https://platform.delegora.io.vn";
      assert.deepEqual(getLandingUrls(), {
        appOrigin: "https://app.delegora.io.vn",
        platformOrigin: "https://platform.delegora.io.vn",
        appLogin: "https://app.delegora.io.vn/login",
        appSignup: "https://app.delegora.io.vn/signup",
        platformLogin: "https://platform.delegora.io.vn",
      });
    } finally {
      if (prevApp === undefined) delete process.env.PUBLIC_APP_URL;
      else process.env.PUBLIC_APP_URL = prevApp;
      if (prevPlatform === undefined) delete process.env.PUBLIC_PLATFORM_URL;
      else process.env.PUBLIC_PLATFORM_URL = prevPlatform;
    }
  });
});
