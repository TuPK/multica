import { defineConfig, externalizeDepsPlugin } from "electron-vite";
import react from "@vitejs/plugin-react";

export default defineConfig({
  main: {
    plugins: [externalizeDepsPlugin()],
  },
  preload: {
    // The sandboxed preload script can only require electron and a few builtins,
    // so the toolkit helper is bundled into it, as in apps/desktop.
    plugins: [externalizeDepsPlugin({ exclude: ["@electron-toolkit/preload"] })],
  },
  renderer: {
    root: "src/renderer",
    build: {
      rollupOptions: { input: "src/renderer/index.html" },
    },
    plugins: [react()],
  },
});
