import { Code, ConnectError, createRouterTransport } from "@connectrpc/connect";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { RecurringEditorPage } from "@/features/recurring/recurring-editor-page";
import { AccountService } from "@/gen/piggybank/v1/account_pb";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";
import { RecurFreq } from "@/gen/piggybank/v1/common_pb";
import { CurrencyService } from "@/gen/piggybank/v1/currency_pb";
import { ExpenseService } from "@/gen/piggybank/v1/expense_pb";
import {
	type CreateRecurringExpenseRequest,
	RecurringExpenseService,
	type UpdateRecurringExpenseRequest,
} from "@/gen/piggybank/v1/recurring_expense_pb";
import { SplitPresetService } from "@/gen/piggybank/v1/split_preset_pb";
import { addDaysToDateOnly, todayIn } from "@/lib/dates";
import {
	CURRENCIES,
	fakeAccount,
	fakeEnvelope,
	fakeUser,
} from "@/test/fixtures";
import { renderApp, WithMe } from "@/test/render";

const RULE = {
	id: "r1",
	description: "Rent",
	note: "flat",
	freq: RecurFreq.MONTHLY,
	interval: 1,
	startOn: "2026-01-31",
	endOn: "",
	paused: false,
	nextRunOn: "2026-12-31",
	lastError: "",
	lines: [
		{
			envelopeId: "food",
			accountId: "a1",
			amount: { amountMinor: 50_000n, currencyCode: "RSD" },
		},
	],
};

function setup(opts: { existing?: boolean; failCreate?: string } = {}) {
	const created: CreateRecurringExpenseRequest[] = [];
	const updated: UpdateRecurringExpenseRequest[] = [];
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
							fakeEnvelope({ id: "fun", name: "Fun" }),
						],
					}),
				],
			}),
		});
		service(ExpenseService, { checkLimits: () => ({ warnings: [] }) });
		service(SplitPresetService, { listSplitPresets: () => ({ presets: [] }) });
		service(RecurringExpenseService, {
			getRecurringExpense: () => ({ recurringExpense: RULE }),
			createRecurringExpense: (req) => {
				created.push(req);
				if (opts.failCreate) {
					throw new ConnectError(opts.failCreate, Code.InvalidArgument);
				}
				return {};
			},
			updateRecurringExpense: (req) => {
				updated.push(req);
				return {};
			},
		});
	});
	renderApp(
		[
			{
				path: "/recurring/new",
				element: (
					<WithMe>
						<RecurringEditorPage />
					</WithMe>
				),
			},
			{
				path: "/recurring/:recurringId",
				element: (
					<WithMe>
						<RecurringEditorPage />
					</WithMe>
				),
			},
			{ path: "/recurring", element: <p>Rule list</p> },
		],
		{ transport, route: opts.existing ? "/recurring/r1" : "/recurring/new" },
	);
	return { created, updated };
}

async function fillNew() {
	await userEvent.type(await screen.findByLabelText("Description"), "Netflix");
	const select = screen.getByLabelText("Envelope for line 1");
	await waitFor(() => expect(select.querySelectorAll("option").length).toBe(3));
	await userEvent.selectOptions(select, "fun");
	await userEvent.type(screen.getByLabelText("Amount for line 1"), "9,99");
}

describe("RecurringEditorPage", () => {
	it("sends the schedule and lines on create", async () => {
		const { created } = setup();
		await fillNew();
		await userEvent.selectOptions(screen.getByLabelText("Repeats"), "weekly");
		const every = screen.getByLabelText("Every");
		await userEvent.clear(every);
		await userEvent.type(every, "2");
		fireEvent.change(screen.getByLabelText("End date (optional)"), {
			target: { value: "2099-01-01" },
		});
		await userEvent.click(screen.getByRole("button", { name: "Save rule" }));
		await waitFor(() => expect(created).toHaveLength(1));
		expect(created[0]).toMatchObject({
			description: "Netflix",
			note: "",
			freq: RecurFreq.WEEKLY,
			interval: 2,
			startOn: todayIn("Europe/Belgrade"),
			endOn: "2099-01-01",
			lines: [{ envelopeId: "fun", amountMinor: 999n }],
		});
		expect(await screen.findByText("Rule list")).toBeInTheDocument();
	});

	it("previews dates after today, because past dates are created at once", async () => {
		setup();
		await screen.findByLabelText("Start date");
		fireEvent.change(screen.getByLabelText("Start date"), {
			target: { value: "2020-03-05" },
		});
		fireEvent.change(screen.getByLabelText("Repeats"), {
			target: { value: "daily" },
		});
		const first = screen
			.getByTestId("schedule-preview")
			.querySelector("li")
			?.getAttribute("data-date");
		expect(first).toBe(addDaysToDateOnly(todayIn("Europe/Belgrade"), 1));
	});

	it("shows a hint for a start date in the past, not for today", async () => {
		setup();
		await screen.findByLabelText("Start date");
		expect(screen.queryByTestId("missed-hint")).toBeNull();
		fireEvent.change(screen.getByLabelText("Start date"), {
			target: { value: "2020-03-05" },
		});
		expect(screen.getByTestId("missed-hint")).toHaveTextContent(
			"Missed occurrences since 5 Mar 2020 will be created.",
		);
	});

	it("maps a schedule field error to the field", async () => {
		setup({ failCreate: "end_on: must not be before start_on" });
		await fillNew();
		await userEvent.click(screen.getByRole("button", { name: "Save rule" }));
		expect(
			await screen.findByText("must not be before start_on"),
		).toBeInTheDocument();
	});

	it("checks the interval before it calls the server", async () => {
		const { created } = setup();
		await fillNew();
		const every = screen.getByLabelText("Every");
		await userEvent.clear(every);
		await userEvent.type(every, "400");
		await userEvent.click(screen.getByRole("button", { name: "Save rule" }));
		expect(
			await screen.findByText("Enter a number from 1 to 365."),
		).toBeInTheDocument();
		expect(created).toHaveLength(0);
	});

	it("loads a rule and sends UpdateRecurringExpense without the missed hint", async () => {
		const { updated } = setup({ existing: true });
		expect(await screen.findByDisplayValue("Rent")).toBeInTheDocument();
		expect(screen.getByLabelText("Repeats")).toHaveValue("monthly");
		expect(screen.queryByTestId("missed-hint")).toBeNull();
		// Same position: the preview starts at the saved next run date.
		expect(screen.getByTestId("schedule-preview")).toHaveTextContent(
			"31 Dec 2026",
		);
		await userEvent.clear(screen.getByLabelText("Description"));
		await userEvent.type(screen.getByLabelText("Description"), "Rent 2");
		await userEvent.click(screen.getByRole("button", { name: "Save rule" }));
		await waitFor(() => expect(updated).toHaveLength(1));
		expect(updated[0]).toMatchObject({
			recurringExpenseId: "r1",
			description: "Rent 2",
			freq: RecurFreq.MONTHLY,
			interval: 1,
			startOn: "2026-01-31",
			lines: [{ envelopeId: "food", amountMinor: 50_000n }],
		});
	});
});
