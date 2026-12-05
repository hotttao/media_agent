import { defineConfig, devices } from "@playwright/test";
export default defineConfig({
  testDir: "./e2e/session",
  fullyParallel: false,
  workers: 1,
  reporter: [["list"]],
  outputDir: "e2e/test-results/session",
  webServer: {
    command: "node_modules/.bin/vite --host 127.0.0.1 --port 5186 --strictPort",
    url: "http://127.0.0.1:5186",
    reuseExistingServer: !process.env.CI,
  },
  use: {
    ...devices["Desktop Chrome"],
    baseURL: "http://127.0.0.1:5186",
    channel: "chrome",
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
  },
});
