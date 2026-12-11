import { createConnectTransport } from "@connectrpc/connect-web";

// Same origin: Vite proxies /piggybank.v1.* to the API in dev, Go serves the SPA in prod.
export const transport = createConnectTransport({
	baseUrl: window.location.origin,
});
