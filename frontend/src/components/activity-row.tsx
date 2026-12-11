import type { ReactNode } from "react";
import { Amount } from "@/components/amount";
import { Badge } from "@/components/ui/badge";
import type { ActivityEntry } from "@/gen/piggybank/v1/account_pb";
import { EntryKind } from "@/gen/piggybank/v1/common_pb";
import { formatDateOnlyDisplay } from "@/lib/dates";

const KIND_BADGE: Record<number, { label: string; className: string }> = {
	[EntryKind.DEPOSIT]: { label: "Deposit", className: "text-green-500" },
	[EntryKind.EXPENSE]: { label: "Expense", className: "text-red-500" },
	[EntryKind.TRANSFER]: { label: "Transfer", className: "text-blue-500" },
	[EntryKind.ADJUSTMENT]: { label: "Adjustment", className: "text-amber-500" },
};

type ActivityRowProps = {
	entry: ActivityEntry;
	/** Envelope (and account) text under the title. */
	context?: string;
	/** Buttons or links on the right, under the amount. */
	actions?: ReactNode;
};

/** One ledger entry: date, kind badge, text, signed amount. */
export function ActivityRow({ entry, context, actions }: ActivityRowProps) {
	const badge = KIND_BADGE[entry.kind];
	const title = entry.description || entry.note || badge?.label || "Entry";
	return (
		<li
			className="flex items-start justify-between gap-3 border-b py-2 last:border-b-0"
			data-testid="activity-row"
		>
			<div className="min-w-0 space-y-0.5">
				<div className="flex flex-wrap items-center gap-1.5">
					<Badge variant="outline" className={badge?.className}>
						{badge?.label ?? "Entry"}
					</Badge>
					<span className="text-xs text-muted-foreground">
						{formatDateOnlyDisplay(entry.occurredOn)}
					</span>
				</div>
				<div className="truncate text-sm">{title}</div>
				{context ? (
					<div className="truncate text-xs text-muted-foreground">
						{context}
					</div>
				) : null}
			</div>
			<div className="flex shrink-0 flex-col items-end gap-1">
				{entry.amount ? (
					<Amount
						signed
						amount={entry.amount.amountMinor}
						currencyCode={entry.amount.currencyCode}
						className="text-sm font-medium"
					/>
				) : null}
				{actions}
			</div>
		</li>
	);
}
