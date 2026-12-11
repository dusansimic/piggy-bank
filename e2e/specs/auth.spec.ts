import { expect, logIn, test } from "../fixtures.ts";

test.describe("auth", () => {
	test.use({ storageState: undefined });

	test("login fails with a wrong password, then works", async ({
		page,
		creds,
	}) => {
		await page.goto("/login");
		await page.locator("#username").fill(creds.username);
		await page.locator("#password").fill("definitely-wrong");
		await page.getByRole("button", { name: "Log in" }).click();
		await expect(page.getByRole("alert")).toBeVisible();
		await expect(page).toHaveURL(/\/login/);

		await page.locator("#password").fill(creds.password);
		await page.getByRole("button", { name: "Log in" }).click();
		await expect(
			page.getByRole("heading", { name: "Dashboard" }),
		).toBeVisible();
	});

	test("a visitor without a session is sent to the login page", async ({
		page,
	}) => {
		await page.goto("/accounts");
		await expect(page).toHaveURL(/\/login/);
	});

	test("logout ends the session", async ({ page, creds }) => {
		await logIn(page, creds);
		await page.getByRole("button", { name: "Account menu" }).click();
		await page.getByRole("menuitem", { name: "Log out" }).click();
		await expect(page).toHaveURL(/\/login/);
		await page.goto("/accounts");
		await expect(page).toHaveURL(/\/login/);
	});

	test("revoking another session logs that browser out", async ({
		page,
		browser,
		baseURL,
		creds,
		extraHTTPHeaders,
	}) => {
		await logIn(page, creds);

		const other = await browser.newContext({
			baseURL,
			locale: "en-US",
			extraHTTPHeaders,
		});
		const otherPage = await other.newPage();
		await logIn(otherPage, creds);

		await page.goto("/settings");
		const sessions = page.getByRole("list").filter({ hasText: "Current" });
		await expect(sessions.getByRole("listitem")).toHaveCount(2);
		await sessions.getByRole("button", { name: /^Revoke session/ }).click();
		await page
			.getByRole("alertdialog")
			.getByRole("button", { name: "Revoke" })
			.click();
		await expect(sessions.getByRole("listitem")).toHaveCount(1);

		await otherPage.goto("/accounts");
		await expect(otherPage).toHaveURL(/\/login/);
		// The first browser is still logged in.
		await page.reload();
		await expect(page.getByRole("heading", { name: "Settings" })).toBeVisible();
		await other.close();
	});
});
