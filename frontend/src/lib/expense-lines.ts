import type { Account } from "@/gen/piggybank/v1/account_pb";
import type { Envelope } from "@/gen/piggybank/v1/common_pb";

/** One editable expense line. */
export type ExpenseLineRow = {
	key: string;
	envelopeId: string;
	/** Minor units of the envelope's account currency. */
	amount: bigint | null;
};

let counter = 0;
export function newLineRow(init: Partial<ExpenseLineRow> = {}): ExpenseLineRow {
	counter += 1;
	return { key: `line-${counter}`, envelopeId: "", amount: null, ...init };
}

export type EnvelopeInfo = { account: Account; envelope: Envelope };

/** Envelope id -> its account and envelope data. */
export function envelopeIndex(accounts: Account[]): Map<string, EnvelopeInfo> {
	const map = new Map<string, EnvelopeInfo>();
	for (const account of accounts) {
		for (const envelope of account.envelopes) {
			map.set(envelope.id, { account, envelope });
		}
	}
	return map;
}

/** Complete rows (envelope + amount above zero) as request lines. */
export function completeLines(rows: ExpenseLineRow[]) {
	const lines: { envelopeId: string; amountMinor: bigint }[] = [];
	const rowIndexes: number[] = [];
	rows.forEach((r, i) => {
		if (r.envelopeId !== "" && r.amount !== null && r.amount > 0n) {
			lines.push({ envelopeId: r.envelopeId, amountMinor: r.amount });
			rowIndexes.push(i);
		}
	});
	return { lines, rowIndexes };
}

export type Subtotal = { currencyCode: string; amount: bigint };

/** Sum per currency, in order of first appearance. */
export function subtotalsByCurrency(
	rows: ExpenseLineRow[],
	index: Map<string, EnvelopeInfo>,
): Subtotal[] {
	const totals = new Map<string, bigint>();
	for (const row of rows) {
		const info = index.get(row.envelopeId);
		if (!info || row.amount === null || row.amount <= 0n) continue;
		const code = info.account.currencyCode;
		totals.set(code, (totals.get(code) ?? 0n) + row.amount);
	}
	return [...totals].map(([currencyCode, amount]) => ({
		currencyCode,
		amount,
	}));
}
