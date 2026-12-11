import { addDays, format, isValid, parse } from "date-fns";

// Business dates are "YYYY-MM-DD" strings (no time, no zone).
const DATE_FORMAT = "yyyy-MM-dd";

/** Parse "YYYY-MM-DD" into a local-midnight Date. Returns null when invalid. */
export function parseDateOnly(value: string): Date | null {
	if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return null;
	const date = parse(value, DATE_FORMAT, new Date(2000, 0, 1));
	if (!isValid(date) || format(date, DATE_FORMAT) !== value) return null;
	return date;
}

/** Format a Date (local fields) as "YYYY-MM-DD". */
export function formatDateOnly(date: Date): string {
	return format(date, DATE_FORMAT);
}

/** Add days to a "YYYY-MM-DD" string. Throws on invalid input. */
export function addDaysToDateOnly(value: string, days: number): string {
	const date = parseDateOnly(value);
	if (!date) throw new RangeError(`Invalid date: ${value}`);
	return formatDateOnly(addDays(date, days));
}

/** Format a "YYYY-MM-DD" string for display with a date-fns pattern. */
export function formatDateOnlyDisplay(
	value: string,
	pattern = "d MMM yyyy",
): string {
	const date = parseDateOnly(value);
	return date ? format(date, pattern) : value;
}

/** Today as "YYYY-MM-DD" in an IANA time zone. */
export function todayIn(timeZone: string, now: Date = new Date()): string {
	const parts = new Intl.DateTimeFormat("en-CA", {
		timeZone,
		year: "numeric",
		month: "2-digit",
		day: "2-digit",
	}).formatToParts(now);
	const get = (type: string) => parts.find((p) => p.type === type)?.value ?? "";
	return `${get("year")}-${get("month")}-${get("day")}`;
}
