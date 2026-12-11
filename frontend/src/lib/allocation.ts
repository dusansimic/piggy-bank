import type { MessageInitShape } from "@bufbuild/protobuf";
import type { AllocationItemSchema } from "@/gen/piggybank/v1/common_pb";

export type RuleMode = "fixed" | "ratio";

/** One editable row of an allocation. */
export type AllocationRow = {
	key: string;
	/** Envelope id (or the index as text in "envelope_index" mode). "" = none. */
	envelopeId: string;
	mode: RuleMode;
	/** Minor units for "fixed" rows. */
	fixed: bigint | null;
	/** Text for "ratio" rows, for example "12.5". */
	percent: string;
};

export const MAX_WEIGHT = 1_000_000;

let rowCounter = 0;
export function newRow(init: Partial<AllocationRow> = {}): AllocationRow {
	rowCounter += 1;
	return {
		key: `row-${rowCounter}`,
		envelopeId: "",
		mode: "ratio",
		fixed: null,
		percent: "",
		...init,
	};
}

/** Row without any input (safe to drop on submit). */
export function isBlankRow(row: AllocationRow): boolean {
	return (
		row.envelopeId === "" &&
		(row.mode === "fixed" ? row.fixed === null : row.percent.trim() === "")
	);
}

const PERCENT_RE = /^(\d*)(?:[.,](\d{0,2}))?$/;

/**
 * "12.5" -> 1250 (basis points). String parsing only, no floats.
 * Returns null for empty, junk, more than 2 decimals, zero, or above the
 * server maximum weight.
 */
export function percentToBasisPoints(input: string): number | null {
	const m = PERCENT_RE.exec(input.trim());
	if (!m) return null;
	const [, whole = "", fraction = ""] = m;
	if (whole === "" && fraction === "") return null;
	const bp =
		BigInt(whole === "" ? "0" : whole) * 100n + BigInt(fraction.padEnd(2, "0"));
	if (bp <= 0n || bp > BigInt(MAX_WEIGHT)) return null;
	return Number(bp);
}

/** 1250 -> "12.5", 3000 -> "30". */
export function basisPointsToPercent(bp: number): string {
	const whole = Math.floor(bp / 100);
	const fraction = String(bp % 100)
		.padStart(2, "0")
		.replace(/0+$/, "");
	return fraction === "" ? String(whole) : `${whole}.${fraction}`;
}

export type AllocationItemInit = MessageInitShape<typeof AllocationItemSchema>;

/** Rule value of a row, or null when the row is not complete. */
export function rowToItem(row: AllocationRow): AllocationItemInit | null {
	if (row.envelopeId === "") return null;
	if (row.mode === "fixed") {
		if (row.fixed === null || row.fixed <= 0n) return null;
		return {
			envelopeId: row.envelopeId,
			rule: { case: "fixedMinor", value: row.fixed },
		};
	}
	const weight = percentToBasisPoints(row.percent);
	if (weight === null) return null;
	return {
		envelopeId: row.envelopeId,
		rule: { case: "ratioWeight", value: weight },
	};
}

/**
 * Complete rows as request items. `rowIndexes[i]` is the form row of
 * `items[i]`, so backend errors like "items[1]: ..." find their row.
 */
export function rowsToItems(rows: AllocationRow[]): {
	items: AllocationItemInit[];
	rowIndexes: number[];
} {
	const items: AllocationItemInit[] = [];
	const rowIndexes: number[] = [];
	rows.forEach((row, i) => {
		const item = rowToItem(row);
		if (item) {
			items.push(item);
			rowIndexes.push(i);
		}
	});
	return { items, rowIndexes };
}

type ItemLike = {
	envelopeId: string;
	rule:
		| { case: "fixedMinor"; value: bigint }
		| { case: "ratioWeight"; value: number }
		| { case: undefined; value?: undefined };
};

export function itemsToRows(items: ItemLike[]): AllocationRow[] {
	return items.map((item) =>
		item.rule.case === "fixedMinor"
			? newRow({
					envelopeId: item.envelopeId,
					mode: "fixed",
					fixed: item.rule.value,
				})
			: newRow({
					envelopeId: item.envelopeId,
					mode: "ratio",
					percent:
						item.rule.case === "ratioWeight"
							? basisPointsToPercent(item.rule.value)
							: "",
				}),
	);
}

export type LocalPreview = {
	amounts: bigint[];
	fixedTotal: bigint;
	remainder: bigint;
	unallocated: bigint;
};

/**
 * Same algorithm as the server (largest remainder, ties to the lower
 * position). Used only when there is no account yet (new account form).
 * Rows must be complete.
 */
export function previewLocally(
	total: bigint,
	rules: { fixed: bigint | null; weight: number | null }[],
): LocalPreview {
	const fixedTotal = rules.reduce((s, r) => s + (r.fixed ?? 0n), 0n);
	const remainder = total - fixedTotal;
	const amounts = rules.map((r) => r.fixed ?? 0n);
	const ratioIdx = rules.flatMap((r, i) => (r.weight === null ? [] : [i]));
	if (remainder < 0n) {
		return { amounts, fixedTotal, remainder, unallocated: 0n };
	}
	if (ratioIdx.length === 0) {
		return { amounts, fixedTotal, remainder, unallocated: remainder };
	}
	const totalWeight = ratioIdx.reduce(
		(s, i) => s + BigInt(rules[i]?.weight ?? 0),
		0n,
	);
	const rems: { i: number; rem: bigint }[] = [];
	let given = 0n;
	for (const i of ratioIdx) {
		const w = BigInt(rules[i]?.weight ?? 0);
		const base = (remainder * w) / totalWeight;
		amounts[i] = base;
		given += base;
		rems.push({ i, rem: (remainder * w) % totalWeight });
	}
	let left = remainder - given;
	rems.sort((a, b) => (a.rem === b.rem ? a.i - b.i : a.rem > b.rem ? -1 : 1));
	for (const { i } of rems) {
		if (left <= 0n) break;
		amounts[i] = (amounts[i] ?? 0n) + 1n;
		left -= 1n;
	}
	return { amounts, fixedTotal, remainder, unallocated: 0n };
}
