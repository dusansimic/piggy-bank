import { expect, test, uid } from "../fixtures.ts";
import {
	createAccount,
	envelopeCard,
	openAccount,
	pickLineEnvelope,
} from "../helpers.ts";

async function deposit(
	page: import("@playwright/test").Page,
	amount: string,
	envelope: string,
) {
	await page.getByRole("button", { name: "Deposit" }).click();
	const dlg = page.getByRole("dialog");
	await dlg.getByLabel("Amount", { exact: true }).fill(amount);
	await dlg.getByLabel("Envelope for row 1").selectOption({ label: envelope });
	await dlg.getByLabel("Percent for row 1").fill("100");
	await dlg.getByRole("button", { name: "Add deposit" }).click();
	await expect(dlg).toBeHidden();
}

test("one expense over two accounts shows a subtotal per currency", async ({
	page,
}) => {
	const id = uid();
	const rsd = `Main ${id}`;
	const eur = `Travel ${id}`;
	await createAccount(page, {
		name: rsd,
		currency: "RSD",
		envelopes: ["Food", "Fun"],
	});
	await deposit(page, "50000", "Food");
	await createAccount(page, {
		name: eur,
		currency: "EUR",
		envelopes: ["Trip"],
	});
	await deposit(page, "100", "Trip");

	await page.goto("/expenses/new");
	await page.getByLabel("Description").fill(`Weekend ${id}`);
	await pickLineEnvelope(page.getByLabel("Envelope for line 1"), rsd, "Food");
	await page.getByLabel("Amount for line 1").fill("5000");
	await page.getByRole("button", { name: "Add line" }).click();
	await pickLineEnvelope(page.getByLabel("Envelope for line 2"), rsd, "Fun");
	await page.getByLabel("Amount for line 2").fill("20000");
	await page.getByRole("button", { name: "Add line" }).click();
	await pickLineEnvelope(page.getByLabel("Envelope for line 3"), eur, "Trip");
	await page.getByLabel("Amount for line 3").fill("20");

	const subtotals = page.getByTestId("subtotals");
	await expect(subtotals).toContainText("RSD 25,000.00");
	await expect(subtotals).toContainText("€20.00");
	await page.getByRole("button", { name: "Save expense" }).click();
	await expect(page.getByRole("heading", { name: "Expenses" })).toBeVisible();
	await expect(page.getByTestId("expense-row")).toHaveCount(1);

	await openAccount(page, rsd);
	await expect(envelopeCard(page, "Food")).toContainText("RSD 45,000.00");
	// Fun had no money: the balance goes negative and is shown in red.
	const fun = envelopeCard(page, "Fun");
	await expect(fun).toContainText("-RSD 20,000.00");
	await expect(fun.locator("[data-negative=true]")).toBeVisible();
	await expect(fun.locator("[data-negative=true]")).toHaveClass(/text-red-/);
});

test("the editor warns before a limit is exceeded", async ({ page }) => {
	const id = uid();
	const name = `Main ${id}`;
	await createAccount(page, { name, currency: "RSD", envelopes: ["Food"] });
	await deposit(page, "10000", "Food");
	await envelopeCard(page, "Food")
		.getByRole("button", { name: "Limits" })
		.click();
	const limits = page.getByRole("dialog");
	await limits.getByLabel("Period").selectOption({ label: "Calendar month" });
	await limits.getByLabel("Limit", { exact: true }).fill("6000");
	await limits.getByRole("button", { name: "Add limit" }).click();
	await expect(limits.getByRole("progressbar")).toBeVisible();
	await page.keyboard.press("Escape");

	await page.goto("/expenses/new");
	await page.getByLabel("Description").fill(`Groceries ${id}`);
	await pickLineEnvelope(page.getByLabel("Envelope for line 1"), name, "Food");
	await page.getByLabel("Amount for line 1").fill("8000");
	const hint = page.getByTestId("limit-hint");
	await expect(hint).toBeVisible();
	await expect(hint).toHaveAttribute("data-status", "over");
	await expect(hint).toContainText("RSD 8,000.00 of RSD 6,000.00");
});
