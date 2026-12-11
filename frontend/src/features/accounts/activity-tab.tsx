import {
	useInfiniteQuery,
	useMutation,
	useQuery,
} from "@connectrpc/connect-query";
import { useState } from "react";
import { Link } from "react-router";
import { toast } from "sonner";
import { ActivityRow } from "@/components/activity-row";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { Button } from "@/components/ui/button";
import { DepositDialog } from "@/features/accounts/deposit-dialog";
import {
	type Account,
	AccountService,
	type ActivityEntry,
} from "@/gen/piggybank/v1/account_pb";
import { EntryKind } from "@/gen/piggybank/v1/common_pb";
import { DepositService } from "@/gen/piggybank/v1/deposit_pb";
import { EnvelopeService } from "@/gen/piggybank/v1/envelope_pb";
import { useInvalidateFinance } from "@/hooks/use-finance";
import { errorMessage } from "@/lib/errors";

/** Loads one deposit and shows the edit dialog. */
function EditDeposit({
	depositId,
	onClose,
}: {
	depositId: string;
	onClose: () => void;
}) {
	const { data } = useQuery(DepositService.method.getDeposit, { depositId });
	if (!data?.deposit) return null;
	return (
		<DepositDialog
			open
			onOpenChange={(o) => {
				if (!o) onClose();
			}}
			deposit={data.deposit}
		/>
	);
}

export function ActivityTab({ account }: { account: Account }) {
	const query = useInfiniteQuery(
		AccountService.method.listActivity,
		{ accountId: account.id, pageSize: 30, pageToken: "" },
		{
			pageParamKey: "pageToken",
			getNextPageParam: (last) => last.nextPageToken || undefined,
		},
	);
	const invalidate = useInvalidateFinance();
	const delTransfer = useMutation(EnvelopeService.method.deleteTransfer);
	const delAdjustment = useMutation(EnvelopeService.method.deleteAdjustment);
	const [editing, setEditing] = useState<string | null>(null);
	const names = new Map(account.envelopes.map((e) => [e.id, e.name]));
	const entries = query.data?.pages.flatMap((p) => p.entries) ?? [];

	async function run(fn: () => Promise<unknown>, ok: string) {
		try {
			await fn();
		} catch (err) {
			toast.error(errorMessage(err, "Could not delete."));
			return;
		}
		await invalidate();
		toast.success(ok);
	}

	function actions(entry: ActivityEntry) {
		switch (entry.kind) {
			case EntryKind.DEPOSIT:
				return (
					<Button
						variant="ghost"
						size="xs"
						onClick={() => setEditing(entry.depositId)}
					>
						Edit
					</Button>
				);
			case EntryKind.EXPENSE:
				return (
					<Button asChild variant="ghost" size="xs">
						<Link to={`/expenses/${entry.expenseId}`}>Open</Link>
					</Button>
				);
			case EntryKind.TRANSFER:
				return (
					<ConfirmDialog
						trigger={
							<Button variant="ghost" size="xs">
								Delete
							</Button>
						}
						title="Delete this transfer?"
						description="Both entries are removed."
						confirmLabel="Delete"
						onConfirm={() =>
							void run(
								() => delTransfer.mutateAsync({ transferId: entry.transferId }),
								"Transfer deleted",
							)
						}
					/>
				);
			case EntryKind.ADJUSTMENT:
				return (
					<ConfirmDialog
						trigger={
							<Button variant="ghost" size="xs">
								Delete
							</Button>
						}
						title="Delete this adjustment?"
						description="The balance changes back."
						confirmLabel="Delete"
						onConfirm={() =>
							void run(
								() => delAdjustment.mutateAsync({ adjustmentId: entry.id }),
								"Adjustment deleted",
							)
						}
					/>
				);
			default:
				return null;
		}
	}

	return (
		<div className="space-y-3">
			{query.isPending ? (
				<p className="text-muted-foreground">Loading...</p>
			) : null}
			{query.error ? (
				<p role="alert" className="text-sm text-destructive">
					{errorMessage(query.error, "Could not load activity.")}
				</p>
			) : null}
			{!query.isPending && entries.length === 0 ? (
				<p className="text-muted-foreground">No activity yet.</p>
			) : null}
			<ul>
				{entries.map((e) => (
					<ActivityRow
						key={e.id}
						entry={e}
						context={names.get(e.envelopeId)}
						actions={actions(e)}
					/>
				))}
			</ul>
			{query.hasNextPage ? (
				<Button
					variant="outline"
					disabled={query.isFetchingNextPage}
					onClick={() => void query.fetchNextPage()}
				>
					Load more
				</Button>
			) : null}
			{editing ? (
				<EditDeposit depositId={editing} onClose={() => setEditing(null)} />
			) : null}
		</div>
	);
}
