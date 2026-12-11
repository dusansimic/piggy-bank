import { addDays, addMonths, differenceInCalendarDays } from "date-fns";
import { RecurFreq } from "@/gen/piggybank/v1/common_pb";
import { formatDateOnly, parseDateOnly } from "@/lib/dates";

// Port of backend/internal/recurrence. Occurrence n is always computed from the
// start date, never from the previous occurrence, so a monthly rule that starts
// on Jan 31 gives Jan 31, Feb 28, Mar 31. Dates are "YYYY-MM-DD" strings.

export type Freq = "daily" | "weekly" | "monthly" | "yearly";

export type Rule = {
	freq: Freq;
	interval: number;
	/** "YYYY-MM-DD". */
	start: string;
	/** "YYYY-MM-DD", inclusive. null or "" = no end. */
	end?: string | null;
};

/** Same cap as the backend. */
export const MAX_UPCOMING = 1000;

const FREQ_BY_ENUM: Partial<Record<RecurFreq, Freq>> = {
	[RecurFreq.DAILY]: "daily",
	[RecurFreq.WEEKLY]: "weekly",
	[RecurFreq.MONTHLY]: "monthly",
	[RecurFreq.YEARLY]: "yearly",
};

export function freqFromEnum(value: RecurFreq): Freq | null {
	return FREQ_BY_ENUM[value] ?? null;
}

export function freqToEnum(freq: Freq): RecurFreq {
	switch (freq) {
		case "daily":
			return RecurFreq.DAILY;
		case "weekly":
			return RecurFreq.WEEKLY;
		case "monthly":
			return RecurFreq.MONTHLY;
		case "yearly":
			return RecurFreq.YEARLY;
	}
}

/** Rule fields are usable: known freq, interval 1..365, valid dates, end >= start. */
export function isValidRule(rule: Rule): boolean {
	if (!Number.isInteger(rule.interval)) return false;
	if (rule.interval < 1 || rule.interval > 365) return false;
	if (parseDateOnly(rule.start) === null) return false;
	if (rule.end) {
		if (parseDateOnly(rule.end) === null || rule.end < rule.start) return false;
	}
	return true;
}

/** Occurrence n (n >= 0) of the rule, ignoring the end date. */
function occurrenceAt(rule: Rule, start: Date, n: number): Date {
	const step = n * rule.interval;
	switch (rule.freq) {
		case "daily":
			return addDays(start, step);
		case "weekly":
			return addDays(start, step * 7);
		case "monthly":
			// addMonths clamps to the last day of the month.
			return addMonths(start, step);
		case "yearly":
			return addMonths(start, step * 12);
	}
}

function monthsBetween(a: Date, b: Date): number {
	return (b.getFullYear() - a.getFullYear()) * 12 + b.getMonth() - a.getMonth();
}

/** Smallest n >= 0 whose occurrence is on or after `from`. */
function firstIndexOnOrAfter(rule: Rule, start: Date, from: Date): number {
	if (start >= from) return 0;
	let n: number;
	switch (rule.freq) {
		case "daily":
			n = Math.floor(differenceInCalendarDays(from, start) / rule.interval);
			break;
		case "weekly":
			n = Math.floor(
				differenceInCalendarDays(from, start) / (7 * rule.interval),
			);
			break;
		case "monthly":
			n = Math.floor(monthsBetween(start, from) / rule.interval);
			break;
		case "yearly":
			n = Math.floor(monthsBetween(start, from) / (12 * rule.interval));
			break;
	}
	while (n > 0 && occurrenceAt(rule, start, n - 1) >= from) n--;
	while (occurrenceAt(rule, start, n) < from) n++;
	return n;
}

/**
 * The first `count` occurrences from the start (end date inclusive). Returns
 * an empty list for an invalid rule.
 */
export function occurrences(rule: Rule, count: number): string[] {
	const start = isValidRule(rule) ? parseDateOnly(rule.start) : null;
	if (!start) return [];
	const out: string[] = [];
	for (let n = 0; out.length < Math.min(count, MAX_UPCOMING); n++) {
		const date = formatDateOnly(occurrenceAt(rule, start, n));
		if (rule.end && date > rule.end) break;
		out.push(date);
	}
	return out;
}

/**
 * Occurrences with from <= date <= to (inclusive, not after the end date).
 * `limit` caps the result (default and maximum: MAX_UPCOMING).
 */
export function upcoming(
	rule: Rule,
	from: string,
	to: string,
	limit = MAX_UPCOMING,
): string[] {
	const start = isValidRule(rule) ? parseDateOnly(rule.start) : null;
	const fromDate = parseDateOnly(from);
	if (!start || !fromDate || parseDateOnly(to) === null) return [];
	const out: string[] = [];
	const cap = Math.min(limit, MAX_UPCOMING);
	for (
		let n = firstIndexOnOrAfter(rule, start, fromDate);
		out.length < cap;
		n++
	) {
		const date = formatDateOnly(occurrenceAt(rule, start, n));
		if (date > to || (rule.end && date > rule.end)) break;
		out.push(date);
	}
	return out;
}

const UNIT: Record<Freq, [string, string]> = {
	daily: ["day", "days"],
	weekly: ["week", "weeks"],
	monthly: ["month", "months"],
	yearly: ["year", "years"],
};

const EVERY: Record<Freq, string> = {
	daily: "Every day",
	weekly: "Every week",
	monthly: "Every month",
	yearly: "Every year",
};

/** "Every 2 weeks" or "Every month". */
export function intervalSummary(freq: Freq, interval: number): string {
	return interval === 1 ? EVERY[freq] : `Every ${interval} ${UNIT[freq][1]}`;
}

/** Sum of the line amounts per currency, in order of first appearance. */
export function sumByCurrency(
	lines: { amount?: { amountMinor: bigint; currencyCode: string } }[],
): { currencyCode: string; amountMinor: bigint }[] {
	const totals = new Map<string, bigint>();
	for (const l of lines) {
		if (!l.amount) continue;
		totals.set(
			l.amount.currencyCode,
			(totals.get(l.amount.currencyCode) ?? 0n) + l.amount.amountMinor,
		);
	}
	return [...totals].map(([currencyCode, amountMinor]) => ({
		currencyCode,
		amountMinor,
	}));
}
