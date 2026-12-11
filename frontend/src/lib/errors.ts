import { Code, ConnectError } from "@connectrpc/connect";

export function connectCode(err: unknown): Code | undefined {
	return err == null ? undefined : ConnectError.from(err).code;
}

export function isUnauthenticated(err: unknown): boolean {
	return connectCode(err) === Code.Unauthenticated;
}

/** Message from the server, or the fallback when there is none. */
export function errorMessage(err: unknown, fallback: string): string {
	if (err == null) return fallback;
	return ConnectError.from(err).rawMessage || fallback;
}
