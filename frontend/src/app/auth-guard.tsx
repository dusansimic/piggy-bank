import { useQuery } from "@connectrpc/connect-query";
import { Navigate, Outlet, useLocation } from "react-router";
import { Button } from "@/components/ui/button";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";
import { useIsAdmin } from "@/hooks/use-me";
import { isUnauthenticated } from "@/lib/errors";

/** Renders child routes only for a logged-in user (GetMe succeeded). */
export function AuthGuard() {
	const location = useLocation();
	const { data, error, isPending, refetch } = useQuery(
		AuthService.method.getMe,
		{},
	);

	if (isUnauthenticated(error)) {
		const back = encodeURIComponent(location.pathname + location.search);
		return <Navigate to={`/login?return=${back}`} replace />;
	}
	if (isPending) {
		return (
			<div className="flex min-h-svh items-center justify-center text-muted-foreground">
				Loading...
			</div>
		);
	}
	if (error || !data?.user) {
		return (
			<div className="flex min-h-svh flex-col items-center justify-center gap-3 p-4 text-center">
				<p>Could not load your account.</p>
				<Button onClick={() => void refetch()}>Try again</Button>
			</div>
		);
	}
	return <Outlet />;
}

/** Child routes only for admins. Others go to the dashboard. */
export function AdminGuard() {
	const isAdmin = useIsAdmin();
	return isAdmin ? <Outlet /> : <Navigate to="/" replace />;
}
