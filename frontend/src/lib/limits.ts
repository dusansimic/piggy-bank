import { LimitPeriod } from "@/gen/piggybank/v1/common_pb";

export function periodLabel(period: LimitPeriod, rollingDays: number): string {
	switch (period) {
		case LimitPeriod.WEEK:
			return "Calendar week";
		case LimitPeriod.MONTH:
			return "Calendar month";
		case LimitPeriod.YEAR:
			return "Calendar year";
		case LimitPeriod.ROLLING_DAYS:
			return `Last ${rollingDays} days`;
		default:
			return "Limit";
	}
}

/** Order for the "add limit" form: week and month first. */
export const PERIOD_CHOICES: { value: LimitPeriod; label: string }[] = [
	{ value: LimitPeriod.WEEK, label: "Calendar week" },
	{ value: LimitPeriod.MONTH, label: "Calendar month" },
	{ value: LimitPeriod.YEAR, label: "Calendar year" },
	{ value: LimitPeriod.ROLLING_DAYS, label: "Rolling N days" },
];
