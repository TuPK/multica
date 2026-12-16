import { defineConfig } from "vitest/config";

// Main-process logic runs in node. Renderer tests opt into jsdom per file.
export default defineConfig({
  test: {
    include: ["src/**/*.test.{ts,tsx}", "scripts/**/*.test.mjs"],
    environment: "node",
    setupFiles: ["./test/setup.ts"],
    passWithNoTests: true,
  },
});
