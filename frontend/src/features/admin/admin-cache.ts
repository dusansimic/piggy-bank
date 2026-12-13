import type { DescMethodUnary } from "@bufbuild/protobuf";
import { createConnectQueryKey } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { AdminService } from "@/gen/piggybank/v1/admin_pb";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";

/** Refresh every list that an admin change can affect. */
export function useInvalidateAdmin() {
	const queryClient = useQueryClient();
	return async () => {
		const invalidate = (schema: DescMethodUnary) =>
			queryClient.invalidateQueries({
				queryKey: createConnectQueryKey({ schema, cardinality: undefined }),
			});
		await Promise.all([
			invalidate(AdminService.method.listUsers),
			invalidate(AdminService.method.listIdentityProviders),
			invalidate(AuthService.method.listAuthProviders),
			invalidate(AuthService.method.listMyIdentities),
		]);
	};
}
