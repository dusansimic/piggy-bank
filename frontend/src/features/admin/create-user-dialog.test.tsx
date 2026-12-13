import { createRouterTransport } from "@connectrpc/connect";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { CreateUserDialog } from "@/features/admin/create-user-dialog";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";
import { renderWithProviders } from "@/test/render";

function setup() {
	const transport = createRouterTransport(({ service }) => {
		service(AuthService, {
			listAuthProviders: () => ({
				providers: [{ name: "authentik", displayName: "Authentik" }],
			}),
		});
	});
	renderWithProviders(<CreateUserDialog open onOpenChange={() => {}} />, {
		transport,
	});
}

describe("CreateUserDialog", () => {
	it("requires at least one login method", async () => {
		setup();
		await userEvent.type(screen.getByLabelText("Username"), "bob");
		await userEvent.click(screen.getByRole("checkbox", { name: "Password" }));
		await userEvent.click(screen.getByRole("button", { name: "Create user" }));
		expect(
			await screen.findByText("Select at least one login method."),
		).toBeInTheDocument();
	});

	it("rejects a short password", async () => {
		setup();
		await userEvent.type(screen.getByLabelText("Username"), "bob");
		await userEvent.type(
			screen.getByLabelText("Password", { selector: "input" }),
			"short",
		);
		await userEvent.click(screen.getByRole("button", { name: "Create user" }));
		expect(
			await screen.findByText(/at least 10 characters/),
		).toBeInTheDocument();
	});

	it("requires an email for an invite", async () => {
		setup();
		await userEvent.type(screen.getByLabelText("Username"), "bob");
		await userEvent.click(screen.getByRole("checkbox", { name: "Password" }));
		await userEvent.click(
			screen.getByRole("checkbox", { name: "OAuth invite" }),
		);
		await userEvent.click(screen.getByRole("button", { name: "Create user" }));
		expect(
			await screen.findByText("Enter an email address."),
		).toBeInTheDocument();
		expect(screen.getByText("Select a provider.")).toBeInTheDocument();
	});

	it("fills the password with Generate", async () => {
		setup();
		await userEvent.click(screen.getByRole("button", { name: "Generate" }));
		const input = screen.getByLabelText("Password", {
			selector: "input",
		}) as HTMLInputElement;
		expect(input.value).toHaveLength(20);
		expect(input.value).toMatch(/^[A-Za-z0-9_-]{20}$/);
	});
});
