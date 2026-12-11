import { Code, ConnectError, createRouterTransport } from "@connectrpc/connect";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { LoginPage } from "@/features/auth/login-page";
import { AuthService, type User } from "@/gen/piggybank/v1/auth_pb";
import { fakeUser } from "@/test/fixtures";
import { renderApp, renderWithProviders } from "@/test/render";

function transportWith(opts: {
	providers?: { name: string; displayName: string }[];
	login?: () => { user: User };
}) {
	return createRouterTransport(({ service }) => {
		service(AuthService, {
			listAuthProviders: () => ({ providers: opts.providers ?? [] }),
			login: () => (opts.login ? opts.login() : { user: fakeUser() }),
		});
	});
}

async function fillAndSubmit() {
	await userEvent.type(screen.getByLabelText("Username"), "alice");
	await userEvent.type(screen.getByLabelText("Password"), "secret");
	await userEvent.click(screen.getByRole("button", { name: "Log in" }));
}

describe("LoginPage", () => {
	it("shows one button per enabled provider", async () => {
		renderWithProviders(<LoginPage />, {
			transport: transportWith({
				providers: [{ name: "google", displayName: "Google" }],
			}),
			route: "/login?return=/settings",
		});
		const link = await screen.findByRole("link", {
			name: "Continue with Google",
		});
		expect(link).toHaveAttribute(
			"href",
			"/auth/google?intent=login&return=%2Fsettings",
		);
	});

	it("shows no provider buttons when none is enabled", async () => {
		renderWithProviders(<LoginPage />, { transport: transportWith({}) });
		await screen.findByRole("button", { name: "Log in" });
		await waitFor(() =>
			expect(screen.queryByText(/Continue with/)).not.toBeInTheDocument(),
		);
	});

	it("shows an error for wrong credentials", async () => {
		renderWithProviders(<LoginPage />, {
			transport: transportWith({
				login: () => {
					throw new ConnectError("invalid", Code.Unauthenticated);
				},
			}),
		});
		await fillAndSubmit();
		expect(await screen.findByRole("alert")).toHaveTextContent(
			"Wrong username or password.",
		);
	});

	it("shows a rate limit message", async () => {
		renderWithProviders(<LoginPage />, {
			transport: transportWith({
				login: () => {
					throw new ConnectError("slow down", Code.ResourceExhausted);
				},
			}),
		});
		await fillAndSubmit();
		expect(await screen.findByRole("alert")).toHaveTextContent(
			"Too many login attempts",
		);
	});

	it("validates empty fields", async () => {
		renderWithProviders(<LoginPage />, { transport: transportWith({}) });
		await userEvent.click(screen.getByRole("button", { name: "Log in" }));
		expect(await screen.findByText("Enter your username")).toBeInTheDocument();
		expect(screen.getByText("Enter your password")).toBeInTheDocument();
	});

	it.each([
		["not_linked", /not linked/i],
		["identity_in_use", /already linked to another user/i],
		["already_linked", /already linked to your user/i],
		["invalid_state", /expired/i],
		["oauth_failed", /failed/i],
		["oauth_denied", /cancelled/i],
		["provider_unavailable", /not reachable/i],
		["login_required", /log in first/i],
		["something_else", /something went wrong/i],
	])("shows a message for ?error=%s", async (code, text) => {
		renderWithProviders(<LoginPage />, {
			transport: transportWith({}),
			route: `/login?error=${code}`,
		});
		expect(await screen.findByText(text)).toBeInTheDocument();
	});

	it("goes to the return path after login and ignores external targets", async () => {
		const routes = [
			{ path: "/login", element: <LoginPage /> },
			{ path: "/settings", element: <p>settings page</p> },
			{ path: "*", element: <p>home page</p> },
		];
		const ok = renderApp(routes, {
			transport: transportWith({}),
			route: "/login?return=/settings",
		});
		await fillAndSubmit();
		expect(await screen.findByText("settings page")).toBeInTheDocument();
		ok.unmount();

		renderApp(routes, {
			transport: transportWith({}),
			route: "/login?return=//evil.com",
		});
		await fillAndSubmit();
		expect(await screen.findByText("home page")).toBeInTheDocument();
	});
});
