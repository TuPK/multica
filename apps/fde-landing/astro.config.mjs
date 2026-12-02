import { defineConfig } from "astro/config";

// Next free port after the landing page (30002) and the platform webhook (30003).
// FDE_LANDING_PORT overrides it for `astro dev` and `astro preview`; the Docker
// image listens on 80.
const port = Number(process.env.FDE_LANDING_PORT) || 30004;

export default defineConfig({
  server: { port },
  preview: { port },
  devToolbar: { enabled: false },
});
