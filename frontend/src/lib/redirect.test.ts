import { safeReturnPath } from "@/lib/redirect";

describe("safeReturnPath", () => {
	it("keeps relative paths", () => {
		expect(safeReturnPath("/settings?x=1#a")).toBe("/settings?x=1#a");
	});
	it.each([
		null,
		undefined,
		"",
		"settings",
		"//evil.com",
		"/\\evil.com",
		"https://evil.com",
		"javascript:alert(1)",
	])("falls back for %j", (v) => {
		expect(safeReturnPath(v)).toBe("/");
	});
});
