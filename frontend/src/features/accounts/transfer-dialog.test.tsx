import { Code, ConnectError, createRouterTransport } from "@connectrpc/connect";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { TransferDialog } from "@/features/accounts/transfer-dialog";
import { AccountService } from "@/gen/piggybank/v1/account_pb";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";
import { CurrencyService } from "@/gen/piggybank/v1/currency_pb";
import {
	type CreateTransferRequest,
	EnvelopeService,
} from "@/gen/piggybank/v1/envelope_pb";
import {
	CURRENCIES,
	fakeAccount,
	fakeEnvelope,
	fakeUser,
} from "@/test/fixtures";
import { renderWithProviders, WithMe } from "@/test/render";

function setup(fail = false) {
	const sent: CreateTransferRequest[] = [];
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
						envelopes: [
							fakeEnvelope({ id: "e1", name: "Food" }),
							fakeEnvelope({ id: "e2", name: "Fun" }),
						],
					}),
				],
			}),
		});
		service(EnvelopeService, {
			createTransfer: (req) => {
				sent.push(req);
				if (fail) {
					throw new ConnectError(
						"to_envelope_id: envelope is archived",
						Code.InvalidArgument,
					);
				}
				return {};
			},
		});
	});
	renderWithProviders(
		<WithMe>
			<TransferDialog open onOpenChange={() => {}} accountId="a1" />
		</WithMe>,
		{ transport },
	);
	return sent;
}

async function fill() {
	const from = await screen.findByLabelText("From");
	await waitFor(() => expect(from.querySelectorAll("option").length).toBe(3));
	await userEvent.selectOptions(from, "e1");
	await userEvent.selectOptions(screen.getByLabelText("To"), "e2");
	await userEvent.type(screen.getByLabelText("Amount"), "12,5");
	await userEvent.click(screen.getByRole("button", { name: "Transfer" }));
}

describe("TransferDialog", () => {
	it("parses a comma amount into minor units", async () => {
		const sent = setup();
		await fill();
		await waitFor(() => expect(sent).toHaveLength(1));
		expect(sent[0]).toMatchObject({
			fromEnvelopeId: "e1",
			toEnvelopeId: "e2",
			amountMinor: 1250n,
		});
	});

	it("maps a field path error to the field", async () => {
		setup(true);
		await fill();
		expect(await screen.findByText("envelope is archived")).toBeInTheDocument();
	});

	it("refuses the same envelope twice without calling the server", async () => {
		const sent = setup();
		const from = await screen.findByLabelText("From");
		await waitFor(() => expect(from.querySelectorAll("option").length).toBe(3));
		await userEvent.selectOptions(from, "e1");
		await userEvent.selectOptions(screen.getByLabelText("To"), "e1");
		await userEvent.type(screen.getByLabelText("Amount"), "1");
		await userEvent.click(screen.getByRole("button", { name: "Transfer" }));
		expect(
			await screen.findByText("Pick a different envelope."),
		).toBeInTheDocument();
		expect(sent).toHaveLength(0);
	});
});
