import {
	type Freq,
	intervalSummary,
	isValidRule,
	occurrences,
	upcoming,
} from "@/lib/recurrence";
import cases from "../../../testdata/recurrence_cases.json";

// The same file drives backend/internal/recurrence tests.
type Case = {
	name: string;
	freq: Freq;
	interval: number;
	start: string;
	end: string | null;
	count: number;
	expected: string[];
};

describe("occurrences (shared cases)", () => {
	it.each(cases as Case[])("$name", (c) => {
		const rule = {
			freq: c.freq,
			interval: c.interval,
			start: c.start,
			end: c.end,
		};
		expect(occurrences(rule, c.count)).toEqual(c.expected);
	});
});

describe("occurrences", () => {
	it("includes the end date and stops after it", () => {
		const rule = {
			freq: "weekly",
			interval: 1,
			start: "2026-01-01",
			end: "2026-01-15",
		} as const;
		expect(occurrences(rule, 10)).toEqual([
			"2026-01-01",
			"2026-01-08",
			"2026-01-15",
		]);
	});
	it("clamps yearly Feb 29 and returns to it in leap years", () => {
		const rule = { freq: "yearly", interval: 1, start: "2028-02-29" } as const;
		expect(occurrences(rule, 5)).toEqual([
			"2028-02-29",
			"2029-02-28",
			"2030-02-28",
			"2031-02-28",
			"2032-02-29",
		]);
	});
	it("returns nothing for an invalid rule", () => {
		expect(
			occurrences({ freq: "daily", interval: 0, start: "2026-01-01" }, 3),
		).toEqual([]);
		expect(
			occurrences({ freq: "daily", interval: 1, start: "2026-02-30" }, 3),
		).toEqual([]);
		expect(
			occurrences(
				{ freq: "daily", interval: 1, start: "2026-02-10", end: "2026-02-01" },
				3,
			),
		).toEqual([]);
	});
});

describe("upcoming", () => {
	it("matches occurrences() filtered by the window, for every case", () => {
		for (const c of cases as Case[]) {
			const rule = {
				freq: c.freq,
				interval: c.interval,
				start: c.start,
				end: c.end,
			};
			const all = occurrences(rule, 60);
			const from = all[2] ?? c.start;
			const to = all[10] ?? "2100-01-01";
			expect(upcoming(rule, from, to)).toEqual(
				all.filter((d) => d >= from && d <= to),
			);
		}
	});
	it("starts at the first occurrence on or after from", () => {
		const rule = {
			freq: "monthly",
			interval: 1,
			start: "2026-01-31",
		} as const;
		expect(upcoming(rule, "2026-02-01", "2026-05-31")).toEqual([
			"2026-02-28",
			"2026-03-31",
			"2026-04-30",
			"2026-05-31",
		]);
	});
	it("respects the end date and the limit", () => {
		const rule = {
			freq: "daily",
			interval: 1,
			start: "2026-01-01",
			end: "2026-01-04",
		} as const;
		expect(upcoming(rule, "2026-01-03", "2026-02-01")).toEqual([
			"2026-01-03",
			"2026-01-04",
		]);
		expect(
			upcoming({ ...rule, end: null }, "2026-01-03", "2026-02-01", 2),
		).toEqual(["2026-01-03", "2026-01-04"]);
	});
	it("handles a from date before the start", () => {
		const rule = { freq: "weekly", interval: 2, start: "2026-03-01" } as const;
		expect(upcoming(rule, "2026-01-01", "2026-03-20")).toEqual([
			"2026-03-01",
			"2026-03-15",
		]);
	});
});

describe("helpers", () => {
	it("validates rules", () => {
		expect(
			isValidRule({ freq: "daily", interval: 365, start: "2026-01-01" }),
		).toBe(true);
		expect(
			isValidRule({ freq: "daily", interval: 366, start: "2026-01-01" }),
		).toBe(false);
		expect(
			isValidRule({ freq: "daily", interval: 1.5, start: "2026-01-01" }),
		).toBe(false);
	});
	it("summarizes the interval", () => {
		expect(intervalSummary("weekly", 2)).toBe("Every 2 weeks");
		expect(intervalSummary("monthly", 1)).toBe("Every month");
	});
});
