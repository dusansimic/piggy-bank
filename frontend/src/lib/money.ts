// Money helpers. Amounts are bigint minor units (cents, para). No floats.

const AMOUNT_RE = /^([+-])?(\d*)(?:[.,](\d*))?$/;

/**
 * Parse user input into minor units.
 * Accepts "," or "." as decimal mark and an optional sign.
 * Returns null for empty input, junk, no digits, or too many decimals.
 */
export function parseMoney(input: string, minorUnits: number): bigint | null {
	const match = AMOUNT_RE.exec(input.trim());
	if (!match) return null;
	const [, sign, whole = "", fraction = ""] = match;
	if (whole === "" && fraction === "") return null;
	if (fraction.length > minorUnits) return null;
	const digits = whole + fraction.padEnd(minorUnits, "0");
	const value = BigInt(digits === "" ? "0" : digits);
	return sign === "-" ? -value : value;
}

/** Plain decimal string with "." mark, for example 123456n with 2 -> "1234.56". */
export function toDecimalString(amount: bigint, minorUnits: number): string {
	const negative = amount < 0n;
	const abs = (negative ? -amount : amount)
		.toString()
		.padStart(minorUnits + 1, "0");
	const whole = abs.slice(0, abs.length - minorUnits);
	const fraction = abs.slice(abs.length - minorUnits);
	return `${negative ? "-" : ""}${whole}${minorUnits > 0 ? `.${fraction}` : ""}`;
}

/**
 * Format as currency. The decimal string goes to Intl.NumberFormat directly,
 * so large values keep full precision (no Number conversion).
 */
export function formatMoney(
	amount: bigint,
	currencyCode: string,
	minorUnits: number,
	locale?: string,
): string {
	return new Intl.NumberFormat(locale, {
		style: "currency",
		currency: currencyCode,
		minimumFractionDigits: minorUnits,
		maximumFractionDigits: minorUnits,
	}).format(toDecimalString(amount, minorUnits) as `${number}`);
}
