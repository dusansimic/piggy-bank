import { createRouterTransport, type Transport } from "@connectrpc/connect";
import { TransportProvider, useQuery } from "@connectrpc/connect-query";
import { QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import type { ReactNode } from "react";
import { createMemoryRouter, type RouteObject } from "react-router";
import { RouterProvider } from "react-router/dom";
import { createQueryClient } from "@/app/providers";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";

type Options = {
	/** Defaults to a transport with no services (every call fails). */
	transport?: Transport;
	/** Initial URL, for example "/login?error=not_linked". */
	route?: string;
};

function renderRoutes(
	routes: RouteObject[],
	{ transport, route = "/" }: Options,
) {
	const router = createMemoryRouter(routes, { initialEntries: [route] });
	const queryClient = createQueryClient();
	const t = transport ?? createRouterTransport(() => {});
	const result = render(
		<TransportProvider transport={t}>
			<QueryClientProvider client={queryClient}>
				<RouterProvider router={router} />
			</QueryClientProvider>
		</TransportProvider>,
	);
	return { ...result, router, queryClient };
}

/** Render one element at any path of a memory router. */
export function renderWithProviders(ui: ReactNode, options: Options = {}) {
	return renderRoutes([{ path: "*", element: ui }], options);
}

/** Render a full route tree (for guard and redirect tests). */
export function renderApp(routes: RouteObject[], options: Options = {}) {
	return renderRoutes(routes, options);
}

/**
 * Renders children after GetMe loaded. Components that call `useMe()` need
 * this in tests (the app gets it from the auth guard).
 */
export function WithMe({ children }: { children: ReactNode }) {
	const { data } = useQuery(AuthService.method.getMe, {});
	return data ? children : null;
}
