import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
	NativeSelect,
	NativeSelectOption,
} from "@/components/ui/native-select";
import { formatDateOnlyDisplay } from "@/lib/dates";
import { type Freq, isValidRule, upcoming } from "@/lib/recurrence";

export type ScheduleValue = {
	freq: Freq;
	/** Text of the input, so the user can clear it while typing. */
	interval: string;
	startOn: string;
	/** Empty = no end. */
	endOn: string;
};

export type ScheduleErrors = Partial<
	Record<"freq" | "interval" | "startOn" | "endOn", string>
>;

export const PREVIEW_COUNT = 5;

const FREQS: { value: Freq; label: string; unit: [string, string] }[] = [
	{ value: "daily", label: "Daily", unit: ["day", "days"] },
	{ value: "weekly", label: "Weekly", unit: ["week", "weeks"] },
	{ value: "monthly", label: "Monthly", unit: ["month", "months"] },
	{ value: "yearly", label: "Yearly", unit: ["year", "years"] },
];

type Props = {
	value: ScheduleValue;
	onChange: (value: ScheduleValue) => void;
	/** First date the preview may show ("YYYY-MM-DD"), usually today. */
	previewFrom: string;
	errors?: ScheduleErrors;
};

/** Dates of the preview: the next occurrences from `from`. */
export function previewDates(
	value: ScheduleValue,
	from: string,
	count = PREVIEW_COUNT,
): string[] {
	const rule = {
		freq: value.freq,
		interval: Number(value.interval),
		start: value.startOn,
		end: value.endOn || null,
	};
	if (value.interval.trim() === "" || !isValidRule(rule)) return [];
	return upcoming(rule, from, "9999-12-31", count);
}

/** Schedule inputs of a recurring rule with a live preview of the next dates. */
export function ScheduleFields({
	value,
	onChange,
	previewFrom,
	errors = {},
}: Props) {
	const set = (patch: Partial<ScheduleValue>) =>
		onChange({ ...value, ...patch });
	const dates = previewDates(value, previewFrom);
	const unit = FREQS.find((f) => f.value === value.freq)?.unit ?? ["", ""];
	const interval = Number(value.interval);
	return (
		<div className="space-y-4">
			<div className="grid gap-3 sm:grid-cols-2">
				<div className="space-y-1.5">
					<Label htmlFor="schedule-freq">Repeats</Label>
					<NativeSelect
						id="schedule-freq"
						className="w-full"
						value={value.freq}
						onChange={(e) => set({ freq: e.target.value as Freq })}
						aria-invalid={errors.freq ? true : undefined}
					>
						{FREQS.map((f) => (
							<NativeSelectOption key={f.value} value={f.value}>
								{f.label}
							</NativeSelectOption>
						))}
					</NativeSelect>
					<FieldError text={errors.freq} />
				</div>
				<div className="space-y-1.5">
					<Label htmlFor="schedule-interval">Every</Label>
					<div className="flex items-center gap-2">
						<Input
							id="schedule-interval"
							type="number"
							inputMode="numeric"
							min={1}
							max={365}
							className="w-24"
							value={value.interval}
							onChange={(e) => set({ interval: e.target.value })}
							aria-invalid={errors.interval ? true : undefined}
						/>
						<span className="text-sm text-muted-foreground">
							{interval === 1 ? unit[0] : unit[1]}
						</span>
					</div>
					<FieldError text={errors.interval} />
				</div>
				<div className="space-y-1.5">
					<Label htmlFor="schedule-start">Start date</Label>
					<Input
						id="schedule-start"
						type="date"
						value={value.startOn}
						onChange={(e) => set({ startOn: e.target.value })}
						aria-invalid={errors.startOn ? true : undefined}
					/>
					<FieldError text={errors.startOn} />
				</div>
				<div className="space-y-1.5">
					<Label htmlFor="schedule-end">End date (optional)</Label>
					<Input
						id="schedule-end"
						type="date"
						value={value.endOn}
						onChange={(e) => set({ endOn: e.target.value })}
						aria-invalid={errors.endOn ? true : undefined}
					/>
					<FieldError text={errors.endOn} />
				</div>
			</div>
			<div className="space-y-1" data-testid="schedule-preview">
				<h3 className="text-sm font-medium">Next dates</h3>
				{dates.length === 0 ? (
					<p className="text-sm text-muted-foreground">
						No upcoming dates for this schedule.
					</p>
				) : (
					<ul className="flex flex-wrap gap-1.5">
						{dates.map((d) => (
							<li
								key={d}
								data-date={d}
								className="rounded-full border px-2 py-0.5 text-xs tabular-nums"
							>
								{formatDateOnlyDisplay(d, "EEE d MMM yyyy")}
							</li>
						))}
					</ul>
				)}
			</div>
		</div>
	);
}

function FieldError({ text }: { text?: string }) {
	if (!text) return null;
	return (
		<p role="alert" className="text-sm text-destructive">
			{text}
		</p>
	);
}
