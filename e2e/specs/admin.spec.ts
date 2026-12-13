import type { Page } from "@playwright/test";
import { appExec } from "../compose.ts";
import { expect, logIn, test, uid } from "../fixtures.ts";

// Admin UI: identity providers and user creation. The tests log in as an admin
// made with the CLI. Each test uses its own names, so tests can run in parallel.
test.describe("admin ui", () => {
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

	/** Creates an admin with the CLI and logs in through the login form. */
	async function logInAsAdmin(page: Page): Promise<void> {
		const admin = {
			username: `adm-${uid()}`,
			password: `pw-${uid()}-${uid()}`,
		};
		appExec(
			["/piggybank", "user", "create", "--username", admin.username, "--admin"],
			`${admin.password}\n`,
		);
		await logIn(page, admin);
	}

	async function logOut(page: Page): Promise<void> {
		await page.getByRole("button", { name: "Account menu" }).click();
		await page.getByRole("menuitem", { name: "Log out" }).click();
		await expect(page).toHaveURL(/\/login/);
	}

	test("admin adds an OIDC provider and an invited user logs in with it", async ({
		page,
	}) => {
		const name = `mockui${uid()}`;
		const displayName = `Mock UI ${name}`;
		const username = `inv-${uid()}`;
		const email = `invite-${uid()}@example.com`;

		await logInAsAdmin(page);
		await page.goto("/admin");
		await page.getByRole("tab", { name: "Identity providers" }).click();

		// Same issuer, client ID and secret as the env provider "mock" in compose.e2e.yaml.
		await page.getByRole("button", { name: "Add provider" }).click();
		const dlg = page.getByRole("dialog");
		await dlg.locator("#idp-name").fill(name);
		await dlg.locator("#idp-display-name").fill(displayName);
		await dlg
			.locator("#idp-issuer")
			.fill(`http://mock-oidc:${process.env.E2E_OIDC_PORT}/e2e`);
		await dlg.getByRole("button", { name: "Test", exact: true }).click();
		await expect(dlg.getByRole("status")).toHaveText(/^OK/);
		await dlg.locator("#idp-client-id").fill("piggy-e2e");
		await dlg.locator("#idp-client-secret").fill("e2e-only-client-secret");
		await expect(dlg.locator("#idp-callback")).toHaveValue(
			new RegExp(`/auth/${name}/callback$`),
		);
		await dlg.getByRole("button", { name: "Add provider" }).click();
		await expect(page.getByRole("dialog")).toBeHidden();
		await expect(page.getByText(displayName)).toBeVisible();

		// A new user with an invite for that provider.
		await page.getByRole("tab", { name: "Users" }).click();
		await page.getByRole("button", { name: "New user" }).click();
		const userDlg = page.getByRole("dialog");
		await userDlg.locator("#new-user-name").fill(username);
		await userDlg.locator("#new-user-use-password").uncheck();
		await userDlg.locator("#new-user-use-invite").check();
		await userDlg
			.locator("#new-user-provider")
			.selectOption({ label: displayName });
		await userDlg.locator("#new-user-email").fill(email);
		await userDlg.getByRole("button", { name: "Create user" }).click();
		await expect(page.getByRole("dialog")).toBeHidden();
		await expect(page.getByText(username, { exact: true })).toBeVisible();

		await logOut(page);
		await page
			.getByRole("link", { name: `Continue with ${displayName}` })
			.click();
		await page.locator("input[name=username]").fill(`sub-${uid()}`);
		await page
			.locator("textarea[name=claims]")
			.fill(JSON.stringify({ email, email_verified: true }));
		await page.getByRole("button", { name: "Sign-in" }).click();
		await expect(
			page.getByRole("heading", { name: "Dashboard" }),
		).toBeVisible();
	});

	test("admin creates a password user who logs in", async ({ page }) => {
		const user = { username: `pwu-${uid()}`, password: `pw-${uid()}-${uid()}` };

		await logInAsAdmin(page);
		await page.goto("/admin");
		await page.getByRole("button", { name: "New user" }).click();
		const dlg = page.getByRole("dialog");
		await dlg.locator("#new-user-name").fill(user.username);
		await dlg.locator("#new-user-password").fill(user.password);
		await dlg.getByRole("button", { name: "Create user" }).click();
		await expect(page.getByRole("dialog")).toBeHidden();
		await expect(page.getByText(user.username, { exact: true })).toBeVisible();

		await logOut(page);
		await logIn(page, user);
	});
});
