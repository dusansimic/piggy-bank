import { defineConfig, devices } from "@playwright/test";

const port = process.env.E2E_PORT;
if (!port) {
	throw new Error("E2E_PORT is not set. Run the tests with: mise run test:e2e");
}
if (!process.env.E2E_OIDC_PORT) {
	throw new Error(
		"E2E_OIDC_PORT is not set. Run the tests with: mise run test:e2e",
	);
}
const ci = Boolean(process.env.CI);

// The stack (Compose) is started by the mise task, so there is no webServer here.
export default defineConfig({
	testDir: "./specs",
	timeout: 60_000,
	expect: { timeout: 10_000 },
	fullyParallel: true,
	forbidOnly: ci,
	retries: ci ? 1 : 0,
	workers: ci ? 2 : undefined,
	reporter: [["list"], ["html", { open: "never" }]],
	use: {
		baseURL: `http://localhost:${port}`,
		locale: "en-US",
		// The mock OIDC provider has one issuer URL (http://mock-oidc:<port>) for the app
		// container and for the browser. The browser reaches it on the published port.
		launchOptions: { args: ["--host-resolver-rules=MAP mock-oidc 127.0.0.1"] },
		trace: "retain-on-failure",
		screenshot: "only-on-failure",
	},
	projects: [
		{
			name: "chromium-desktop",
			use: {
				...devices["Desktop Chrome"],
				viewport: { width: 1280, height: 800 },
			},
		},
		{ name: "mobile-pixel-7", use: { ...devices["Pixel 7"] } },
	],
});
