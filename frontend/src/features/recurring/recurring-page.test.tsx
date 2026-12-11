import type { MessageInitShape } from "@bufbuild/protobuf";
import { Code, ConnectError, createRouterTransport } from "@connectrpc/connect";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { RecurringPage } from "@/features/recurring/recurring-page";
import { RecurFreq } from "@/gen/piggybank/v1/common_pb";
import { CurrencyService } from "@/gen/piggybank/v1/currency_pb";
import {
	type RecurringExpenseSchema,
	RecurringExpenseService,
} from "@/gen/piggybank/v1/recurring_expense_pb";
import { CURRENCIES } from "@/test/fixtures";
import { renderWithProviders } from "@/test/render";

type Init = MessageInitShape<typeof RecurringExpenseSchema>;

function rule(init: Init = {}): Init {
	return {
		id: "r1",
		description: "Gym",
		freq: RecurFreq.WEEKLY,
		interval: 2,
		startOn: "2026-01-01",
		endOn: "",
		paused: false,
		nextRunOn: "2026-12-17",
		lastError: "",
		lines: [
			{
				envelopeId: "e1",
				accountId: "a1",
				amount: { amountMinor: 1_000n, currencyCode: "RSD" },
			},
			{
				envelopeId: "e2",
				accountId: "a2",
				amount: { amountMinor: 500n, currencyCode: "EUR" },
			},
			{
				envelopeId: "e3",
				accountId: "a1",
				amount: { amountMinor: 250n, currencyCode: "RSD" },
			},
		],
		...init,
	};
}

function setup(rules: Init[]) {
	const calls: string[] = [];
	let current = rules;
	const transport = createRouterTransport(({ service }) => {
		service(CurrencyService, {
			listCurrencies: () => ({ currencies: CURRENCIES }),
		});
		service(RecurringExpenseService, {
			listRecurringExpenses: () => ({ recurringExpenses: current }),
			setPaused: (req) => {
				calls.push(`setPaused:${req.recurringExpenseId}:${req.paused}`);
				current = current.map((r) => ({ ...r, paused: req.paused }));
				return {};
			},
			skipNext: (req) => {
				calls.push(`skipNext:${req.recurringExpenseId}`);
				if (current[0]?.id === "fail") {
					throw new ConnectError(
						"the schedule is finished",
						Code.FailedPrecondition,
					);
				}
				return {};
			},
			deleteRecurringExpense: (req) => {
				calls.push(`delete:${req.recurringExpenseId}`);
				current = [];
				return {};
			},
		});
	});
	renderWithProviders(<RecurringPage />, { transport });
	return calls;
}

describe("RecurringPage", () => {
	it("shows summary, next run and amounts per currency", async () => {
		setup([rule()]);
		const row = await screen.findByTestId("recurring-row");
		expect(within(row).getByText("Gym")).toBeInTheDocument();
		expect(
			within(row).getByText("Every 2 weeks from 1 Jan 2026"),
		).toBeInTheDocument();
		expect(within(row).getByTestId("next-run")).toHaveTextContent(
			"Next: 17 Dec 2026",
		);
		// 1000 + 250 minor RSD in one amount, EUR on its own.
		expect(row).toHaveTextContent("12.50");
		expect(row).toHaveTextContent("5.00");
		expect(within(row).queryByText("Paused")).toBeNull();
	});

	it("shows Finished and disables Skip next for a finished rule", async () => {
		setup([rule({ nextRunOn: "", endOn: "2026-06-01" })]);
		const row = await screen.findByTestId("recurring-row");
		expect(within(row).getByTestId("next-run")).toHaveTextContent("Finished");
		expect(
			within(row).getByText("Every 2 weeks from 1 Jan 2026 until 1 Jun 2026"),
		).toBeInTheDocument();
		expect(
			within(row).getByRole("button", { name: "Skip next" }),
		).toBeDisabled();
	});

	it("shows the error badge with the last error", async () => {
		setup([rule({ lastError: "lines[0].envelope_id: envelope is archived" })]);
		const row = await screen.findByTestId("recurring-row");
		const badge = within(row).getByText("Last run failed");
		expect(badge).toHaveAttribute(
			"title",
			"lines[0].envelope_id: envelope is archived",
		);
		expect(within(row).getByRole("alert")).toHaveTextContent(
			"envelope is archived",
		);
	});

	it("pauses and resumes with SetPaused", async () => {
		const calls = setup([rule()]);
		await userEvent.click(await screen.findByRole("button", { name: "Pause" }));
		expect(await screen.findByText("Paused")).toBeInTheDocument();
		await userEvent.click(screen.getByRole("button", { name: "Resume" }));
		await waitFor(() => expect(screen.queryByText("Paused")).toBeNull());
		expect(calls).toEqual(["setPaused:r1:true", "setPaused:r1:false"]);
	});

	it("calls SkipNext", async () => {
		const calls = setup([rule()]);
		await userEvent.click(
			await screen.findByRole("button", { name: "Skip next" }),
		);
		await waitFor(() => expect(calls).toEqual(["skipNext:r1"]));
	});

	it("deletes after confirmation and says that expenses stay", async () => {
		const calls = setup([rule()]);
		await userEvent.click(
			await screen.findByRole("button", { name: "Delete" }),
		);
		expect(
			await screen.findByText(/Expenses that the rule already created stay/),
		).toBeInTheDocument();
		expect(calls).toEqual([]);
		const dialog = screen.getByRole("alertdialog");
		await userEvent.click(
			within(dialog).getByRole("button", { name: "Delete" }),
		);
		await waitFor(() => expect(calls).toEqual(["delete:r1"]));
		expect(
			await screen.findByText(/No recurring expenses yet/),
		).toBeInTheDocument();
	});

	it("links to edit and to the new rule page", async () => {
		setup([rule()]);
		expect(await screen.findByRole("link", { name: "Edit" })).toHaveAttribute(
			"href",
			"/recurring/r1",
		);
		expect(screen.getByRole("link", { name: /New rule/ })).toHaveAttribute(
			"href",
			"/recurring/new",
		);
	});
});
