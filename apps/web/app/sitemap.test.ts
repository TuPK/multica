// @vitest-environment node
import { describe, expect, it } from "vitest";
import { isLiveRoute, siteRoutes } from "@/features/landing/site/sitemap";
import sitemap from "./sitemap";

describe("sitemap.xml", () => {
  const entries = sitemap();
  const urls = entries.map((entry) => entry.url);

  it("lists every released marketing route, including /download", () => {
    const live = siteRoutes().filter(isLiveRoute);
    expect(urls).toEqual(live.map((route) => (route === "/" ? "https://delegora.io.vn" : `https://delegora.io.vn${route}`)));
    expect(urls).toContain("https://delegora.io.vn/download");
    expect(urls).not.toContain("https://delegora.io.vn/usecases");
  });

  it("dates only the pages that change with each release", () => {
    const dated = entries.filter((entry) => entry.lastModified).map((entry) => entry.url);
    expect(dated).toEqual(["https://delegora.io.vn", "https://delegora.io.vn/changelog"]);
  });

  it("declares every language version", () => {
    const download = entries.find((entry) => entry.url.endsWith("/download"));
    expect(download?.alternates?.languages).toMatchObject({
      en: "https://delegora.io.vn/download",
      "zh-Hans": "https://delegora.io.vn/zh/download",
      "x-default": "https://delegora.io.vn/download",
    });
  });
});
