import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { describe, it } from "node:test";
import { en } from "../i18n/en.ts";
import { vi } from "../i18n/vi.ts";

const componentsDir = new URL("../components/", import.meta.url);
const readComponent = (name) => readFileSync(new URL(name, componentsDir), "utf8");

describe("landing sign-up call to action", () => {
  it("leads with the trial button in both languages and drops the department button", () => {
    for (const dict of [vi, en]) {
      assert.ok(dict.nav.cta.length > 0);
      assert.equal("cta1" in dict.hero, false, "hero.cta1 is no longer rendered");
    }
    assert.equal(vi.nav.cta, "Dùng thử");
  });

  it("links the hero's primary button to the sign-up page, not to the department list", () => {
    const hero = readComponent("Hero.astro");
    assert.ok(hero.includes("href={urls.appSignup}"));
    assert.ok(!hero.includes('href="#nganh"'));
  });
});

describe("landing client install section", () => {
  it("lists three steps in both languages", () => {
    assert.equal(vi.daemonClient.steps.length, 3);
    assert.equal(en.daemonClient.steps.length, 3);
  });

  it("takes its commands from installCommands rather than typing them into the page", () => {
    const section = readComponent("DaemonClient.astro");
    assert.ok(section.includes("installCommands"));
    assert.ok(!section.includes("curl -fsSL"));
    assert.ok(!section.includes("irm https://"));
  });
});
