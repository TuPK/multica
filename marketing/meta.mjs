#!/usr/bin/env node
// Delegora Fanpage marketing CLI.
//
// Posts go through a draft -> approve -> publish flow. Nothing is published
// unless its draft was approved first. Approval happens in the chat with the
// assistant; this script only records it.
//
// Env:
//   DELEGORA_META_SYSTEM_TOKEN  system user token (never commit it)
//   DELEGORA_FB_PAGE_ID         Fanpage id (required)
//   DELEGORA_META_GRAPH_VERSION Graph API version (default: v25.0)

import { readFile, writeFile } from "node:fs/promises";
import { existsSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const here = dirname(fileURLToPath(import.meta.url));
const DRAFTS_FILE = join(here, "drafts.json");

const PAGE_ID = process.env.DELEGORA_FB_PAGE_ID;
if (!PAGE_ID) {
  console.error("DELEGORA_FB_PAGE_ID is not set");
  process.exit(1);
}
const GRAPH = process.env.DELEGORA_META_GRAPH_VERSION || "v25.0";
const SYSTEM_TOKEN = process.env.DELEGORA_META_SYSTEM_TOKEN;

function requireToken() {
  if (!SYSTEM_TOKEN) {
    throw new Error("DELEGORA_META_SYSTEM_TOKEN is not set");
  }
  return SYSTEM_TOKEN;
}

async function graph(path, { method = "GET", token, params = {} } = {}) {
  const url = new URL(`https://graph.facebook.com/${GRAPH}/${path}`);
  const init = { method, headers: {} };
  if (method === "GET") {
    for (const [k, v] of Object.entries({ ...params, access_token: token })) {
      url.searchParams.set(k, String(v));
    }
  } else {
    init.headers["content-type"] = "application/x-www-form-urlencoded";
    init.body = new URLSearchParams({ ...params, access_token: token });
  }
  const res = await fetch(url, init);
  const body = await res.json().catch(() => ({}));
  if (!res.ok || body.error) {
    const msg = body.error?.message || `HTTP ${res.status}`;
    throw new Error(`Graph API ${method} ${path}: ${msg}`);
  }
  return body;
}

// The Page token is derived from the system user token. Posts must use it.
async function pageToken() {
  const sys = requireToken();
  const data = await graph(PAGE_ID, { token: sys, params: { fields: "access_token" } });
  if (!data.access_token) throw new Error("No Page access token returned");
  return data.access_token;
}

async function loadDrafts() {
  if (!existsSync(DRAFTS_FILE)) return [];
  return JSON.parse(await readFile(DRAFTS_FILE, "utf8"));
}

async function saveDrafts(drafts) {
  await writeFile(DRAFTS_FILE, JSON.stringify(drafts, null, 2) + "\n");
}

function parseFlags(args) {
  const flags = {};
  const rest = [];
  for (let i = 0; i < args.length; i++) {
    if (args[i].startsWith("--")) {
      flags[args[i].slice(2)] = args[i + 1];
      i++;
    } else {
      rest.push(args[i]);
    }
  }
  return { flags, rest };
}

const commands = {
  async page() {
    const token = requireToken();
    const data = await graph(PAGE_ID, {
      token,
      params: { fields: "name,link,fan_count,followers_count" },
    });
    console.log(JSON.stringify(data, null, 2));
  },

  async posts(args) {
    const limit = args[0] || "10";
    const token = await pageToken();
    const data = await graph(`${PAGE_ID}/posts`, {
      token,
      params: {
        fields:
          "message,created_time,permalink_url,shares,likes.summary(true),comments.summary(true)",
        limit,
      },
    });
    console.log(JSON.stringify(data.data ?? [], null, 2));
  },

  // Interest search for audience research. It only reads targeting data and
  // spends nothing. Needs ads_read on the system user token.
  async audience(args) {
    const q = args.join(" ").trim();
    if (!q) throw new Error('Usage: audience "<interest keyword>"');
    const token = requireToken();
    const data = await graph("search", {
      token,
      params: { type: "adinterest", q, limit: 15 },
    });
    console.log(
      JSON.stringify(
        (data.data ?? []).map((x) => ({
          name: x.name,
          audience_size_lower: x.audience_size_lower_bound,
          audience_size_upper: x.audience_size_upper_bound,
          path: x.path,
        })),
        null,
        2,
      ),
    );
  },

  async draft(args) {
    const { flags, rest } = parseFlags(args);
    const text = rest.join(" ").trim();
    if (!text) throw new Error('Usage: draft "<text>" [--link URL] [--note "..."]');
    const drafts = await loadDrafts();
    const id = `d${Date.now().toString(36)}`;
    drafts.push({
      id,
      status: "draft",
      text,
      link: flags.link || null,
      note: flags.note || null,
      created_at: new Date().toISOString(),
    });
    await saveDrafts(drafts);
    console.log(`Drafted ${id}. Approve it in chat before publishing.`);
  },

  async list() {
    const drafts = await loadDrafts();
    for (const d of drafts) {
      console.log(`${d.id}  [${d.status}]  ${d.text.slice(0, 80)}`);
    }
    if (!drafts.length) console.log("No drafts.");
  },

  async approve(args) {
    const id = args[0];
    if (!id) throw new Error("Usage: approve <draft-id>");
    const drafts = await loadDrafts();
    const d = drafts.find((x) => x.id === id);
    if (!d) throw new Error(`No draft ${id}`);
    if (d.status !== "draft") throw new Error(`Draft ${id} is ${d.status}`);
    d.status = "approved";
    d.approved_at = new Date().toISOString();
    await saveDrafts(drafts);
    console.log(`Approved ${id}.`);
  },

  async publish(args) {
    const id = args[0];
    if (!id) throw new Error("Usage: publish <draft-id>");
    const drafts = await loadDrafts();
    const d = drafts.find((x) => x.id === id);
    if (!d) throw new Error(`No draft ${id}`);
    if (d.status !== "approved") {
      throw new Error(`Draft ${id} is ${d.status}; only approved drafts are published`);
    }
    const token = await pageToken();
    const params = { message: d.text };
    if (d.link) params.link = d.link;
    const res = await graph(`${PAGE_ID}/feed`, { method: "POST", token, params });
    d.status = "published";
    d.post_id = res.id;
    d.published_at = new Date().toISOString();
    await saveDrafts(drafts);
    console.log(`Published ${id} as ${res.id}.`);
  },
};

const [cmd, ...args] = process.argv.slice(2);
if (!cmd || !commands[cmd]) {
  console.log(
    "Commands: page | posts [limit] | audience \"<keyword>\" | draft \"<text>\" [--link URL] | list | approve <id> | publish <id>",
  );
  process.exit(cmd ? 1 : 0);
}

commands[cmd](args).catch((err) => {
  console.error(err.message);
  process.exit(1);
});
