import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";
import BalancedSequencer from "./test/balanced-sequencer";

export default defineConfig({
  plugins: [react()],
  test: {
    environment: "jsdom",
    globals: true,
    setupFiles: ["./test/setup.ts"],
    include: ["**/*.test.{ts,tsx}"],
    // The full run shares CPUs across ~11 jsdom workers, and the first render
    // of a heavy component can take well over vitest's 5s default under that
    // load. Heavy files take about 2s alone and up to ~10x that when the host
    // is busy, so the budget leaves room for that; a real hang still fails, just later.
    testTimeout: 60_000,
    hookTimeout: 60_000,
    sequence: { sequencer: BalancedSequencer },
  },
});
