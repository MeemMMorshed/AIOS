import { defineConfig } from "@playwright/test";

export default defineConfig({
    testDir: "./tests",
    fullyParallel: false,
    workers: 1,
    timeout: 30000,
    use: {
        baseURL: "http://127.0.0.1:7409",
        viewport: { width: 1440, height: 1000 },
    },
    webServer: {
        command: "../bin/aiosweb --assets dist",
        url: "http://127.0.0.1:7409",
        reuseExistingServer: false,
        env: {
            AIOS_WEB_TOKEN: "browser-test-operator-token-at-least-32",
            AIOS_METRICS_TOKEN: "browser-test-metrics-token-at-least-32",
            AIOS_WEB_ADDRESS: "127.0.0.1:7409",
        },
    },
});
