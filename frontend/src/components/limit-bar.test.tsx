import { render, screen } from "@testing-library/react";
import { LimitBar, limitStatus } from "@/components/limit-bar";

function bar(spent: bigint, limit: bigint) {
	return render(
		<LimitBar
			spent={spent}
			limit={limit}
			currencyCode="EUR"
			minorUnits={2}
			periodLabel="This week"
			locale="en-US"
		/>,
	);
}

describe("limitStatus", () => {
	it("uses the 80 and 100 percent thresholds", () => {
		expect(limitStatus(7999n, 10000n)).toBe("ok");
		expect(limitStatus(8000n, 10000n)).toBe("warning");
		expect(limitStatus(10000n, 10000n)).toBe("warning");
		expect(limitStatus(10001n, 10000n)).toBe("over");
		expect(limitStatus(0n, 0n)).toBe("ok");
		expect(limitStatus(1n, 0n)).toBe("over");
	});
});

describe("LimitBar", () => {
	it("is green under 80 percent", () => {
		bar(5000n, 10000n);
		expect(screen.getByTestId("limit-fill")).toHaveClass("bg-green-500");
		expect(screen.getByTestId("limit-fill")).toHaveStyle({ width: "50%" });
	});
	it("is amber from 80 to 100 percent", () => {
		bar(9000n, 10000n);
		expect(screen.getByTestId("limit-fill")).toHaveClass("bg-amber-500");
	});
	it("is red over 100 percent and caps the width", () => {
		bar(15000n, 10000n);
		expect(screen.getByTestId("limit-fill")).toHaveClass("bg-red-500");
		expect(screen.getByTestId("limit-fill")).toHaveStyle({ width: "100%" });
	});
	it("shows the spent / limit label and period", () => {
		bar(2500n, 10000n);
		expect(screen.getByText("€25.00 / €100.00")).toBeInTheDocument();
		expect(screen.getByText("This week")).toBeInTheDocument();
	});
});
