import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

export default defineConfig({
  resolve: {
    // Same double Vite's test mode aliases: the real @wailsio/runtime starts
    // DOM-gated timers (drag.js polls for a window every 50ms) that outlive
    // jsdom teardown and surface as an unhandled "window is not defined".
    alias: {
      "@wailsio/runtime": fileURLToPath(new URL("./src/test/wails-mock.ts", import.meta.url)),
    },
  },
  test: {
    // Pure logic runs in node; component tests opt into jsdom with a
    // `// @vitest-environment jsdom` docblock.
    environment: "node",
    include: ["src/**/*.test.ts", "src/**/*.test.tsx"],
  },
});
