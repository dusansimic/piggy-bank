import type { Page } from "@playwright/test";
import { expect, test, uid } from "../fixtures.ts";
import { createAccount, pickLineEnvelope } from "../helpers.ts";

// The e2e app runs with TZ=UTC, so users get the UTC zone and "today" is the UTC date.
const MONTHS = [
	"Jan",
	"Feb",
	"Mar",
	"Apr",
	"May",
	"Jun",
	"Jul",
	"Aug",
	"Sep",
	"Oct",
	"Nov",
	"Dec",
];

function iso(d: Date): string {
	return d.toISOString().slice(0, 10);
}

/** Display format of the app: "7 Dec 2026". */
function display(isoDate: string): string {
	const [y, m, d] = isoDate.split("-").map(Number);
	return `${d} ${MONTHS[(m ?? 1) - 1]} ${y}`;
}

function utcToday(): Date {
	const n = new Date();
	return new Date(
		Date.UTC(n.getUTCFullYear(), n.getUTCMonth(), n.getUTCDate()),
	);
}

function addDays(d: Date, days: number): Date {
	return new Date(d.getTime() + days * 86_400_000);
}

/**
 * Date `monthsBack` months ago on a day that exists in every month (at most the 28th),
 * and not after today's day number, so each month counts as one occurrence up to today.
 */
function monthsAgo(monthsBack: number): { start: string; day: number } {
	const t = utcToday();
	const day = Math.min(t.getUTCDate(), 28);
	const d = new Date(
		Date.UTC(t.getUTCFullYear(), t.getUTCMonth() - monthsBack, day),
	);
	return { start: iso(d), day };
}

/** The same day number one month after `isoDate` (day is at most 28, so no clamping). */
function nextMonth(isoDate: string): string {
	const [y, m, d] = isoDate.split("-").map(Number);
	return iso(new Date(Date.UTC(y ?? 0, m ?? 1, d ?? 1)));
}

async function setup(page: Page, id: string) {
	const account = `Main ${id}`;
	await createAccount(page, {
		name: account,
		currency: "RSD",
		envelopes: ["Rent"],
	});
	return account;
}

async function newRule(
	page: Page,
	opts: {
		description: string;
		account: string;
		startOn: string;
		repeats?: string;
	},
) {
	await page.goto("/recurring/new");
	await expect(
		page.getByRole("heading", { name: "New recurring expense" }),
	).toBeVisible();
	await page.getByLabel("Description").fill(opts.description);
	await page.getByLabel("Repeats").selectOption(opts.repeats ?? "monthly");
	await page.getByLabel("Start date").fill(opts.startOn);
	await pickLineEnvelope(
		page.getByLabel("Envelope for line 1"),
		opts.account,
		"Rent",
	);
	await page.getByLabel("Amount for line 1").fill("1000");
}

async function saveRule(page: Page) {
	await page.getByRole("button", { name: "Save rule" }).click();
	await expect(
		page.getByRole("heading", { name: "Recurring", exact: true }),
	).toBeVisible();
}

test("a rule that started months ago creates the missed expenses", async ({
	page,
}) => {
	const id = uid();
	const account = await setup(page, id);
	const description = `Rent ${id}`;
	const { start, day } = monthsAgo(3);

	await newRule(page, { description, account, startOn: start });
	await expect(page.getByTestId("missed-hint")).toBeVisible();
	await saveRule(page);

	// Months -3, -2, -1 and the current month (the day number is not after today) = 4 expenses.
	const rows = () =>
		page.getByTestId("expense-row").filter({ hasText: description });
	await expect(async () => {
		await page.goto("/expenses");
		await expect(rows()).toHaveCount(4, { timeout: 2_000 });
	}).toPass({ timeout: 25_000, intervals: [1_000, 2_000] });
	await expect(
		rows().getByRole("link", { name: "Recurring rule of this expense" }),
	).toHaveCount(4);

	const link = rows()
		.first()
		.getByRole("link", { name: "Recurring rule of this expense" });
	await link.click();
	await expect(
		page.getByRole("heading", { name: "Edit recurring expense" }),
	).toBeVisible();
	await expect(page.getByLabel("Description")).toHaveValue(description);

	await page.goto("/recurring");
	const next = nextMonth(
		iso(
			new Date(
				Date.UTC(utcToday().getUTCFullYear(), utcToday().getUTCMonth(), day),
			),
		),
	);
	await expect(
		page
			.getByTestId("recurring-row")
			.filter({ hasText: description })
			.getByTestId("next-run"),
	).toHaveText(`Next: ${display(next)}`);
});

test("pause, resume and skip next", async ({ page }) => {
	const id = uid();
	const account = await setup(page, id);
	const description = `Gym ${id}`;
	const start = iso(addDays(utcToday(), 5));
	await newRule(page, { description, account, startOn: start });
	await saveRule(page);

	const row = page
		.getByTestId("recurring-row")
		.filter({ hasText: description });
	await expect(row.getByTestId("next-run")).toHaveText(
		`Next: ${display(start)}`,
	);

	await row.getByRole("button", { name: "Pause" }).click();
	await expect(row.getByText("Paused", { exact: true })).toBeVisible();
	await row.getByRole("button", { name: "Resume" }).click();
	await expect(row.getByText("Paused", { exact: true })).toHaveCount(0);

	await row.getByRole("button", { name: "Skip next" }).click();
	await expect(row.getByTestId("next-run")).toHaveText(
		`Next: ${display(nextMonth(start))}`,
	);
});

test("upcoming rules show on the dashboard with the editor's preview dates", async ({
	page,
}) => {
	const id = uid();
	const account = await setup(page, id);
	const description = `Sub ${id}`;
	const start = iso(addDays(utcToday(), 2));
	await newRule(page, {
		description,
		account,
		startOn: start,
		repeats: "weekly",
	});

	const preview = page.getByTestId("schedule-preview").locator("li[data-date]");
	await expect(preview.first()).toHaveAttribute("data-date", start);
	const previewDates = await preview.evaluateAll((els) =>
		els.map((e) => e.getAttribute("data-date") ?? ""),
	);
	const limit = iso(addDays(utcToday(), 14));
	const expected = previewDates.filter((d) => d <= limit);
	expect(expected.length).toBeGreaterThanOrEqual(2);
	await saveRule(page);

	await page.goto("/");
	const rows = page
		.getByTestId("upcoming-card")
		.getByTestId("upcoming-row")
		.filter({ hasText: description });
	await expect(rows).toHaveCount(expected.length);
	const shown = await rows.evaluateAll((els) =>
		els.map((e) => e.getAttribute("data-date") ?? ""),
	);
	expect(shown).toEqual(expected);
});

test("deleting a rule keeps the expenses it created", async ({ page }) => {
	const id = uid();
	const account = await setup(page, id);
	const description = `Old ${id}`;
	await newRule(page, { description, account, startOn: monthsAgo(2).start });
	await saveRule(page);

	const expenses = () =>
		page.getByTestId("expense-row").filter({ hasText: description });
	await expect(async () => {
		await page.goto("/expenses");
		await expect(expenses()).toHaveCount(3, { timeout: 2_000 });
	}).toPass({ timeout: 25_000, intervals: [1_000, 2_000] });

	await page.goto("/recurring");
	const row = page
		.getByTestId("recurring-row")
		.filter({ hasText: description });
	await row.getByRole("button", { name: "Delete" }).click();
	await page
		.getByRole("alertdialog")
		.getByRole("button", { name: "Delete" })
		.click();
	await expect(row).toHaveCount(0);

	await page.goto("/expenses");
	await expect(expenses()).toHaveCount(3);
	await expenses().first().click();
	await expect(
		page.getByRole("button", { name: "Save expense" }),
	).toBeVisible();
});
