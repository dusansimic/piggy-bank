import type { Transport } from "@connectrpc/connect";
import { TransportProvider } from "@connectrpc/connect-query";
import {
	MutationCache,
	QueryCache,
	QueryClient,
	QueryClientProvider,
} from "@tanstack/react-query";
import { type ReactNode, useState } from "react";
import { transport as defaultTransport } from "@/app/transport";
import { Toaster } from "@/components/ui/sonner";
import { getMeKey } from "@/hooks/use-me";
import { isUnauthenticated } from "@/lib/errors";

/**
 * Any "unauthenticated" error (except from GetMe itself) refetches GetMe. The
 * auth guard then gets "unauthenticated" and redirects to /login?return=...
 */
export function createQueryClient() {
	const client: QueryClient = new QueryClient({
		defaultOptions: { queries: { retry: false } },
		queryCache: new QueryCache({
			onError: (error, query) => {
				const key = query.queryKey[1] as { methodName?: string } | undefined;
				if (key?.methodName !== "GetMe" && isUnauthenticated(error)) {
					void client.invalidateQueries({ queryKey: getMeKey() });
				}
			},
		}),
		mutationCache: new MutationCache({
			onError: (error) => {
				if (isUnauthenticated(error)) {
					void client.invalidateQueries({ queryKey: getMeKey() });
				}
			},
		}),
	});
	return client;
}

export function Providers({
	children,
	transport = defaultTransport,
}: {
	children: ReactNode;
	transport?: Transport;
}) {
	const [queryClient] = useState(createQueryClient);
	return (
		<TransportProvider transport={transport}>
			<QueryClientProvider client={queryClient}>
				{children}
				<Toaster />
			</QueryClientProvider>
		</TransportProvider>
	);
}
