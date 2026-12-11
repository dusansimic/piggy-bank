import { expect, test, uid } from "../fixtures.ts";
import { createAccount } from "../helpers.ts";

test("reloading a deep link returns the SPA", async ({ page }) => {
	const name = `Main ${uid()}`;
	await createAccount(page, { name, currency: "RSD", envelopes: ["Food"] });
	await expect(page).toHaveURL(/\/accounts\/[0-9a-f-]+$/);
	const url = page.url();
	const res = await page.request.get(url);
	expect(res.status()).toBe(200);
	expect(res.headers()["content-type"]).toContain("text/html");
	expect(res.headers()["cache-control"]).toBe("no-cache");

	await page.reload();
	await expect(page.getByRole("heading", { name })).toBeVisible();
});

test("hashed assets are immutable and API paths are not served as the SPA", async ({
	page,
	request,
}) => {
	await page.goto("/");
	const asset = await page.evaluate(
		() =>
			document.querySelector<HTMLScriptElement>("script[src^='/assets/']")
				?.src ?? "",
	);
	expect(asset).not.toBe("");
	const res = await request.get(asset);
	expect(res.headers()["cache-control"]).toBe(
		"public, max-age=31536000, immutable",
	);

	const missing = await request.get("/assets/does-not-exist.js");
	expect(missing.status()).toBe(404);

	const api = await request.get("/piggybank.v1.NoSuchService/NoMethod");
	expect(api.headers()["content-type"] ?? "").not.toContain("text/html");
	const health = await request.get("/healthz");
	expect(health.status()).toBe(200);
});
