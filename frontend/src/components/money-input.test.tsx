import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { MoneyInput } from "@/components/money-input";

function Harness({
	minorUnits = 2,
	initial = null,
	onValue,
}: {
	minorUnits?: number;
	initial?: bigint | null;
	onValue: (v: bigint | null) => void;
}) {
	const [value, setValue] = useState<bigint | null>(initial);
	return (
		<MoneyInput
			aria-label="Amount"
			minorUnits={minorUnits}
			currencyCode="EUR"
			value={value}
			onChange={(v) => {
				setValue(v);
				onValue(v);
			}}
		/>
	);
}

describe("MoneyInput", () => {
	it("emits bigint minor units for dot and comma", async () => {
		const onValue = vi.fn();
		render(<Harness onValue={onValue} />);
		const input = screen.getByLabelText("Amount");
		await userEvent.type(input, "12,5");
		expect(onValue).toHaveBeenLastCalledWith(1250n);
		await userEvent.clear(input);
		await userEvent.type(input, "3.07");
		expect(onValue).toHaveBeenLastCalledWith(307n);
	});

	it("handles negatives and 0-decimal currencies", async () => {
		const onValue = vi.fn();
		render(<Harness minorUnits={0} onValue={onValue} />);
		await userEvent.type(screen.getByLabelText("Amount"), "-1500");
		expect(onValue).toHaveBeenLastCalledWith(-1500n);
	});

	it("emits null and marks junk as invalid", async () => {
		const onValue = vi.fn();
		render(<Harness onValue={onValue} />);
		const input = screen.getByLabelText("Amount");
		await userEvent.type(input, "12.345");
		expect(onValue).toHaveBeenLastCalledWith(null);
		expect(input).toHaveAttribute("aria-invalid", "true");
		await userEvent.clear(input);
		expect(input).not.toHaveAttribute("aria-invalid");
	});

	it("shows the initial value and reformats on blur", async () => {
		const onValue = vi.fn();
		render(<Harness initial={1250n} onValue={onValue} />);
		const input = screen.getByLabelText("Amount");
		expect(input).toHaveValue("12.50");
		await userEvent.clear(input);
		await userEvent.type(input, "7,5");
		await userEvent.tab();
		expect(input).toHaveValue("7.50");
		expect(screen.getByText("EUR")).toBeInTheDocument();
	});
});
