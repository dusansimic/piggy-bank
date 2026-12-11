import { formatMoney, parseMoney, toDecimalString } from "@/lib/money";

describe("parseMoney", () => {
	it.each([
		["12.34", 2, 1234n],
		["12,34", 2, 1234n],
		["12", 2, 1200n],
		["12.5", 2, 1250n],
		[".5", 2, 50n],
		["5.", 2, 500n],
		["  7.00 ", 2, 700n],
		["-12.34", 2, -1234n],
		["+3", 2, 300n],
		["-0", 2, 0n],
		["0.01", 2, 1n],
		["1500", 0, 1500n],
		["1500", 0, 1500n],
		["1,234", 3, 1234n],
		["1.5", 3, 1500n],
		["0.001", 3, 1n],
		["9007199254740993.99", 2, 900719925474099399n],
		["12345678901234567890", 2, 1234567890123456789000n],
	])("parses %j with %i decimals as %s", (input, minor, expected) => {
		expect(parseMoney(input, minor)).toBe(expected);
	});

	it.each([
		["", 2],
		["  ", 2],
		["abc", 2],
		["12.345", 2],
		["1.5", 0],
		["1,234.56", 2],
		["1.234,56", 2],
		["--5", 2],
		["5-", 2],
		["1e3", 2],
		["1 000", 2],
		["€5", 2],
		[".", 2],
		["-", 2],
		["1..2", 2],
		["0x10", 2],
	])("rejects %j with %i decimals", (input, minor) => {
		expect(parseMoney(input, minor)).toBeNull();
	});
});

describe("toDecimalString", () => {
	it("pads and signs", () => {
		expect(toDecimalString(5n, 2)).toBe("0.05");
		expect(toDecimalString(-1234n, 2)).toBe("-12.34");
		expect(toDecimalString(1500n, 0)).toBe("1500");
		expect(toDecimalString(1n, 3)).toBe("0.001");
		expect(toDecimalString(0n, 2)).toBe("0.00");
	});

	it("round trips with parseMoney", () => {
		for (const v of [0n, 1n, -1n, 99n, 123456789012345678n]) {
			expect(parseMoney(toDecimalString(v, 2), 2)).toBe(v);
		}
	});
});

describe("formatMoney", () => {
	it("formats EUR", () => {
		expect(formatMoney(123456n, "EUR", 2, "en-US")).toBe("€1,234.56");
		expect(formatMoney(123456n, "EUR", 2, "de-DE")).toBe("1.234,56 €");
	});
	it("formats JPY with 0 decimals", () => {
		expect(formatMoney(1500n, "JPY", 0, "en-US")).toBe("¥1,500");
	});
	it("formats RSD", () => {
		expect(formatMoney(1234567n, "RSD", 2, "en-US")).toMatch(
			/RSD\s?12,345\.67/,
		);
	});
	it("formats KWD with 3 decimals", () => {
		expect(formatMoney(1234567n, "KWD", 3, "en-US")).toMatch(
			/KWD\s?1,234\.567/,
		);
	});
	it("formats negatives", () => {
		expect(formatMoney(-5n, "EUR", 2, "en-US")).toBe("-€0.05");
	});
	it("keeps full precision for large values", () => {
		// 2^53 + 1 cents would be rounded by Number
		expect(formatMoney(9007199254740993n, "EUR", 2, "en-US")).toBe(
			"€90,071,992,547,409.93",
		);
		expect(formatMoney(1_000_000_000_000_000_001n, "EUR", 2, "en-US")).toBe(
			"€10,000,000,000,000,000.01",
		);
	});
});
