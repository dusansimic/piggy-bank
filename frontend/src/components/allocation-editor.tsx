import { useQuery } from "@connectrpc/connect-query";
import { keepPreviousData, skipToken } from "@tanstack/react-query";
import { PlusIcon, Trash2Icon } from "lucide-react";
import { useCallback, useMemo } from "react";
import { AllocationBar } from "@/components/allocation-bar";
import { AllocationPresetBar } from "@/components/allocation-preset-bar";
import { EnvelopeSelect } from "@/components/envelope-select";
import { MoneyInput } from "@/components/money-input";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { DepositService } from "@/gen/piggybank/v1/deposit_pb";
import { useCurrencies, useDebounced } from "@/hooks/use-finance";
import {
	type AllocationRow,
	newRow,
	percentToBasisPoints,
	previewLocally,
	type RuleMode,
	rowsToItems,
} from "@/lib/allocation";
import { cn } from "@/lib/utils";

export type EditorEnvelope = { id: string; name: string; color?: string };

type AllocationEditorProps = {
	/**
	 * Account of the deposit. With it, the preview comes from PreviewAllocation
	 * and the preset buttons work. Without it ("envelope_index" mode, new
	 * account) envelope ids are indexes and the preview is computed locally.
	 */
	accountId?: string;
	envelopes: EditorEnvelope[];
	currencyCode: string;
	minorUnits: number;
	total: bigint | null;
	onTotalChange: (total: bigint | null) => void;
	rows: AllocationRow[];
	onRowsChange: (rows: AllocationRow[]) => void;
	/** Errors by row index. */
	rowErrors?: Record<number, string>;
	/** Load the default preset when the editor opens with blank rows. */
	preloadDefault?: boolean;
	totalLabel?: string;
	totalError?: string;
	/** The caller renders the total input itself. */
	hideTotal?: boolean;
};

type View = {
	amounts: bigint[];
	fixedTotal: bigint;
	remainder: bigint;
	unallocated: bigint;
};

const DEBOUNCE_MS = 250;

export function AllocationEditor({
	accountId,
	envelopes,
	currencyCode,
	minorUnits,
	total,
	onTotalChange,
	rows,
	onRowsChange,
	rowErrors = {},
	preloadDefault = false,
	totalLabel = "Amount",
	totalError,
	hideTotal = false,
}: AllocationEditorProps) {
	const { format } = useCurrencies();
	const dTotal = useDebounced(total, DEBOUNCE_MS);
	const dRows = useDebounced(rows, DEBOUNCE_MS);
	const { items } = useMemo(() => rowsToItems(rows), [rows]);
	const debounced = useMemo(() => rowsToItems(dRows), [dRows]);
	const usable = dTotal !== null && dTotal > 0n && debounced.items.length > 0;

	const remote = useQuery(
		DepositService.method.previewAllocation,
		accountId && usable
			? {
					accountId,
					amountMinor: dTotal,
					items: debounced.items,
				}
			: skipToken,
		{ placeholderData: keepPreviousData },
	);

	const view: View | null = useMemo(() => {
		if (!usable) return null;
		if (accountId) {
			const r = remote.data;
			if (!r) return null;
			return {
				amounts: r.lines.map((l) => l.amountMinor),
				fixedTotal: r.fixedTotalMinor,
				remainder: r.remainderMinor,
				unallocated: r.unallocatedMinor,
			};
		}
		return previewLocally(
			dTotal,
			debounced.items.map((item) => ({
				fixed: item.rule?.case === "fixedMinor" ? item.rule.value : null,
				weight: item.rule?.case === "ratioWeight" ? item.rule.value : null,
			})),
		);
	}, [usable, accountId, remote.data, dTotal, debounced.items]);

	// Result amount per form row (only for the debounced rows).
	const resultByRow = new Map<string, bigint>();
	if (view) {
		debounced.rowIndexes.forEach((rowIdx, i) => {
			const row = dRows[rowIdx];
			const amount = view.amounts[i];
			if (row && amount !== undefined) resultByRow.set(row.key, amount);
		});
	}

	const used = new Set(rows.map((r) => r.envelopeId).filter((id) => id !== ""));
	const groups = [{ envelopes }];
	const byId = new Map(envelopes.map((e) => [e.id, e]));
	const over = view !== null && view.remainder < 0n;
	const hasRatio = items.some((i) => i.rule?.case === "ratioWeight");

	const update = (key: string, patch: Partial<AllocationRow>) =>
		onRowsChange(rows.map((r) => (r.key === key ? { ...r, ...patch } : r)));

	const loadRows = useCallback(
		(next: AllocationRow[]) => onRowsChange(next),
		[onRowsChange],
	);

	const segments = view
		? debounced.rowIndexes.flatMap((rowIdx, i) => {
				const row = dRows[rowIdx];
				const amount = view.amounts[i] ?? 0n;
				return row && amount > 0n
					? [
							{
								key: row.key,
								amount,
								color: byId.get(row.envelopeId)?.color ?? "slate",
							},
						]
					: [];
			})
		: [];

	return (
		<div className="space-y-3">
			{hideTotal ? null : (
				<div className="space-y-1.5">
					<Label htmlFor="allocation-total">{totalLabel}</Label>
					<MoneyInput
						id="allocation-total"
						value={total}
						onChange={onTotalChange}
						minorUnits={minorUnits}
						currencyCode={currencyCode}
						aria-invalid={totalError ? true : undefined}
					/>
					{totalError ? (
						<p role="alert" className="text-sm text-destructive">
							{totalError}
						</p>
					) : null}
				</div>
			)}

			{accountId ? (
				<AllocationPresetBar
					accountId={accountId}
					items={items}
					onLoadRows={loadRows}
					onLoadTotal={onTotalChange}
					preloadDefault={preloadDefault}
					rowsBlank={rows.every((r) => r.envelopeId === "")}
				/>
			) : null}

			<ul className="space-y-2" aria-label="Allocation rows">
				{rows.map((row, i) => (
					<li
						key={row.key}
						className="space-y-2 rounded-lg border p-2"
						data-testid="allocation-row"
					>
						<div className="flex items-center gap-2">
							<EnvelopeSelect
								value={row.envelopeId}
								onChange={(id) => update(row.key, { envelopeId: id })}
								groups={groups}
								disabledIds={used}
								aria-label={`Envelope for row ${i + 1}`}
								aria-invalid={rowErrors[i] ? true : undefined}
							/>
							<Button
								type="button"
								variant="ghost"
								size="icon"
								aria-label={`Remove row ${i + 1}`}
								onClick={() =>
									onRowsChange(rows.filter((r) => r.key !== row.key))
								}
							>
								<Trash2Icon />
							</Button>
						</div>
						<div className="flex flex-wrap items-center gap-2">
							<ToggleGroup
								type="single"
								variant="outline"
								size="sm"
								value={row.mode}
								onValueChange={(v) => {
									if (v) update(row.key, { mode: v as RuleMode });
								}}
								aria-label={`Rule for row ${i + 1}`}
							>
								<ToggleGroupItem value="fixed">Fixed</ToggleGroupItem>
								<ToggleGroupItem value="ratio">Ratio</ToggleGroupItem>
							</ToggleGroup>
							<div className="min-w-28 flex-1">
								{row.mode === "fixed" ? (
									<MoneyInput
										aria-label={`Fixed amount for row ${i + 1}`}
										value={row.fixed}
										onChange={(v) => update(row.key, { fixed: v })}
										minorUnits={minorUnits}
									/>
								) : (
									<div className="flex items-center gap-2">
										<Input
											aria-label={`Percent for row ${i + 1}`}
											inputMode="decimal"
											autoComplete="off"
											value={row.percent}
											aria-invalid={
												row.percent.trim() !== "" &&
												percentToBasisPoints(row.percent) === null
													? true
													: undefined
											}
											onChange={(e) =>
												update(row.key, { percent: e.target.value })
											}
										/>
										<span className="text-sm text-muted-foreground">%</span>
									</div>
								)}
							</div>
							<span
								data-testid="row-result"
								className="ml-auto text-sm font-medium tabular-nums"
							>
								{resultByRow.has(row.key)
									? format(resultByRow.get(row.key) ?? 0n, currencyCode)
									: ""}
							</span>
						</div>
						{rowErrors[i] ? (
							<p role="alert" className="text-sm text-destructive">
								{rowErrors[i]}
							</p>
						) : null}
					</li>
				))}
			</ul>

			<Button
				type="button"
				variant="outline"
				size="sm"
				onClick={() => onRowsChange([...rows, newRow()])}
			>
				<PlusIcon /> Add row
			</Button>

			{view && total !== null ? (
				<div className="space-y-1.5" aria-live="polite">
					<AllocationBar
						total={total}
						segments={segments}
						unallocated={view.unallocated}
						over={over}
					/>
					{over ? (
						<p
							data-testid="allocation-over"
							className="text-sm font-medium text-red-500"
						>
							Fixed amounts exceed the total by{" "}
							{format(-view.remainder, currencyCode)}
						</p>
					) : view.unallocated > 0n ? (
						<p
							data-testid="allocation-remainder"
							className={cn("text-sm font-medium text-amber-500")}
						>
							Unallocated: {format(view.unallocated, currencyCode)}. Add a ratio
							row or more fixed amounts.
						</p>
					) : hasRatio && view.remainder > 0n ? (
						<p className="text-sm text-muted-foreground">
							Ratio rows share {format(view.remainder, currencyCode)}.
						</p>
					) : null}
				</div>
			) : null}
		</div>
	);
}
