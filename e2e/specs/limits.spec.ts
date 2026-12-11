import { expect, test, uid } from "../fixtures.ts";
import {
	createAccount,
	envelopeCard,
	openAccount,
	pickLineEnvelope,
} from "../helpers.ts";

test("week and month limits show bars that turn warning and over", async ({
	page,
}) => {
	const id = uid();
	const name = `Main ${id}`;
	await createAccount(page, { name, currency: "RSD", envelopes: ["Food"] });
	await page.getByRole("button", { name: "Deposit" }).click();
	const dep = page.getByRole("dialog");
	await dep.getByLabel("Amount", { exact: true }).fill("100000");
	await dep.getByLabel("Envelope for row 1").selectOption({ label: "Food" });
	await dep.getByLabel("Percent for row 1").fill("100");
	await dep.getByRole("button", { name: "Add deposit" }).click();
	await expect(dep).toBeHidden();

	await envelopeCard(page, "Food")
		.getByRole("button", { name: "Limits" })
		.click();
	let dlg = page.getByRole("dialog");
	await dlg.getByLabel("Period").selectOption({ label: "Calendar week" });
	await dlg.getByLabel("Limit", { exact: true }).fill("10000");
	await dlg.getByRole("button", { name: "Add limit" }).click();
	await expect(dlg.getByRole("progressbar")).toHaveCount(1);
	await dlg.getByLabel("Period").selectOption({ label: "Calendar month" });
	await dlg.getByLabel("Limit", { exact: true }).fill("20000");
	await dlg.getByRole("button", { name: "Add limit" }).click();
	await expect(dlg.getByRole("progressbar")).toHaveCount(2);
	await page.keyboard.press("Escape");

	async function spend(amount: string, desc: string) {
		await page.goto("/expenses/new");
		await page.getByLabel("Description").fill(desc);
		await pickLineEnvelope(
			page.getByLabel("Envelope for line 1"),
			name,
			"Food",
		);
		await page.getByLabel("Amount for line 1").fill(amount);
		await page.getByRole("button", { name: "Save expense" }).click();
		await expect(page.getByRole("heading", { name: "Expenses" })).toBeVisible();
	}
	async function bars() {
		await openAccount(page, name);
		await envelopeCard(page, "Food")
			.getByRole("button", { name: "Limits" })
			.click();
		dlg = page.getByRole("dialog");
		return dlg;
	}

	// 9 000 of 10 000 (week) = 90 %: warning. 9 000 of 20 000 (month) = 45 %: ok.
	await spend("9000", `Shop A ${id}`);
	let d = await bars();
	await expect(d.locator("[data-status=warning]")).toHaveCount(1);
	await expect(d.locator("[data-status=ok]")).toHaveCount(1);
	await page.keyboard.press("Escape");

	// 12 000 of 10 000 (week): over. 12 000 of 20 000 (month): ok.
	await spend("3000", `Shop B ${id}`);
	d = await bars();
	await expect(d.locator("[data-status=over]")).toHaveCount(1);
	await expect(d.locator("[data-status=ok]")).toHaveCount(1);
});
