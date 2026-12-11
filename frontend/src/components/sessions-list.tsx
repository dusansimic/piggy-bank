import { timestampDate } from "@bufbuild/protobuf/wkt";
import { formatDistanceToNow } from "date-fns";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import type { Session } from "@/gen/piggybank/v1/auth_pb";

type SessionsListProps = {
	sessions: Session[];
	onRevoke: (sessionId: string) => void;
	/** Show the owner name (admin view). */
	showUser?: boolean;
	/** Hide Revoke for the current session (default: true). */
	protectCurrent?: boolean;
};

function ago(session: Session): string {
	return session.lastSeenAt
		? formatDistanceToNow(timestampDate(session.lastSeenAt), {
				addSuffix: true,
			})
		: "never";
}

export function SessionsList({
	sessions,
	onRevoke,
	showUser = false,
	protectCurrent = true,
}: SessionsListProps) {
	if (sessions.length === 0) {
		return <p className="text-sm text-muted-foreground">No sessions.</p>;
	}
	return (
		<ul className="divide-y rounded-lg border">
			{sessions.map((s) => (
				<li
					key={s.id}
					className="flex flex-col gap-2 p-3 sm:flex-row sm:items-center sm:justify-between"
				>
					<div className="min-w-0 space-y-1">
						<div className="flex flex-wrap items-center gap-2">
							{showUser ? (
								<span className="font-medium">{s.username}</span>
							) : null}
							{s.current ? <Badge>Current</Badge> : null}
							<span className="text-sm text-muted-foreground">
								{s.ip || "unknown IP"}
							</span>
						</div>
						<p className="truncate text-sm" title={s.userAgent}>
							{s.userAgent || "Unknown device"}
						</p>
						<p className="text-xs text-muted-foreground">
							Last active {ago(s)}
						</p>
					</div>
					{protectCurrent && s.current ? null : (
						<ConfirmDialog
							trigger={
								<Button
									variant="destructive"
									size="sm"
									aria-label={`Revoke session ${showUser ? `of ${s.username} ` : ""}from ${s.ip || "unknown IP"}`}
								>
									Revoke
								</Button>
							}
							title="Revoke this session?"
							description={
								showUser
									? `${s.username} will be logged out on the next request.`
									: "The device using this session will be logged out."
							}
							confirmLabel="Revoke"
							onConfirm={() => onRevoke(s.id)}
						/>
					)}
				</li>
			))}
		</ul>
	);
}
