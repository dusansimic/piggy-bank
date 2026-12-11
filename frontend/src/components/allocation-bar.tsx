import { dotClass } from "@/lib/palette";
import { cn } from "@/lib/utils";

export type BarSegment = { key: string; amount: bigint; color: string };

type AllocationBarProps = {
	total: bigint;
	segments: BarSegment[];
	/** Part of the total that no line gets. Drawn amber. */
	unallocated: bigint;
	/** Fixed amounts exceed the total. The bar turns red. */
	over: boolean;
};

/** Share in 1/100 percent, integer math only. */
function share(part: bigint, total: bigint): number {
	if (total <= 0n || part <= 0n) return 0;
	return Number((part * 10000n) / total) / 100;
}

/** Stacked bar: one segment per envelope, amber for what is left over. */
export function AllocationBar({
	total,
	segments,
	unallocated,
	over,
}: AllocationBarProps) {
	return (
		<div
			role="img"
			aria-label="Allocation"
			data-state={over ? "over" : unallocated > 0n ? "remainder" : "ok"}
			className={cn(
				"flex h-3 w-full overflow-hidden rounded-full bg-muted",
				over && "bg-red-500/60",
			)}
		>
			{over
				? null
				: segments.map((s) => (
						<div
							key={s.key}
							className={cn(
								"h-full border-r border-background",
								dotClass(s.color),
							)}
							style={{ width: `${share(s.amount, total)}%` }}
						/>
					))}
			{!over && unallocated > 0n ? (
				<div
					data-testid="bar-remainder"
					className="h-full bg-amber-500"
					style={{ width: `${share(unallocated, total)}%` }}
				/>
			) : null}
		</div>
	);
}
