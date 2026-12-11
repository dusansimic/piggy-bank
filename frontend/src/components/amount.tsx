import { useCurrencies } from "@/hooks/use-finance";
import { cn } from "@/lib/utils";

type AmountProps = {
	amount: bigint;
	currencyCode: string;
	/** Show "+" for positive amounts and color by sign (ledger rows). */
	signed?: boolean;
	className?: string;
};

/** Formatted money. Negative values are red. */
export function Amount({
	amount,
	currencyCode,
	signed = false,
	className,
}: AmountProps) {
	const { format } = useCurrencies();
	const negative = amount < 0n;
	const text = `${signed && amount > 0n ? "+" : ""}${format(amount, currencyCode)}`;
	return (
		<span
			data-negative={negative ? "true" : undefined}
			className={cn(
				"tabular-nums",
				negative && "text-red-500",
				signed && amount > 0n && "text-green-500",
				className,
			)}
		>
			{text}
		</span>
	);
}
