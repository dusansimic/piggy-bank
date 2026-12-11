import { createConnectQueryKey, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";
import { UserRole } from "@/gen/piggybank/v1/common_pb";

/** Key prefix that matches every cached GetMe query. */
export const getMeKey = () =>
	createConnectQueryKey({
		schema: AuthService.method.getMe,
		cardinality: undefined,
	});

/** Current user. Only use inside the auth guard (user is then always set). */
export function useMe() {
	const { data } = useQuery(AuthService.method.getMe, {});
	// biome-ignore lint/style/noNonNullAssertion: guard renders children only when GetMe succeeded
	return data!.user!;
}

export function useIsAdmin() {
	return useMe().role === UserRole.ADMIN;
}

/** Drop the cached GetMe so the next read hits the server. */
export function useResetMe() {
	const qc = useQueryClient();
	return () => qc.removeQueries({ queryKey: getMeKey() });
}
