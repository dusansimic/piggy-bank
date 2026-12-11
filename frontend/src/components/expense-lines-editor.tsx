import { useQuery } from "@connectrpc/connect-query";
import { skipToken } from "@tanstack/react-query";
import { PlusIcon, Trash2Icon } from "lucide-react";
import { useMemo } from "react";
import { Amount } from "@/components/amount";
import {
	type EnvelopeGroup,
	EnvelopeSelect,
} from "@/components/envelope-select";
import { limitStatus } from "@/components/limit-bar";
import { MoneyInput } from "@/components/money-input";
import { SplitByPreset } from "@/components/split-by-preset";
import { Button } from "@/components/ui/button";
import type { Account } from "@/gen/piggybank/v1/account_pb";
import type { LimitWarning } from "@/gen/piggybank/v1/common_pb";
import { ExpenseService } from "@/gen/piggybank/v1/expense_pb";
import { useCurrencies, useDebounced } from "@/hooks/use-finance";
import {
	completeLines,
	type ExpenseLineRow,
	envelopeIndex,
	newLineRow,
	subtotalsByCurrency,
} from "@/lib/expense-lines";
import { periodLabel } from "@/lib/limits";
import { cn } from "@/lib/utils";

export const MAX_EXPENSE_LINES = 50;

type Props = {
	/** Active accounts with their envelopes. */
	accounts: Account[];
	rows: ExpenseLineRow[];
	onRowsChange: (rows: ExpenseLineRow[]) => void;
	/** "YYYY-MM-DD", for the limit check. */
	occurredOn: string;
	/** The expense being edited, so its own old lines are not counted twice. */
	expenseId?: string;
	/** Errors by row index. */
	rowErrors?: Record<number, string>;
	/** Account whose envelopes are listed first. */
	preferredAccountId?: string;
	/**
	 * Envelope ids of the saved lines of the expense being edited. A row that
	 * still holds such an envelope can show it even when it is archived.
	 */
	keepEnvelopeIds?: ReadonlySet<string>;
	/** Hide the limit hints (for example for recurring rules). */
	hideLimitHints?: boolean;
};

const LIMIT_DEBOUNCE_MS = 300;

export function ExpenseLinesEditor({
	accounts,
	rows,
	onRowsChange,
	occurredOn,
	expenseId,
	rowErrors = {},
	preferredAccountId,
	keepEnvelopeIds,
	hideLimitHints = false,
}: Props) {
	const { minorUnits } = useCurrencies();
	const index = useMemo(() => envelopeIndex(accounts), [accounts]);
	const dRows = useDebounced(rows, LIMIT_DEBOUNCE_MS);
	const dDate = useDebounced(occurredOn, LIMIT_DEBOUNCE_MS);
	const { lines } = useMemo(() => completeLines(dRows), [dRows]);
	const check = useQuery(
		ExpenseService.method.checkLimits,
		!hideLimitHints && lines.length > 0 && dDate !== ""
			? { occurredOn: dDate, lines, expenseId: expenseId ?? "" }
			: skipToken,
	);
	const warnings = new Map<string, LimitWarning[]>();
	for (const w of lines.length > 0 ? (check.data?.warnings ?? []) : []) {
		warnings.set(w.envelopeId, [...(warnings.get(w.envelopeId) ?? []), w]);
	}

	const active = accounts.filter((a) => !a.archived);
	const groups: EnvelopeGroup[] = [...active]
		.sort((a, b) =>
			a.id === preferredAccountId ? -1 : b.id === preferredAccountId ? 1 : 0,
		)
		.map((a) => ({
			id: a.id,
			label: `${a.name} (${a.currencyCode})`,
			envelopes: a.envelopes.filter((e) => !e.archived),
		}));
	/** Groups for one row: the kept archived envelope of that row is added. */
	function groupsFor(row: ExpenseLineRow): EnvelopeGroup[] {
		const info = index.get(row.envelopeId);
		if (
			!info ||
			!keepEnvelopeIds?.has(row.envelopeId) ||
			!(info.envelope.archived || info.account.archived)
		) {
			return groups;
		}
		const option = {
			id: info.envelope.id,
			name: `${info.envelope.name} (archived)`,
		};
		if (groups.some((g) => g.id === info.account.id)) {
			return groups.map((g) =>
				g.id === info.account.id
					? { ...g, envelopes: [...g.envelopes, option] }
					: g,
			);
		}
		return [
			...groups,
			{
				id: info.account.id,
				label: `${info.account.name} (${info.account.currencyCode})`,
				envelopes: [option],
			},
		];
	}
	const used = new Set(rows.map((r) => r.envelopeId).filter((id) => id !== ""));
	const subtotals = subtotalsByCurrency(rows, index);

	const update = (key: string, patch: Partial<ExpenseLineRow>) =>
		onRowsChange(rows.map((r) => (r.key === key ? { ...r, ...patch } : r)));

	function applySplit(result: { envelopeId: string; amount: bigint }[]) {
		const ids = new Set(result.map((r) => r.envelopeId));
		// Keep rows that are filled and not part of the split.
		const kept = rows.filter(
			(r) =>
				!(r.envelopeId === "" && r.amount === null) && !ids.has(r.envelopeId),
		);
		onRowsChange([
			...kept,
			...result.map((r) =>
				newLineRow({ envelopeId: r.envelopeId, amount: r.amount }),
			),
		]);
	}

	return (
		<div className="space-y-3">
			<ul className="space-y-2" aria-label="Expense lines">
				{rows.map((row, i) => {
					const info = index.get(row.envelopeId);
					const currency = info?.account.currencyCode ?? "";
					const rowWarnings = warnings.get(row.envelopeId) ?? [];
					return (
						<li
							key={row.key}
							className="space-y-2 rounded-lg border p-2"
							data-testid="expense-line"
						>
							<div className="flex items-center gap-2">
								<EnvelopeSelect
									value={row.envelopeId}
									onChange={(id) => {
										const next = index.get(id);
										const sameUnits =
											next &&
											info &&
											minorUnits(next.account.currencyCode) ===
												minorUnits(info.account.currencyCode);
										update(row.key, {
											envelopeId: id,
											amount: sameUnits ? row.amount : null,
										});
									}}
									groups={groupsFor(row)}
									disabledIds={used}
									aria-label={`Envelope for line ${i + 1}`}
									aria-invalid={rowErrors[i] ? true : undefined}
								/>
								<Button
									type="button"
									variant="ghost"
									size="icon"
									aria-label={`Remove line ${i + 1}`}
									disabled={rows.length === 1}
									onClick={() =>
										onRowsChange(rows.filter((r) => r.key !== row.key))
									}
								>
									<Trash2Icon />
								</Button>
							</div>
							<MoneyInput
								aria-label={`Amount for line ${i + 1}`}
								value={row.amount}
								onChange={(v) => update(row.key, { amount: v })}
								minorUnits={minorUnits(currency)}
								currencyCode={currency || undefined}
								disabled={!info}
								placeholder={info ? "" : "Pick an envelope first"}
							/>
							{rowErrors[i] ? (
								<p role="alert" className="text-sm text-destructive">
									{rowErrors[i]}
								</p>
							) : null}
							{rowWarnings.map((w) => {
								const status = limitStatus(w.spentAfterMinor, w.limitMinor);
								return (
									<p
										key={w.limitId}
										data-testid="limit-hint"
										data-status={status}
										className={cn(
											"text-sm",
											status === "over" ? "text-red-500" : "text-amber-500",
										)}
									>
										{periodLabel(w.period, w.rollingDays)} limit: spent{" "}
										<Amount
											amount={w.spentAfterMinor}
											currencyCode={w.currencyCode}
											className="text-inherit"
										/>{" "}
										of{" "}
										<Amount
											amount={w.limitMinor}
											currencyCode={w.currencyCode}
											className="text-inherit"
										/>{" "}
										after this expense.
									</p>
								);
							})}
						</li>
					);
				})}
			</ul>
			<Button
				type="button"
				variant="outline"
				size="sm"
				disabled={rows.length >= MAX_EXPENSE_LINES}
				onClick={() => onRowsChange([...rows, newLineRow()])}
			>
				<PlusIcon /> Add line
			</Button>
			<div
				data-testid="subtotals"
				className="flex flex-wrap items-baseline gap-x-2 text-sm"
			>
				<span className="text-muted-foreground">Subtotal</span>
				{subtotals.length === 0 ? <span>-</span> : null}
				{subtotals.map((s, i) => (
					<span key={s.currencyCode} className="font-medium">
						{i > 0 ? "+ " : ""}
						<Amount amount={s.amount} currencyCode={s.currencyCode} />
					</span>
				))}
			</div>
			{active.length > 0 ? (
				<SplitByPreset accounts={active} onApply={applySplit} />
			) : null}
		</div>
	);
}
