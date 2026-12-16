import { z } from "zod";
import { parseWithFallback } from "../api/schema";

// The download server publishes version.json next to the daemon archives
// (scripts/build-daemon-clients.sh). It is the single source for the newest
// daemon release, so the web app does not query the upstream GitHub releases.
const DAEMON_VERSION_URL = "https://delegora.io.vn/downloads/version.json";
const CACHE_TTL_MS = 10 * 60 * 1000;

const versionManifestSchema = z.object({
  version: z.string().regex(/^\d+\.\d+\.\d+$/),
});

let cached: { tag: string; fetchedAt: number } | null = null;

/**
 * The newest daemon release as a tag ("v1.261216.54"), or null when it cannot
 * be read. A missing, unreadable or malformed manifest is not an error for the
 * caller: the update UI then shows no available version.
 */
export async function fetchLatestDaemonVersion(): Promise<string | null> {
  if (cached && Date.now() - cached.fetchedAt < CACHE_TTL_MS) {
    return cached.tag;
  }
  try {
    const resp = await fetch(DAEMON_VERSION_URL, {
      headers: { Accept: "application/json" },
    });
    if (!resp.ok) return null;
    const manifest = parseWithFallback<z.infer<typeof versionManifestSchema> | null>(
      await resp.json(),
      versionManifestSchema,
      null,
      { endpoint: "daemon version manifest" },
    );
    if (!manifest) return null;
    cached = { tag: `v${manifest.version}`, fetchedAt: Date.now() };
    return cached.tag;
  } catch {
    return null;
  }
}
