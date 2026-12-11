import { create } from "@bufbuild/protobuf";
import { createRouterTransport } from "@connectrpc/connect";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { AllocationEditor } from "@/components/allocation-editor";
import { AllocationItemSchema } from "@/gen/piggybank/v1/common_pb";
import { CurrencyService } from "@/gen/piggybank/v1/currency_pb";
import {
	DepositService,
	type PreviewAllocationRequest,
} from "@/gen/piggybank/v1/deposit_pb";
import { SplitPresetService } from "@/gen/piggybank/v1/split_preset_pb";
import { type AllocationRow, newRow } from "@/lib/allocation";
import { CURRENCIES } from "@/test/fixtures";
import { renderWithProviders } from "@/test/render";

const ENVELOPES = [
	{ id: "rent", name: "Rent", color: "red" },
	{ id: "food", name: "Food", color: "green" },
];

type Handlers = {
	preview?: (req: PreviewAllocationRequest) => {
		lines: { envelopeId: string; amountMinor: bigint }[];
		fixedTotalMinor: bigint;
		remainderMinor: bigint;
		unallocatedMinor: bigint;
	};
	presets?: {
		id: string;
		name: string;
		isDefault: boolean;
		rule: "ratio" | "fixed";
	}[];
};

function transportWith({ preview, presets = [] }: Handlers) {
	return createRouterTransport(({ service }) => {
		service(CurrencyService, {
			listCurrencies: () => ({ currencies: CURRENCIES }),
		});
		service(DepositService, {
			previewAllocation: (req) =>
				preview?.(req) ?? {
					lines: [],
					fixedTotalMinor: 0n,
					remainderMinor: 0n,
					unallocatedMinor: 0n,
				},
			listDeposits: () => ({ deposits: [] }),
		});
		service(SplitPresetService, {
			listSplitPresets: () => ({
				presets: presets.map((p) => ({
					id: p.id,
					accountId: "a1",
					name: p.name,
					isDefault: p.isDefault,
					items: [
						create(AllocationItemSchema, {
							envelopeId: "food",
							rule:
								p.rule === "ratio"
									? { case: "ratioWeight", value: 2500 }
									: { case: "fixedMinor", value: 100n },
						}),
					],
				})),
			}),
		});
	});
}

function Harness({
	initialRows,
	initialTotal = null,
	preloadDefault,
}: {
	initialRows: AllocationRow[];
	initialTotal?: bigint | null;
	preloadDefault?: boolean;
}) {
	const [rows, setRows] = useState(initialRows);
	const [total, setTotal] = useState<bigint | null>(initialTotal);
	return (
		<AllocationEditor
			accountId="a1"
			envelopes={ENVELOPES}
			currencyCode="RSD"
			minorUnits={2}
			total={total}
			onTotalChange={setTotal}
			rows={rows}
			onRowsChange={setRows}
			preloadDefault={preloadDefault}
		/>
	);
}

describe("AllocationEditor", () => {
	it("shows the preview result per row", async () => {
		const transport = transportWith({
			preview: () => ({
				lines: [
					{ envelopeId: "rent", amountMinor: 4_000_000n },
					{ envelopeId: "food", amountMinor: 6_000_000n },
				],
				fixedTotalMinor: 4_000_000n,
				remainderMinor: 6_000_000n,
				unallocatedMinor: 0n,
			}),
		});
		renderWithProviders(
			<Harness
				initialTotal={10_000_000n}
				initialRows={[
					newRow({ envelopeId: "rent", mode: "fixed", fixed: 4_000_000n }),
					newRow({ envelopeId: "food", mode: "ratio", percent: "50" }),
				]}
			/>,
			{ transport },
		);
		const results = await screen.findAllByTestId("row-result");
		await waitFor(() => {
			expect(results[0]).toHaveTextContent("40,000.00");
			expect(results[1]).toHaveTextContent("60,000.00");
		});
		expect(screen.getByRole("img", { name: "Allocation" })).toHaveAttribute(
			"data-state",
			"ok",
		);
	});

	it("shows the unallocated remainder in amber", async () => {
		const transport = transportWith({
			preview: () => ({
				lines: [{ envelopeId: "rent", amountMinor: 4_000n }],
				fixedTotalMinor: 4_000n,
				remainderMinor: 6_000n,
				unallocatedMinor: 6_000n,
			}),
		});
		renderWithProviders(
			<Harness
				initialTotal={10_000n}
				initialRows={[
					newRow({ envelopeId: "rent", mode: "fixed", fixed: 4_000n }),
				]}
			/>,
			{ transport },
		);
		const note = await screen.findByTestId("allocation-remainder");
		expect(note).toHaveClass("text-amber-500");
		expect(note).toHaveTextContent("60.00");
		expect(screen.getByTestId("bar-remainder")).toHaveClass("bg-amber-500");
	});

	it("shows over-allocation in red", async () => {
		const transport = transportWith({
			preview: () => ({
				lines: [{ envelopeId: "rent", amountMinor: 5_000n }],
				fixedTotalMinor: 5_000n,
				remainderMinor: -4_000n,
				unallocatedMinor: 0n,
			}),
		});
		renderWithProviders(
			<Harness
				initialTotal={1_000n}
				initialRows={[
					newRow({ envelopeId: "rent", mode: "fixed", fixed: 5_000n }),
				]}
			/>,
			{ transport },
		);
		const note = await screen.findByTestId("allocation-over");
		expect(note).toHaveClass("text-red-500");
		expect(note).toHaveTextContent("40.00");
		expect(screen.getByRole("img", { name: "Allocation" })).toHaveAttribute(
			"data-state",
			"over",
		);
	});

	it("sends percent as basis points", async () => {
		const requests: PreviewAllocationRequest[] = [];
		const transport = transportWith({
			preview: (req) => {
				requests.push(req);
				return {
					lines: [],
					fixedTotalMinor: 0n,
					remainderMinor: 0n,
					unallocatedMinor: 0n,
				};
			},
		});
		renderWithProviders(
			<Harness
				initialTotal={10_000n}
				initialRows={[newRow({ envelopeId: "food", mode: "ratio" })]}
			/>,
			{ transport },
		);
		await userEvent.type(screen.getByLabelText("Percent for row 1"), "12.5");
		await waitFor(() => expect(requests.length).toBeGreaterThan(0));
		const last = requests.at(-1);
		expect(last?.amountMinor).toBe(10_000n);
		expect(last?.items[0]?.rule).toEqual({ case: "ratioWeight", value: 1250 });
	});

	it("loads a preset into the rows", async () => {
		const transport = transportWith({
			presets: [{ id: "p1", name: "Monthly", isDefault: false, rule: "ratio" }],
		});
		renderWithProviders(<Harness initialRows={[newRow()]} />, { transport });
		const select = await screen.findByLabelText("Load preset");
		await within(select).findByRole("option", { name: "Monthly" });
		await userEvent.selectOptions(select, "p1");
		expect(screen.getByLabelText("Envelope for row 1")).toHaveValue("food");
		expect(screen.getByLabelText("Percent for row 1")).toHaveValue("25");
	});

	it("preloads the default preset once", async () => {
		const transport = transportWith({
			presets: [{ id: "p1", name: "Default", isDefault: true, rule: "fixed" }],
		});
		renderWithProviders(<Harness initialRows={[newRow()]} preloadDefault />, {
			transport,
		});
		await waitFor(() =>
			expect(screen.getByLabelText("Envelope for row 1")).toHaveValue("food"),
		);
		expect(screen.getByLabelText("Fixed amount for row 1")).toHaveValue("1.00");
	});
});
