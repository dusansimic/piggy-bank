import { create } from "@bufbuild/protobuf";
import { createRouterTransport } from "@connectrpc/connect";
import { screen, within } from "@testing-library/react";
import { DashboardPage, sortUsages } from "@/features/dashboard/dashboard-page";
import { AccountService } from "@/gen/piggybank/v1/account_pb";
import { LimitPeriod } from "@/gen/piggybank/v1/common_pb";
import { CurrencyService } from "@/gen/piggybank/v1/currency_pb";
import { LimitService, LimitUsageSchema } from "@/gen/piggybank/v1/limit_pb";
import {
	type ListUpcomingRequest,
	RecurringExpenseService,
} from "@/gen/piggybank/v1/recurring_expense_pb";
import { CURRENCIES } from "@/test/fixtures";
import { renderWithProviders } from "@/test/render";

const usage = (id: string, spent: bigint, limit: bigint) =>
	create(LimitUsageSchema, {
		limitId: id,
		period: LimitPeriod.MONTH,
		spent: { amountMinor: spent, currencyCode: "RSD" },
		limit: { amountMinor: limit, currencyCode: "RSD" },
	});

describe("sortUsages", () => {
	it("puts over first, then warning, then ok", () => {
		const sorted = sortUsages([
			usage("ok", 10n, 100n),
			usage("warn", 90n, 100n),
			usage("over", 150n, 100n),
			usage("over2", 200n, 100n),
		]);
		expect(sorted.map((u) => u.limitId)).toEqual([
			"over2",
			"over",
			"warn",
			"ok",
		]);
	});
});

function setupDashboard(occurrences: unknown[]) {
	const requests: ListUpcomingRequest[] = [];
	const transport = createRouterTransport(({ service }) => {
		service(CurrencyService, {
			listCurrencies: () => ({ currencies: CURRENCIES }),
		});
		service(AccountService, { listAccounts: () => ({ accounts: [] }) });
		service(LimitService, { listLimitUsage: () => ({ usages: [] }) });
		service(RecurringExpenseService, {
			listUpcoming: (req) => {
				requests.push(req);
				return { occurrences } as never;
			},
		});
	});
	renderWithProviders(<DashboardPage />, { transport });
	return requests;
}

describe("DashboardPage upcoming card", () => {
	it("lists the next 14 days with date, description and amounts", async () => {
		const requests = setupDashboard([
			{
				recurringExpenseId: "r1",
				occursOn: "2026-12-12",
				description: "Gym",
				subtotals: [
					{ amountMinor: 1_500n, currencyCode: "RSD" },
					{ amountMinor: 500n, currencyCode: "EUR" },
				],
			},
			{
				recurringExpenseId: "r2",
				occursOn: "2026-12-20",
				description: "Rent",
				subtotals: [{ amountMinor: 100_000n, currencyCode: "RSD" }],
			},
		]);
		const rows = await screen.findAllByTestId("upcoming-row");
		expect(requests[0]?.days).toBe(14);
		expect(rows.map((r) => r.getAttribute("data-date"))).toEqual([
			"2026-12-12",
			"2026-12-20",
		]);
		expect(within(rows[0] as HTMLElement).getByText("Gym")).toHaveAttribute(
			"href",
			"/recurring/r1",
		);
		expect(rows[0]).toHaveTextContent("Sat 12 Dec");
		expect(rows[0]).toHaveTextContent("15.00");
		expect(rows[0]).toHaveTextContent("5.00");
		expect(screen.getByRole("link", { name: "All recurring" })).toHaveAttribute(
			"href",
			"/recurring",
		);
	});

	it("shows an empty state", async () => {
		setupDashboard([]);
		expect(
			await screen.findByText("Nothing due in the next 14 days."),
		).toBeInTheDocument();
	});
});
