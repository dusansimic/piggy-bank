import { expect, test, uid } from "../fixtures.ts";
import { createAccount, envelopeCard, openAccount } from "../helpers.ts";

test("creates RSD and EUR accounts with envelopes", async ({ page }) => {
	const id = uid();
	await createAccount(page, {
		name: `Main ${id}`,
		currency: "RSD",
		envelopes: ["Rent", "Food"],
	});
	await createAccount(page, {
		name: `Travel ${id}`,
		currency: "EUR",
		envelopes: ["Trip"],
	});

	await expect(envelopeCard(page, "Trip")).toBeVisible();
	await page.goto("/accounts");
	await expect(page.getByText(`Main ${id}`, { exact: true })).toBeVisible();
	await expect(page.getByText(`Travel ${id}`, { exact: true })).toBeVisible();

	await openAccount(page, `Main ${id}`);
	await expect(envelopeCard(page, "Rent")).toBeVisible();
	await expect(envelopeCard(page, "Food")).toBeVisible();
});

test("archiving an envelope with a balance shows an error", async ({
	page,
}) => {
	const id = uid();
	const name = `Main ${id}`;
	await createAccount(page, {
		name,
		currency: "RSD",
		envelopes: ["Rent", "Food"],
	});
	// Opening balances are only possible on creation, so put money in with a deposit.
	await page.getByRole("button", { name: "Deposit" }).click();
	const dlg = page.getByRole("dialog");
	await dlg.getByLabel("Amount", { exact: true }).fill("1000");
	await dlg.getByLabel("Envelope for row 1").selectOption({ label: "Rent" });
	await dlg.getByLabel("Percent for row 1").fill("100");
	await dlg.getByRole("button", { name: "Add deposit" }).click();
	await expect(dlg).toBeHidden();

	const rent = envelopeCard(page, "Rent");
	await expect(rent).toContainText("1,000.00");
	await page.getByRole("button", { name: "Actions for Rent" }).click();
	await page.getByRole("menuitem", { name: "Archive" }).click();
	await page
		.getByRole("alertdialog")
		.getByRole("button", { name: "Archive" })
		.click();
	await expect(page.getByRole("alert").first()).toContainText("balance");
	await expect(rent).toBeVisible();

	// An empty envelope can be archived.
	await page.keyboard.press("Escape");
	await page.getByRole("button", { name: "Actions for Food" }).click();
	await page.getByRole("menuitem", { name: "Archive" }).click();
	await page
		.getByRole("alertdialog")
		.getByRole("button", { name: "Archive" })
		.click();
	await expect(envelopeCard(page, "Food")).toHaveCount(0);
});
