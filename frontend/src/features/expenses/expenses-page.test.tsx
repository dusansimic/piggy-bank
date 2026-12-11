import { createRouterTransport } from "@connectrpc/connect";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ExpensesPage } from "@/features/expenses/expenses-page";
import { AccountService } from "@/gen/piggybank/v1/account_pb";
import { CurrencyService } from "@/gen/piggybank/v1/currency_pb";
import {
	ExpenseService,
	type ListExpensesRequest,
} from "@/gen/piggybank/v1/expense_pb";
import { CURRENCIES, fakeAccount, fakeEnvelope } from "@/test/fixtures";
import { renderWithProviders } from "@/test/render";

function expense(id: string, description: string) {
	return {
		id,
		occurredOn: "2026-12-01",
		description,
		lines: [
			{
				envelopeId: "food",
				accountId: "a1",
				amount: { amountMinor: 1_000n, currencyCode: "RSD" },
			},
		],
		subtotals: [{ amountMinor: 1_000n, currencyCode: "RSD" }],
	};
}

describe("ExpensesPage", () => {
	it("loads the next page with next_page_token on Load more", async () => {
		const requests: ListExpensesRequest[] = [];
		const transport = createRouterTransport(({ service }) => {
			service(CurrencyService, {
				listCurrencies: () => ({ currencies: CURRENCIES }),
			});
			service(AccountService, {
				listAccounts: () => ({
					accounts: [
						fakeAccount({
							envelopes: [fakeEnvelope({ id: "food", name: "Food" })],
						}),
					],
				}),
			});
			service(ExpenseService, {
				listExpenses: (req) => {
					requests.push(req);
					return req.pageToken === ""
						? {
								expenses: [expense("x1", "Lunch")],
								nextPageToken: "tok-2",
							}
						: { expenses: [expense("x2", "Dinner")], nextPageToken: "" };
				},
			});
		});
		renderWithProviders(<ExpensesPage />, { transport });

		expect(await screen.findByText("Lunch")).toBeInTheDocument();
		expect(screen.queryByText("Dinner")).not.toBeInTheDocument();
		await userEvent.click(screen.getByRole("button", { name: "Load more" }));
		expect(await screen.findByText("Dinner")).toBeInTheDocument();
		expect(screen.getByText("Lunch")).toBeInTheDocument();
		expect(requests.map((r) => r.pageToken)).toEqual(["", "tok-2"]);
		// Last page: no button.
		await waitFor(() =>
			expect(
				screen.queryByRole("button", { name: "Load more" }),
			).not.toBeInTheDocument(),
		);
		// Envelope chip.
		expect(screen.getAllByText("Food").length).toBeGreaterThan(0);
	});

	it("shows a Recurring badge that links to the rule", async () => {
		const transport = createRouterTransport(({ service }) => {
			service(CurrencyService, {
				listCurrencies: () => ({ currencies: CURRENCIES }),
			});
			service(AccountService, {
				listAccounts: () => ({
					accounts: [
						fakeAccount({
							envelopes: [fakeEnvelope({ id: "food", name: "Food" })],
						}),
					],
				}),
			});
			service(ExpenseService, {
				listExpenses: () => ({
					expenses: [
						{ ...expense("x1", "Rent"), recurringExpenseId: "r9" },
						expense("x2", "Lunch"),
					],
				}),
			});
		});
		renderWithProviders(<ExpensesPage />, { transport });
		await screen.findByText("Rent");
		const badges = screen.getAllByText("Recurring");
		expect(badges).toHaveLength(1);
		expect(badges[0]?.closest("a")).toHaveAttribute("href", "/recurring/r9");
	});
});
