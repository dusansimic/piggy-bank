import {
	addDaysToDateOnly,
	formatDateOnly,
	formatDateOnlyDisplay,
	parseDateOnly,
	todayIn,
} from "@/lib/dates";

describe("parseDateOnly", () => {
	it("parses valid dates", () => {
		const d = parseDateOnly("2026-02-28");
		expect(d?.getFullYear()).toBe(2026);
		expect(d?.getMonth()).toBe(1);
		expect(d?.getDate()).toBe(28);
	});
	it("parses leap day", () => {
		expect(parseDateOnly("2028-02-29")).not.toBeNull();
	});
	it.each([
		"2026-02-30",
		"2026-13-01",
		"2026-2-1",
		"26-02-01",
		"",
		"abc",
		"2026-02-28T00:00",
	])("rejects %j", (v) => {
		expect(parseDateOnly(v)).toBeNull();
	});
});

describe("formatDateOnly", () => {
	it("round trips", () => {
		const d = parseDateOnly("2026-12-31");
		expect(d && formatDateOnly(d)).toBe("2026-12-31");
	});
});

describe("addDaysToDateOnly", () => {
	it("crosses month and year", () => {
		expect(addDaysToDateOnly("2026-12-31", 1)).toBe("2027-01-01");
		expect(addDaysToDateOnly("2026-03-01", -1)).toBe("2026-02-28");
		expect(addDaysToDateOnly("2028-02-28", 1)).toBe("2028-02-29");
	});
	it("throws for invalid input", () => {
		expect(() => addDaysToDateOnly("nope", 1)).toThrow(RangeError);
	});
});

describe("formatDateOnlyDisplay", () => {
	it("formats with a pattern and passes junk through", () => {
		expect(formatDateOnlyDisplay("2026-03-05", "dd/MM/yyyy")).toBe(
			"05/03/2026",
		);
		expect(formatDateOnlyDisplay("junk")).toBe("junk");
	});
});

describe("todayIn", () => {
	it("uses the time zone of the argument", () => {
		const now = new Date("2026-06-30T23:30:00Z");
		expect(todayIn("UTC", now)).toBe("2026-06-30");
		expect(todayIn("Europe/Belgrade", now)).toBe("2026-07-01");
		expect(todayIn("America/Los_Angeles", now)).toBe("2026-06-30");
	});
});
