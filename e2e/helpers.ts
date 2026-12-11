import { expect, type Locator, type Page } from "@playwright/test";

/** Opens /accounts and creates an account with envelopes through the dialog. */
export async function createAccount(
	page: Page,
	opts: { name: string; currency: string; envelopes: string[] },
): Promise<void> {
	await page.goto("/accounts");
	await page.getByRole("button", { name: "New account" }).click();
	const dlg = page.getByRole("dialog");
	await dlg.getByLabel("Name", { exact: true }).fill(opts.name);
	await dlg.getByLabel("Filter currencies").fill(opts.currency);
	await dlg.getByLabel("Currency", { exact: true }).selectOption(opts.currency);
	for (const [i, env] of opts.envelopes.entries()) {
		if (i > 0) await dlg.getByRole("button", { name: "Add envelope" }).click();
		await dlg.getByLabel(`Envelope name ${i + 1}`).fill(env);
	}
	await dlg.getByRole("button", { name: "Create account" }).click();
	await expect(page.getByRole("heading", { name: opts.name })).toBeVisible();
}

/** Opens the account page from the account list. */
export async function openAccount(page: Page, name: string): Promise<void> {
	await page.goto("/accounts");
	await page.getByText(name, { exact: true }).click();
	await expect(page.getByRole("heading", { name })).toBeVisible();
}

export type AllocationRow = { envelope: string } & (
	| { fixed: string }
	| { percent: string }
);

/** Fills the allocation rows of the (already open) deposit dialog. */
export async function fillAllocation(
	dlg: Locator,
	rows: AllocationRow[],
): Promise<void> {
	for (const [i, row] of rows.entries()) {
		if (i > 0) await dlg.getByRole("button", { name: "Add row" }).click();
		await dlg
			.getByLabel(`Envelope for row ${i + 1}`)
			.selectOption({ label: row.envelope });
		if ("fixed" in row) {
			await dlg.getByRole("radio", { name: "Fixed" }).nth(i).click();
			await dlg.getByLabel(`Fixed amount for row ${i + 1}`).fill(row.fixed);
		} else {
			await dlg.getByLabel(`Percent for row ${i + 1}`).fill(row.percent);
		}
	}
}

/** Envelope card of the account page, found by envelope name. */
export function envelopeCard(page: Page, name: string): Locator {
	return page
		.getByTestId("envelope-card")
		.filter({ has: page.getByText(name, { exact: true }) });
}

/**
 * Selects an envelope in an expense line. Options are grouped by account,
 * so the value is looked up through the optgroup label "<account> (<currency>)".
 */
export async function pickLineEnvelope(
	select: Locator,
	account: string,
	envelope: string,
): Promise<void> {
	const value = await select.evaluate(
		(el, [a, e]) => {
			const group = [...el.querySelectorAll("optgroup")].find((g) =>
				g.label.startsWith(`${a} (`),
			);
			const option = [...(group?.querySelectorAll("option") ?? [])].find(
				(o) => o.textContent === e,
			);
			if (!option) throw new Error(`no option ${e} in ${a}`);
			return (option as HTMLOptionElement).value;
		},
		[account, envelope],
	);
	await select.selectOption(value);
}
