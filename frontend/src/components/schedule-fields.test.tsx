import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import {
	previewDates,
	ScheduleFields,
	type ScheduleValue,
} from "@/components/schedule-fields";
import { renderWithProviders } from "@/test/render";

function Harness({ initial }: { initial: ScheduleValue }) {
	const [value, setValue] = useState(initial);
	return (
		<ScheduleFields
			value={value}
			onChange={setValue}
			previewFrom="2026-12-11"
		/>
	);
}

const preview = () => screen.getByTestId("schedule-preview");
const dates = () =>
	within(preview())
		.queryAllByRole("listitem")
		.map((li) => li.getAttribute("data-date"));

describe("ScheduleFields", () => {
	it("previews the next 5 dates of a monthly rule with month-end clamping", () => {
		renderWithProviders(
			<Harness
				initial={{
					freq: "monthly",
					interval: "1",
					startOn: "2026-08-31",
					endOn: "",
				}}
			/>,
		);
		expect(dates()).toEqual([
			"2026-12-31",
			"2027-01-31",
			"2027-02-28",
			"2027-03-31",
			"2027-04-30",
		]);
	});

	it("updates the preview when the frequency and interval change", async () => {
		renderWithProviders(
			<Harness
				initial={{
					freq: "monthly",
					interval: "1",
					startOn: "2026-12-12",
					endOn: "",
				}}
			/>,
		);
		await userEvent.selectOptions(screen.getByLabelText("Repeats"), "weekly");
		const every = screen.getByLabelText("Every");
		await userEvent.clear(every);
		await userEvent.type(every, "2");
		expect(dates()).toEqual([
			"2026-12-12",
			"2026-12-26",
			"2027-01-09",
			"2027-01-23",
			"2027-02-06",
		]);
		expect(screen.getByText("weeks")).toBeInTheDocument();
	});

	it("stops at the end date and shows an empty state", () => {
		renderWithProviders(
			<Harness
				initial={{
					freq: "daily",
					interval: "1",
					startOn: "2026-12-10",
					endOn: "2026-12-12",
				}}
			/>,
		);
		expect(dates()).toEqual(["2026-12-11", "2026-12-12"]);
	});

	it("shows no dates for an invalid schedule", () => {
		renderWithProviders(
			<Harness
				initial={{
					freq: "daily",
					interval: "",
					startOn: "2026-12-10",
					endOn: "",
				}}
			/>,
		);
		expect(dates()).toEqual([]);
		expect(
			screen.getByText("No upcoming dates for this schedule."),
		).toBeInTheDocument();
	});
});

describe("previewDates", () => {
	it("returns dates from the given day", () => {
		expect(
			previewDates(
				{ freq: "yearly", interval: "1", startOn: "2020-02-29", endOn: "" },
				"2026-12-11",
				2,
			),
		).toEqual(["2027-02-28", "2028-02-29"]);
	});
});
