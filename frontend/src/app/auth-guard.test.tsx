import { Code, ConnectError, createRouterTransport } from "@connectrpc/connect";
import { screen, waitFor } from "@testing-library/react";
import { routes } from "@/app/routes";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";
import { UserRole } from "@/gen/piggybank/v1/common_pb";
import { fakeSession, fakeUser } from "@/test/fixtures";
import { renderApp } from "@/test/render";

describe("auth guard", () => {
	it("redirects to /login with the return path when unauthenticated", async () => {
		const transport = createRouterTransport(({ service }) => {
			service(AuthService, {
				getMe: () => {
					throw new ConnectError("no session", Code.Unauthenticated);
				},
				listAuthProviders: () => ({ providers: [] }),
			});
		});
		const { router } = renderApp(routes, {
			transport,
			route: "/settings?tab=x",
		});
		expect(
			await screen.findByRole("button", { name: "Log in" }),
		).toBeInTheDocument();
		expect(router.state.location.pathname).toBe("/login");
		expect(router.state.location.search).toBe(
			`?return=${encodeURIComponent("/settings?tab=x")}`,
		);
	});

	it("redirects when another call fails with unauthenticated", async () => {
		let expired = false;
		const transport = createRouterTransport(({ service }) => {
			service(AuthService, {
				getMe: () => {
					if (expired)
						throw new ConnectError("no session", Code.Unauthenticated);
					return { user: fakeUser() };
				},
				listAuthProviders: () => ({ providers: [] }),
				listMyIdentities: () => {
					expired = true;
					throw new ConnectError("no session", Code.Unauthenticated);
				},
				listMySessions: () => ({ sessions: [fakeSession({ current: true })] }),
			});
		});
		const { router } = renderApp(routes, { transport, route: "/settings" });
		await waitFor(() => expect(router.state.location.pathname).toBe("/login"));
		expect(router.state.location.search).toBe(
			`?return=${encodeURIComponent("/settings")}`,
		);
	});

	it("shows the dashboard and nav for a logged in user", async () => {
		const transport = createRouterTransport(({ service }) => {
			service(AuthService, { getMe: () => ({ user: fakeUser() }) });
		});
		renderApp(routes, { transport, route: "/" });
		expect(
			await screen.findByRole("heading", { name: "Dashboard" }),
		).toBeInTheDocument();
		expect(
			screen.getAllByRole("link", { name: "Settings" }).length,
		).toBeGreaterThan(0);
		expect(
			screen.queryByRole("link", { name: "Admin" }),
		).not.toBeInTheDocument();
	});

	it("shows Admin only for admins and keeps others out of /admin", async () => {
		const admin = createRouterTransport(({ service }) => {
			service(AuthService, {
				getMe: () => ({ user: fakeUser({ role: UserRole.ADMIN }) }),
			});
		});
		const a = renderApp(routes, { transport: admin, route: "/" });
		expect(
			(await screen.findAllByRole("link", { name: "Admin" })).length,
		).toBeGreaterThan(0);
		a.unmount();

		const user = createRouterTransport(({ service }) => {
			service(AuthService, { getMe: () => ({ user: fakeUser() }) });
		});
		const { router } = renderApp(routes, { transport: user, route: "/admin" });
		await screen.findByRole("heading", { name: "Dashboard" });
		expect(router.state.location.pathname).toBe("/");
	});
});
