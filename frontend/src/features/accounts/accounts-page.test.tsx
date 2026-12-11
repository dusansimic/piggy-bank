import { createRouterTransport } from "@connectrpc/connect";
import { screen, waitFor, within } from "@testing-library/react";
import { AccountsPage } from "@/features/accounts/accounts-page";
import { AccountService } from "@/gen/piggybank/v1/account_pb";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";
import { CurrencyService } from "@/gen/piggybank/v1/currency_pb";
import { CURRENCIES, fakeAccount, fakeUser } from "@/test/fixtures";
import { renderWithProviders } from "@/test/render";

describe("AccountsPage", () => {
	it("lists accounts and colors a negative balance red", async () => {
		const transport = createRouterTransport(({ service }) => {
			service(AuthService, { getMe: () => ({ user: fakeUser() }) });
			service(CurrencyService, {
				listCurrencies: () => ({ currencies: CURRENCIES }),
			});
			service(AccountService, {
				listAccounts: () => ({
					accounts: [
						fakeAccount({
							id: "a1",
							name: "Wallet",
							balance: { amountMinor: 150_000n, currencyCode: "RSD" },
						}),
						fakeAccount({
							id: "a2",
							name: "Card",
							currencyCode: "EUR",
							balance: { amountMinor: -2_550n, currencyCode: "EUR" },
						}),
					],
				}),
			});
		});
		renderWithProviders(<AccountsPage />, { transport });
		const wallet = (await screen.findByText("Wallet")).closest(
			"a",
		) as HTMLElement;
		const card = screen.getByText("Card").closest("a") as HTMLElement;
		await waitFor(() =>
			expect(within(card).getByText(/25\.50/)).toBeInTheDocument(),
		);
		expect(within(card).getByText(/25\.50/)).toHaveClass("text-red-500");
		expect(within(wallet).getByText(/1,500\.00/)).not.toHaveClass(
			"text-red-500",
		);
		expect(wallet).toHaveAttribute("href", "/accounts/a1");
	});
});
