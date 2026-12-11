import type { Page } from "@playwright/test";
import { appExec } from "../compose.ts";
import { expect, test, uid } from "../fixtures.ts";

// Login with a generic OIDC provider (OAUTH_MOCK_* in compose.e2e.yaml) against
// navikt/mock-oauth2-server with its interactive login form.
test.describe("oidc login", () => {
	test.use({ storageState: undefined });

	test.beforeAll(async () => {
		// The mock server needs a few seconds to start. The app does not wait for it.
		const url = `http://127.0.0.1:${process.env.E2E_OIDC_PORT}/e2e/.well-known/openid-configuration`;
		await expect
			.poll(async () => (await fetch(url).catch(() => null))?.status, {
				timeout: 30_000,
			})
			.toBe(200);
	});

	/** Clicks the provider button and signs in at the mock provider. */
	async function signInAtProvider(
		page: Page,
		claims: Record<string, unknown>,
	): Promise<void> {
		await page.goto("/login");
		await page.getByRole("link", { name: "Continue with Mock IdP" }).click();
		await page.locator("input[name=username]").fill(`sub-${uid()}`);
		await page.locator("textarea[name=claims]").fill(JSON.stringify(claims));
		await page.getByRole("button", { name: "Sign-in" }).click();
	}

	test("an invited user logs in with the provider", async ({ page, creds }) => {
		const email = `oidc-${uid()}@example.com`;
		appExec([
			"/piggybank",
			"user",
			"link",
			"--username",
			creds.username,
			"--oauth",
			`mock:${email}`,
		]);

		await signInAtProvider(page, { email, email_verified: true });
		await expect(
			page.getByRole("heading", { name: "Dashboard" }),
		).toBeVisible();
	});

	test("an unknown identity is not linked", async ({ page }) => {
		await signInAtProvider(page, {
			email: `nobody-${uid()}@example.com`,
			email_verified: true,
		});
		await expect(page).toHaveURL(/\/login\?error=not_linked/);
		await expect(page.getByRole("alert")).toContainText(/not linked/i);
	});

	test("an unverified email cannot claim an invite", async ({
		page,
		creds,
	}) => {
		const email = `oidc-${uid()}@example.com`;
		appExec([
			"/piggybank",
			"user",
			"link",
			"--username",
			creds.username,
			"--oauth",
			`mock:${email}`,
		]);

		await signInAtProvider(page, { email, email_verified: false });
		await expect(page).toHaveURL(/\/login\?error=not_linked/);
	});
});
