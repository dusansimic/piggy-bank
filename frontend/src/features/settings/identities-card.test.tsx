import { Code, ConnectError, createRouterTransport } from "@connectrpc/connect";
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IdentitiesCard } from "@/features/settings/identities-card";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";
import { renderWithProviders } from "@/test/render";

describe("IdentitiesCard", () => {
	it("links an unlinked provider with a full-page link", async () => {
		const transport = createRouterTransport(({ service }) => {
			service(AuthService, {
				listMyIdentities: () => ({
					identities: [
						{ provider: "google", displayName: "Google", linked: false },
					],
				}),
			});
		});
		renderWithProviders(<IdentitiesCard />, { transport });
		const link = await screen.findByRole("link", { name: "Connect Google" });
		expect(link).toHaveAttribute(
			"href",
			"/auth/google?intent=link&return=%2Fsettings",
		);
	});

	it("shows an error when unlinking the last login method", async () => {
		const transport = createRouterTransport(({ service }) => {
			service(AuthService, {
				listMyIdentities: () => ({
					identities: [
						{
							id: "i1",
							provider: "google",
							displayName: "Google",
							linked: true,
							email: "a@b.c",
						},
					],
				}),
				unlinkIdentity: () => {
					throw new ConnectError("last", Code.FailedPrecondition);
				},
			});
		});
		renderWithProviders(<IdentitiesCard />, { transport });
		await userEvent.click(
			await screen.findByRole("button", { name: "Unlink Google" }),
		);
		const dialog = await screen.findByRole("alertdialog");
		await userEvent.click(
			within(dialog).getByRole("button", { name: "Unlink" }),
		);
		expect(await screen.findByRole("alert")).toHaveTextContent(
			"last login method",
		);
	});
});
