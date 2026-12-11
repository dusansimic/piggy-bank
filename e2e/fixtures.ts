import { randomBytes } from "node:crypto";
import { test as base, expect } from "@playwright/test";
import { appExec } from "./compose.ts";

export type Creds = { username: string; password: string };

type Fixtures = {
	/** A new user, created with the CLI inside the app container. Unique per test. */
	creds: Creds;
};

/** Unique, readable suffix for names so tests never collide. */
export function uid(): string {
	return randomBytes(4).toString("hex");
}

export async function logIn(
	page: import("@playwright/test").Page,
	creds: Creds,
): Promise<void> {
	await page.goto("/login");
	await page.locator("#username").fill(creds.username);
	await page.locator("#password").fill(creds.password);
	await page.getByRole("button", { name: "Log in" }).click();
	await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
}

// "page" is logged in: the storage state comes from one UI login per test.
// Tests that need a logged-out browser call test.use({ storageState: undefined }).
// The app limits login attempts per client IP (5 per minute) and all tests come from one IP.
// compose.e2e.yaml sets TRUST_PROXY=true, so every test sends its own X-Forwarded-For address.
export const test = base.extend<Fixtures>({
	// biome-ignore lint/correctness/noEmptyPattern: Playwright needs a destructuring pattern here
	extraHTTPHeaders: async ({}, use) => {
		const b = randomBytes(3);
		await use({ "X-Forwarded-For": `10.${b[0]}.${b[1]}.${b[2]}` });
	},
	// biome-ignore lint/correctness/noEmptyPattern: Playwright needs a destructuring pattern here
	creds: async ({}, use) => {
		const creds = {
			username: `e2e-${uid()}`,
			password: `pw-${uid()}-${uid()}`,
		};
		appExec(
			["/piggybank", "user", "create", "--username", creds.username],
			`${creds.password}\n`,
		);
		await use(creds);
	},
	storageState: async ({ creds, browser, baseURL, extraHTTPHeaders }, use) => {
		const context = await browser.newContext({
			baseURL,
			locale: "en-US",
			extraHTTPHeaders,
		});
		const page = await context.newPage();
		await logIn(page, creds);
		const state = await context.storageState();
		await context.close();
		await use(state);
	},
});

export { expect };
