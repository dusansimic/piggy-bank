import { mapRowError, parseFieldError } from "@/lib/field-errors";

describe("parseFieldError", () => {
	it("parses an indexed path with a sub field", () => {
		expect(parseFieldError("lines[2].envelope_id: not found")).toEqual({
			field: "lines",
			index: 2,
			subField: "envelope_id",
			text: "not found",
		});
	});

	it("parses a plain field", () => {
		expect(
			parseFieldError("items: unallocated remainder 6.00 RSD: add a row"),
		).toMatchObject({
			field: "items",
			text: "unallocated remainder 6.00 RSD: add a row",
		});
	});

	it("returns null without a path", () => {
		expect(parseFieldError("Something went wrong")).toBeNull();
	});
});

describe("mapRowError", () => {
	it("maps a request index to a form row", () => {
		const r = mapRowError("lines[1].amount_minor: too big", "lines", [0, 3]);
		expect(r).toEqual({ rows: { 3: "too big" }, form: null });
	});

	it("uses the index directly without a map", () => {
		expect(mapRowError("items[0].envelope_id: bad", "items").rows).toEqual({
			0: "bad",
		});
	});

	it("falls back to a form error", () => {
		expect(mapRowError("items: fixed amounts exceed total", "items")).toEqual({
			rows: {},
			form: "items: fixed amounts exceed total",
		});
		expect(mapRowError("lines[9].x: y", "lines", [0]).form).not.toBeNull();
	});
});
