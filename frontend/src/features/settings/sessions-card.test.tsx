import { createRouterTransport } from "@connectrpc/connect";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { SessionsCard } from "@/features/settings/sessions-card";
import { AuthService, type Session } from "@/gen/piggybank/v1/auth_pb";
import { fakeSession } from "@/test/fixtures";
import { renderWithProviders } from "@/test/render";

describe("SessionsCard", () => {
	it("marks the current session and revokes another one after confirm", async () => {
		let sessions: Session[] = [
			fakeSession({ id: "cur", ip: "1.1.1.1", current: true }),
			fakeSession({ id: "other", ip: "2.2.2.2", userAgent: "Chrome" }),
		];
		const revoked: string[] = [];
		const transport = createRouterTransport(({ service }) => {
			service(AuthService, {
				listMySessions: () => ({ sessions }),
				revokeMySession: (req) => {
					revoked.push(req.sessionId);
					sessions = sessions.filter((s) => s.id !== req.sessionId);
					return {};
				},
			});
		});
		renderWithProviders(<SessionsCard />, { transport });

		expect(await screen.findByText("Current")).toBeInTheDocument();
		// No revoke button for the current session.
		expect(
			screen.queryByRole("button", { name: /from 1\.1\.1\.1/ }),
		).not.toBeInTheDocument();

		await userEvent.click(
			screen.getByRole("button", { name: /from 2\.2\.2\.2/ }),
		);
		const dialog = await screen.findByRole("alertdialog");
		expect(revoked).toEqual([]);
		await userEvent.click(
			within(dialog).getByRole("button", { name: "Revoke" }),
		);

		await waitFor(() => expect(revoked).toEqual(["other"]));
		await waitFor(() =>
			expect(screen.queryByText("Chrome")).not.toBeInTheDocument(),
		);
		expect(screen.getByText("Current")).toBeInTheDocument();
	});

	it("does not revoke when the dialog is cancelled", async () => {
		const revoke = vi.fn(() => ({}));
		const transport = createRouterTransport(({ service }) => {
			service(AuthService, {
				listMySessions: () => ({
					sessions: [fakeSession({ id: "x", ip: "3.3.3.3" })],
				}),
				revokeMySession: revoke,
			});
		});
		renderWithProviders(<SessionsCard />, { transport });
		await userEvent.click(
			await screen.findByRole("button", { name: /from 3\.3\.3\.3/ }),
		);
		await userEvent.click(
			await screen.findByRole("button", { name: "Cancel" }),
		);
		expect(revoke).not.toHaveBeenCalled();
	});
});
