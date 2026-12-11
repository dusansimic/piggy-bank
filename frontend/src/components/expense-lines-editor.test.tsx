import { createRouterTransport } from "@connectrpc/connect";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { ExpenseLinesEditor } from "@/components/expense-lines-editor";
import { LimitPeriod } from "@/gen/piggybank/v1/common_pb";
import { CurrencyService } from "@/gen/piggybank/v1/currency_pb";
import { DepositService } from "@/gen/piggybank/v1/deposit_pb";
import { ExpenseService } from "@/gen/piggybank/v1/expense_pb";
import { SplitPresetService } from "@/gen/piggybank/v1/split_preset_pb";
import { type ExpenseLineRow, newLineRow } from "@/lib/expense-lines";
import { CURRENCIES, fakeAccount, fakeEnvelope } from "@/test/fixtures";
import { renderWithProviders } from "@/test/render";

const ACCOUNTS = [
	fakeAccount({
		id: "a1",
		name: "Cash",
		currencyCode: "RSD",
		envelopes: [
			fakeEnvelope({ id: "food", accountId: "a1", name: "Food" }),
			fakeEnvelope({ id: "fun", accountId: "a1", name: "Fun" }),
		],
	}),
	fakeAccount({
		id: "a2",
		name: "Travel",
		currencyCode: "EUR",
		envelopes: [
			fakeEnvelope({ id: "trip", accountId: "a2", name: "Trip" }),
			fakeEnvelope({ id: "old", accountId: "a2", name: "Old", archived: true }),
		],
	}),
];

function Harness({ initial }: { initial: ExpenseLineRow[] }) {
	const [rows, setRows] = useState(initial);
	return (
		<ExpenseLinesEditor
			accounts={ACCOUNTS}
			rows={rows}
			onRowsChange={setRows}
			occurredOn="2026-12-11"
		/>
	);
}

function KeepHarness() {
	const [rows, setRows] = useState([
		newLineRow({ envelopeId: "old", amount: 100n }),
		newLineRow({ envelopeId: "trip", amount: 200n }),
	]);
	return (
		<ExpenseLinesEditor
			accounts={ACCOUNTS}
			rows={rows}
			onRowsChange={setRows}
			occurredOn="2026-12-11"
			keepEnvelopeIds={new Set(["old", "trip"])}
		/>
	);
}

function transport() {
	return createRouterTransport(({ service }) => {
		service(CurrencyService, {
			listCurrencies: () => ({ currencies: CURRENCIES }),
		});
		service(ExpenseService, {
			checkLimits: (req) => ({
				warnings: req.lines.some((l) => l.envelopeId === "fun")
					? [
							{
								envelopeId: "fun",
								limitId: "l1",
								period: LimitPeriod.MONTH,
								limitMinor: 100_000n,
								spentAfterMinor: 150_000n,
								currencyCode: "RSD",
							},
						]
					: [],
			}),
		});
		service(SplitPresetService, { listSplitPresets: () => ({ presets: [] }) });
		service(DepositService, {});
	});
}

describe("ExpenseLinesEditor", () => {
	it("groups envelopes by account and hides archived ones", () => {
		renderWithProviders(<Harness initial={[newLineRow()]} />, {
			transport: transport(),
		});
		const select = screen.getByLabelText("Envelope for line 1");
		const groups = within(select).getAllByRole("group");
		expect(groups.map((g) => g.getAttribute("label"))).toEqual([
			"Cash (RSD)",
			"Travel (EUR)",
		]);
		expect(within(select).queryByRole("option", { name: "Old" })).toBeNull();
		expect(
			within(groups[1] as HTMLElement).getByRole("option", { name: "Trip" }),
		).toBeInTheDocument();
	});

	it("shows one subtotal per currency", async () => {
		renderWithProviders(
			<Harness
				initial={[
					newLineRow({ envelopeId: "food", amount: 120_000n }),
					newLineRow({ envelopeId: "fun", amount: 30_000n }),
					newLineRow({ envelopeId: "trip", amount: 1_250n }),
				]}
			/>,
			{ transport: transport() },
		);
		const sub = screen.getByTestId("subtotals");
		await waitFor(() => {
			expect(sub).toHaveTextContent("1,500.00");
			expect(sub).toHaveTextContent("12.50");
		});
		expect(sub.textContent).toMatch(/RSD.*\+.*€|€.*\+.*RSD|\+/);
	});

	it("adds and removes rows", async () => {
		renderWithProviders(<Harness initial={[newLineRow()]} />, {
			transport: transport(),
		});
		expect(screen.getAllByTestId("expense-line")).toHaveLength(1);
		// The last row cannot be removed.
		expect(
			screen.getByRole("button", { name: "Remove line 1" }),
		).toBeDisabled();
		await userEvent.click(screen.getByRole("button", { name: "Add line" }));
		expect(screen.getAllByTestId("expense-line")).toHaveLength(2);
		await userEvent.click(
			screen.getByRole("button", { name: "Remove line 1" }),
		);
		expect(screen.getAllByTestId("expense-line")).toHaveLength(1);
	});

	it("shows a limit hint on the line that exceeds a limit", async () => {
		renderWithProviders(
			<Harness
				initial={[
					newLineRow({ envelopeId: "food", amount: 1_000n }),
					newLineRow({ envelopeId: "fun", amount: 150_000n }),
				]}
			/>,
			{ transport: transport() },
		);
		const hint = await screen.findByTestId("limit-hint");
		expect(hint).toHaveAttribute("data-status", "over");
		expect(hint).toHaveClass("text-red-500");
		expect(hint).toHaveTextContent("Calendar month limit");
		const lines = screen.getAllByTestId("expense-line");
		expect(within(lines[1] as HTMLElement).getByTestId("limit-hint")).toBe(
			hint,
		);
		expect(
			within(lines[0] as HTMLElement).queryByTestId("limit-hint"),
		).toBeNull();
	});

	it("offers a kept archived envelope for its own row only", () => {
		renderWithProviders(<KeepHarness />, { transport: transport() });
		const first = screen.getByLabelText("Envelope for line 1");
		const second = screen.getByLabelText("Envelope for line 2");
		expect(first).toHaveValue("old");
		expect(
			within(first).getByRole("option", { name: "Old (archived)" }),
		).toBeInTheDocument();
		expect(within(second).queryByRole("option", { name: /Old/ })).toBeNull();
	});

	it("hides limit hints when asked", async () => {
		renderWithProviders(
			<ExpenseLinesEditor
				accounts={ACCOUNTS}
				rows={[newLineRow({ envelopeId: "fun", amount: 150_000n })]}
				onRowsChange={() => {}}
				occurredOn="2026-12-11"
				hideLimitHints
			/>,
			{ transport: transport() },
		);
		await new Promise((r) => setTimeout(r, 500));
		expect(screen.queryByTestId("limit-hint")).toBeNull();
	});
});
