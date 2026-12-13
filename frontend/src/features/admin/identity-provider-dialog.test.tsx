import { create } from "@bufbuild/protobuf";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IdentityProviderDialog } from "@/features/admin/identity-provider-dialog";
import {
	IdentityProviderKind,
	IdentityProviderSchema,
} from "@/gen/piggybank/v1/admin_pb";
import { renderWithProviders } from "@/test/render";

describe("IdentityProviderDialog", () => {
	it("shows the callback URL for the typed name", async () => {
		renderWithProviders(
			<IdentityProviderDialog
				open
				onOpenChange={() => {}}
				publicUrl="https://bank.example.com"
			/>,
		);
		await userEvent.type(screen.getByLabelText("Name"), "authentik");
		expect(screen.getByLabelText("Callback URL")).toHaveValue(
			"https://bank.example.com/auth/authentik/callback",
		);
	});

	it("hides the OIDC fields for Google", async () => {
		renderWithProviders(
			<IdentityProviderDialog
				open
				onOpenChange={() => {}}
				publicUrl="https://bank.example.com"
			/>,
		);
		expect(screen.getByLabelText("Issuer URL")).toBeInTheDocument();
		await userEvent.selectOptions(screen.getByLabelText("Type"), "Google");
		expect(screen.queryByLabelText("Issuer URL")).not.toBeInTheDocument();
		expect(screen.queryByLabelText("Scopes")).not.toBeInTheDocument();
		expect(
			screen.queryByLabelText("Trust email addresses"),
		).not.toBeInTheDocument();
	});

	it("keeps kind and name locked and shows Unchanged for the secret on edit", () => {
		renderWithProviders(
			<IdentityProviderDialog
				open
				onOpenChange={() => {}}
				publicUrl="https://bank.example.com"
				provider={create(IdentityProviderSchema, {
					name: "authentik",
					kind: IdentityProviderKind.OIDC,
					displayName: "Authentik",
					issuer: "https://auth.example.com",
					clientId: "abc",
					scopes: ["openid"],
					enabled: true,
				})}
			/>,
		);
		expect(screen.getByLabelText("Client secret")).toHaveAttribute(
			"placeholder",
			"Unchanged",
		);
		expect(screen.getByLabelText("Name")).toBeDisabled();
		expect(screen.getByLabelText("Type")).toBeDisabled();
	});
});
