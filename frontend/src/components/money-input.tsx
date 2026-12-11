import { type ComponentProps, useState } from "react";
import { Input } from "@/components/ui/input";
import { parseMoney, toDecimalString } from "@/lib/money";

type MoneyInputProps = Omit<
	ComponentProps<"input">,
	"value" | "defaultValue" | "onChange" | "type"
> & {
	/** Amount in minor units. null = empty. */
	value: bigint | null;
	onChange: (value: bigint | null) => void;
	minorUnits: number;
	/** Shown after the field, for example "EUR". */
	currencyCode?: string;
};

/**
 * Text input for money. Accepts "," and "." as decimal mark, emits bigint
 * minor units (null when empty or invalid). Reformats on blur.
 */
export function MoneyInput({
	value,
	onChange,
	minorUnits,
	currencyCode,
	className,
	onBlur,
	...props
}: MoneyInputProps) {
	const [text, setText] = useState(() =>
		value === null ? "" : toDecimalString(value, minorUnits),
	);
	const [lastEmitted, setLastEmitted] = useState<bigint | null>(value);

	// Value changed from outside (form reset, preset): show it.
	if (value !== lastEmitted) {
		setLastEmitted(value);
		setText(value === null ? "" : toDecimalString(value, minorUnits));
	}

	const invalid = text.trim() !== "" && parseMoney(text, minorUnits) === null;

	return (
		<div className="flex items-center gap-2">
			<Input
				{...props}
				className={className}
				type="text"
				inputMode={minorUnits > 0 ? "decimal" : "numeric"}
				autoComplete="off"
				value={text}
				aria-invalid={invalid || props["aria-invalid"] ? true : undefined}
				onChange={(e) => {
					const next = e.target.value;
					const parsed = parseMoney(next, minorUnits);
					setText(next);
					setLastEmitted(parsed);
					onChange(parsed);
				}}
				onBlur={(e) => {
					const parsed = parseMoney(text, minorUnits);
					if (parsed !== null) setText(toDecimalString(parsed, minorUnits));
					onBlur?.(e);
				}}
			/>
			{currencyCode ? (
				<span className="text-sm text-muted-foreground">{currencyCode}</span>
			) : null}
		</div>
	);
}
