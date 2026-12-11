import { expect, test, uid } from "../fixtures.ts";
import { createAccount, envelopeCard, fillAllocation } from "../helpers.ts";

const rows = [
	{ envelope: "Rent", fixed: "40000" },
	{ envelope: "Food", percent: "50" },
	{ envelope: "Fun", percent: "30" },
	{ envelope: "Savings", percent: "20" },
];

test("example A: preview equals the saved balances", async ({ page }) => {
	await createAccount(page, {
		name: `Main ${uid()}`,
		currency: "RSD",
		envelopes: ["Rent", "Food", "Fun", "Savings"],
	});
	await page.getByRole("button", { name: "Deposit" }).click();
	const dlg = page.getByRole("dialog");
	await dlg.getByLabel("Amount", { exact: true }).fill("100000");
	await fillAllocation(dlg, rows);

	await expect(dlg.getByTestId("row-result")).toHaveText([
		"RSD 40,000.00",
		"RSD 30,000.00",
		"RSD 18,000.00",
		"RSD 12,000.00",
	]);
	await dlg.getByRole("button", { name: "Add deposit" }).click();
	await expect(dlg).toBeHidden();

	await expect(envelopeCard(page, "Rent")).toContainText("RSD 40,000.00");
	await expect(envelopeCard(page, "Food")).toContainText("RSD 30,000.00");
	await expect(envelopeCard(page, "Fun")).toContainText("RSD 18,000.00");
	await expect(envelopeCard(page, "Savings")).toContainText("RSD 12,000.00");
});

test("saves a preset and loads it in a new deposit", async ({ page }) => {
	await createAccount(page, {
		name: `Main ${uid()}`,
		currency: "RSD",
		envelopes: ["Food", "Fun"],
	});
	await page.getByRole("button", { name: "Deposit" }).click();
	let dlg = page.getByRole("dialog");
	await dlg.getByLabel("Amount", { exact: true }).fill("100");
	await fillAllocation(dlg, [
		{ envelope: "Food", percent: "12.5" },
		{ envelope: "Fun", percent: "87.5" },
	]);
	await dlg.getByRole("button", { name: "Save as preset" }).click();
	await dlg.getByLabel("Preset name").fill("Split one");
	await dlg.getByRole("button", { name: "Save preset" }).click();
	await expect(dlg.getByLabel("Load preset")).toBeVisible();
	await dlg.getByRole("button", { name: "Add deposit" }).click();
	await expect(dlg).toBeHidden();

	await page.getByRole("button", { name: "Deposit" }).click();
	dlg = page.getByRole("dialog");
	await dlg.getByLabel("Load preset").selectOption({ label: "Split one" });
	await expect(dlg.getByLabel("Percent for row 1")).toHaveValue("12.5");
	await expect(dlg.getByLabel("Percent for row 2")).toHaveValue("87.5");
});
