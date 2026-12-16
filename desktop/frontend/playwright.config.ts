import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: "./e2e",
  timeout: 30_000,
  fullyParallel: false,
  reporter: "list",
  use: {
    baseURL: "http://127.0.0.1:9247",
    trace: "retain-on-failure",
  },
  webServer: {
    command: "npm run dev -- --mode test",
    url: "http://127.0.0.1:9247",
    reuseExistingServer: !process.env.CI,
    env: { WAILS_VITE_PORT: "9247" },
  },
});
