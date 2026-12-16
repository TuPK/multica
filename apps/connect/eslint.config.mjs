import globals from "globals";
import reactConfig from "@delegora/eslint-config/react";

export default [
  ...reactConfig,
  { ignores: ["out/", "dist/", "resources/"] },
  {
    files: ["scripts/**/*.{mjs,js,cjs}"],
    languageOptions: { globals: { ...globals.node } },
  },
];
