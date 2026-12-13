import { createRouterTransport } from "@connectrpc/connect";
import { screen } from "@testing-library/react";
import { IdentityProvidersCard } from "@/features/admin/identity-providers-card";
import {
	AdminService,
	IdentityProviderKind,
	IdentityProviderSource,
} from "@/gen/piggybank/v1/admin_pb";
import { renderWithProviders } from "@/test/render";

describe("IdentityProvidersCard", () => {
	it("shows env rows without actions and the error badge", async () => {
		const transport = createRouterTransport(({ service }) => {
			service(AdminService, {
				listIdentityProviders: () => ({
					publicUrl: "https://bank.example.com",
					providers: [
						{
							name: "google",
							displayName: "Google",
							kind: IdentityProviderKind.GOOGLE,
							source: IdentityProviderSource.ENV,
							enabled: true,
						},
						{
							name: "authentik",
							displayName: "Authentik",
							kind: IdentityProviderKind.OIDC,
							source: IdentityProviderSource.DATABASE,
							enabled: true,
							loadError: "discovery failed",
						},
					],
				}),
			});
		});
		renderWithProviders(<IdentityProvidersCard />, { transport });
		expect(await screen.findByText("Set in .env")).toBeInTheDocument();
		expect(screen.queryByRole("button", { name: "Edit google" })).toBeNull();
		expect(screen.queryByRole("button", { name: "Delete google" })).toBeNull();
		expect(screen.getByText("Error")).toBeInTheDocument();
		expect(screen.getByText("discovery failed")).toBeInTheDocument();
		expect(
			screen.getByRole("button", { name: "Edit authentik" }),
		).toBeInTheDocument();
	});

	it("disables Add provider when management is off", async () => {
		const transport = createRouterTransport(({ service }) => {
			service(AdminService, {
				listIdentityProviders: () => ({
					managementDisabledReason: "SECRET_KEY is not set.",
				}),
			});
		});
		renderWithProviders(<IdentityProvidersCard />, { transport });
		expect(
			await screen.findByText("SECRET_KEY is not set."),
		).toBeInTheDocument();
		expect(screen.getByRole("button", { name: "Add provider" })).toBeDisabled();
	});
});
