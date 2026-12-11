import { formatMoney } from "@/lib/money";
import { cn } from "@/lib/utils";

export type LimitStatus = "ok" | "warning" | "over";

/** green < 80 %, amber 80-100 %, red > 100 %. Integer math only. */
export function limitStatus(spent: bigint, limit: bigint): LimitStatus {
	if (limit <= 0n) return spent > 0n ? "over" : "ok";
	if (spent * 100n > limit * 100n) return "over";
	if (spent * 100n >= limit * 80n) return "warning";
	return "ok";
}

const FILL: Record<LimitStatus, string> = {
	ok: "bg-green-500",
	warning: "bg-amber-500",
	over: "bg-red-500",
};

type LimitBarProps = {
	spent: bigint;
	limit: bigint;
	currencyCode: string;
	minorUnits: number;
	/** For example "This week" or "Last 30 days". */
	periodLabel: string;
	locale?: string;
	className?: string;
};

export function LimitBar({
	spent,
	limit,
	currencyCode,
	minorUnits,
	periodLabel,
	locale,
	className,
}: LimitBarProps) {
	const status = limitStatus(spent, limit);
	const percent =
		limit > 0n
			? Number(spent < 0n ? 0n : (spent * 100n) / limit)
			: spent > 0n
				? 100
				: 0;
	const width = Math.min(100, Math.max(0, percent));
	const label = `${formatMoney(spent, currencyCode, minorUnits, locale)} / ${formatMoney(limit, currencyCode, minorUnits, locale)}`;
	return (
		<div className={cn("space-y-1", className)} data-status={status}>
			<div className="flex items-baseline justify-between gap-2 text-sm">
				<span className="text-muted-foreground">{periodLabel}</span>
				<span className="tabular-nums">{label}</span>
			</div>
			<div
				role="progressbar"
				aria-label={`${periodLabel} limit`}
				aria-valuemin={0}
				aria-valuemax={100}
				aria-valuenow={width}
				aria-valuetext={`${label} (${percent}%)`}
				className="h-2 overflow-hidden rounded-full bg-muted"
			>
				<div
					data-testid="limit-fill"
					className={cn("h-full rounded-full", FILL[status])}
					style={{ width: `${width}%` }}
				/>
			</div>
		</div>
	);
}
