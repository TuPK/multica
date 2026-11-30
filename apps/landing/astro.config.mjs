import { defineConfig } from "astro/config";

const LOCAL_HOSTS = new Set(["localhost", "127.0.0.1", "::1", "[::1]"]);

// Each landing link base URL must point at production for `astro build`. A
// missing or local value would ship localhost links, so the build fails unless
// LANDING_ALLOW_LOCALHOST_APP_URL=1 explicitly accepts a local build.
function assertProductionUrl(name) {
  const raw = process.env[name]?.trim() ?? "";
  let parsed = null;
  if (raw) {
    try {
      const url = new URL(raw);
      if (url.protocol === "http:" || url.protocol === "https:") parsed = url;
    } catch {
      parsed = null;
    }
  }

  const host = parsed?.hostname.toLowerCase() ?? "";
  const isLocalOrMissing = !parsed || LOCAL_HOSTS.has(host) || host.endsWith(".localhost");
  if (!isLocalOrMissing) return;

  const reason = !raw
    ? `${name} is not set`
    : !parsed
      ? `${name} (${raw}) is invalid`
      : `${name} (${parsed.origin}) points to a local host`;

  if (process.env.LANDING_ALLOW_LOCALHOST_APP_URL === "1") {
    console.warn(`[landing] Warning: ${reason}; allowing local build because LANDING_ALLOW_LOCALHOST_APP_URL=1 is set.`);
    return;
  }

  throw new Error(
    `${reason}. Set ${name} to its production URL before running \`astro build\`, or set LANDING_ALLOW_LOCALHOST_APP_URL=1 for a local build.`,
  );
}

// Same port convention as the web app: 30000 is the Next.js dev server, so the
// landing page takes the next one. LANDING_PORT overrides it for `astro dev`
// and `astro preview`; the Docker image listens on 80 and Compose publishes it
// on LANDING_PORT (see docker-compose.selfhost.yml).
const port = Number(process.env.LANDING_PORT) || 30002;

export default defineConfig({
  server: { port },
  preview: { port },
  devToolbar: { enabled: false },
  integrations: [
    {
      name: "landing-production-url-guard",
      hooks: {
        "astro:config:setup": ({ command }) => {
          if (command !== "build") return;
          assertProductionUrl("PUBLIC_APP_URL");
          assertProductionUrl("PUBLIC_PLATFORM_URL");
        },
      },
    },
  ],
});
