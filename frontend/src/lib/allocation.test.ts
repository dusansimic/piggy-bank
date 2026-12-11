import {
	basisPointsToPercent,
	newRow,
	percentToBasisPoints,
	previewLocally,
	rowsToItems,
} from "@/lib/allocation";

describe("percentToBasisPoints", () => {
	it.each([
		["50", 5000],
		["12.5", 1250],
		["12,5", 1250],
		["0.01", 1],
		["33.33", 3333],
		[".5", 50],
		["100", 10000],
	])("%s -> %i", (input, bp) => {
		expect(percentToBasisPoints(input)).toBe(bp);
	});

	it.each(["", "abc", "-5", "0", "0.00", "12.345", "1e3", "10001"])(
		"rejects %j",
		(input) => {
			expect(percentToBasisPoints(input)).toBeNull();
		},
	);

	it("round trips", () => {
		for (const bp of [1, 50, 1250, 3000, 5000, 10000, 12345]) {
			expect(percentToBasisPoints(basisPointsToPercent(bp))).toBe(bp);
		}
	});
});

describe("previewLocally", () => {
	it("example A: 100 000.00 with fixed 40 000 and 50/30/20", () => {
		const r = previewLocally(10_000_000n, [
			{ fixed: 4_000_000n, weight: null },
			{ fixed: null, weight: 5000 },
			{ fixed: null, weight: 3000 },
			{ fixed: null, weight: 2000 },
		]);
		expect(r.amounts).toEqual([4_000_000n, 3_000_000n, 1_800_000n, 1_200_000n]);
		expect(r.remainder).toBe(6_000_000n);
		expect(r.unallocated).toBe(0n);
	});

	it("example B: 100.00 split 1:1:1 gives the cent to the first", () => {
		const r = previewLocally(10_000n, [
			{ fixed: null, weight: 1 },
			{ fixed: null, weight: 1 },
			{ fixed: null, weight: 1 },
		]);
		expect(r.amounts).toEqual([3334n, 3333n, 3333n]);
	});

	it("reports unallocated money without ratio rows", () => {
		const r = previewLocally(10_000n, [{ fixed: 4_000n, weight: null }]);
		expect(r.unallocated).toBe(6_000n);
	});

	it("reports over-allocation as negative remainder", () => {
		const r = previewLocally(1_000n, [{ fixed: 4_000n, weight: null }]);
		expect(r.remainder).toBe(-3_000n);
		expect(r.unallocated).toBe(0n);
	});
});

describe("rowsToItems", () => {
	it("skips incomplete rows and keeps the row index", () => {
		const rows = [
			newRow({ envelopeId: "a", mode: "ratio", percent: "12.5" }),
			newRow({ envelopeId: "", mode: "ratio", percent: "10" }),
			newRow({ envelopeId: "b", mode: "fixed", fixed: 500n }),
		];
		const { items, rowIndexes } = rowsToItems(rows);
		expect(rowIndexes).toEqual([0, 2]);
		expect(items[0]?.rule).toEqual({ case: "ratioWeight", value: 1250 });
		expect(items[1]?.rule).toEqual({ case: "fixedMinor", value: 500n });
	});
});
