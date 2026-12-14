// @vitest-environment node
import { describe, expect, it } from "vitest";
import { formatDeferredRunTime, plainTriggerSummary } from "./task-run-labels";

const IMAGE = "[Image]";

describe("plainTriggerSummary", () => {
  it("decodes the entities the editor escapes", () => {
    expect(plainTriggerSummary("@Lambda fix conflicts &amp; ci", IMAGE)).toBe(
      "@Lambda fix conflicts & ci",
    );
    expect(plainTriggerSummary("a &lt;b&gt; &quot;c&quot; &#39;d&#39;", IMAGE)).toBe(
      `a <b> "c" 'd'`,
    );
  });

  it("decodes in one pass, so an escaped entity reads as typed", () => {
    expect(plainTriggerSummary("write &amp;lt; for <", IMAGE)).toBe("write &lt; for <");
  });

  it("replaces a whole image with the image label", () => {
    expect(
      plainTriggerSummary("![CleanShot.png](https://example.com/a.png) 这里的间距不对", IMAGE),
    ).toBe("[Image] 这里的间距不对");
  });

  it("replaces an image the snapshot cut mid-way", () => {
    // The server cuts at ~200 runes and appends "…", usually inside the URL.
    expect(
      plainTriggerSummary("看看这个 ![CleanShot 2026-09-26 at 23.25.40@2x.png](https://delegora-app.example/api/attach…", IMAGE),
    ).toBe("看看这个 [Image]");
    expect(plainTriggerSummary("![CleanShot 2026-09-26 at 23.2…", IMAGE)).toBe("[Image]");
  });

  it("keeps a link's text and a mention's name", () => {
    expect(
      plainTriggerSummary("@[docs](https://example.com) and [@Lambda](mention://agent/abc) please", IMAGE),
    ).toBe("@docs and @Lambda please");
    expect(plainTriggerSummary("see [the spec](https://example.com/very/lo…", IMAGE)).toBe(
      "see the spec…",
    );
  });

  it("collapses whitespace into one line", () => {
    expect(plainTriggerSummary("  first   line\n\nsecond ", IMAGE)).toBe("first line second");
  });
});

describe("formatDeferredRunTime", () => {
  const now = new Date("2026-12-14T02:00:00Z");

  it("is empty when the run has no fire time or the time is unreadable", () => {
    expect(formatDeferredRunTime(null, "en-US", now)).toBe("");
    expect(formatDeferredRunTime(undefined, "en-US", now)).toBe("");
    expect(formatDeferredRunTime("not a date", "en-US", now)).toBe("");
  });

  it("shows only the clock time when the run resumes later today", () => {
    const text = formatDeferredRunTime("2026-12-14T09:52:00Z", "en-US", now);
    expect(text).not.toBe("");
    expect(text).not.toMatch(/Dec/);
  });

  it("shows the date as well when the run resumes on another day", () => {
    const text = formatDeferredRunTime("2026-12-20T09:52:00Z", "en-US", now);
    expect(text).toMatch(/Dec/);
  });
});
