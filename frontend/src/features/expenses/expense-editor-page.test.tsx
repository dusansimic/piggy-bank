import { createRouterTransport } from "@connectrpc/connect";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ExpenseEditorPage } from "@/features/expenses/expense-editor-page";
import { AccountService } from "@/gen/piggybank/v1/account_pb";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";
import { CurrencyService } from "@/gen/piggybank/v1/currency_pb";
import {
	ExpenseService,
	type UpdateExpenseRequest,
} from "@/gen/piggybank/v1/expense_pb";
import { SplitPresetService } from "@/gen/piggybank/v1/split_preset_pb";
import {
	CURRENCIES,
	fakeAccount,
	fakeEnvelope,
	fakeUser,
} from "@/test/fixtures";
import { renderApp, WithMe } from "@/test/render";

function setup() {
	const updated: UpdateExpenseRequest[] = [];
	const transport = createRouterTransport(({ service }) => {
		service(AuthService, { getMe: () => ({ user: fakeUser() }) });
		service(CurrencyService, {
			listCurrencies: () => ({ currencies: CURRENCIES }),
		});
		service(AccountService, {
			listAccounts: () => ({
				accounts: [
					fakeAccount({
						id: "a1",
						envelopes: [
							fakeEnvelope({ id: "food", name: "Food" }),
							fakeEnvelope({ id: "old", name: "Old", archived: true }),
						],
					}),
				],
			}),
		});
		service(SplitPresetService, { listSplitPresets: () => ({ presets: [] }) });
		service(ExpenseService, {
			checkLimits: () => ({ warnings: [] }),
			getExpense: () => ({
				expense: {
					id: "x1",
					occurredOn: "2026-12-01",
					description: "Rent",
					recurringExpenseId: "r7",
					occurrenceOn: "2026-12-01",
					lines: [
						{
							envelopeId: "old",
							accountId: "a1",
							amount: { amountMinor: 1_000n, currencyCode: "RSD" },
						},
					],
				},
			}),
			updateExpense: (req) => {
				updated.push(req);
				return {};
			},
		});
	});
	renderApp(
		[
			{
				path: "/expenses/:expenseId",
				element: (
					<WithMe>
						<ExpenseEditorPage />
					</WithMe>
				),
			},
			{ path: "/expenses", element: <p>Expense list</p> },
		],
		{ transport, route: "/expenses/x1" },
	);
	return updated;
}

describe("ExpenseEditorPage", () => {
	it("links a generated expense to its recurring rule", async () => {
		setup();
		const badge = await screen.findByText("Recurring");
		expect(badge.closest("a")).toHaveAttribute("href", "/recurring/r7");
	});

	it("keeps the archived envelope of a saved line and saves the edit", async () => {
		const updated = setup();
		const select = await screen.findByLabelText("Envelope for line 1");
		await waitFor(() => expect(select).toHaveValue("old"));
		expect(
			within(select).getByRole("option", { name: "Old (archived)" }),
		).toBeInTheDocument();
		await userEvent.type(screen.getByLabelText("Note"), "edited");
		await userEvent.click(screen.getByRole("button", { name: "Save expense" }));
		await waitFor(() => expect(updated).toHaveLength(1));
		expect(updated[0]).toMatchObject({
			expenseId: "x1",
			note: "edited",
			lines: [{ envelopeId: "old", amountMinor: 1_000n }],
		});
	});
});
