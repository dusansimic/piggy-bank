import { PlusIcon } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";
import { Amount } from "@/components/amount";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { CreateAccountDialog } from "@/features/accounts/create-account-dialog";
import { useAccounts } from "@/hooks/use-finance";
import { KIND_LABELS } from "@/lib/accounts";
import { errorMessage } from "@/lib/errors";

export function AccountsPage() {
	const [showArchived, setShowArchived] = useState(false);
	const [creating, setCreating] = useState(false);
	const { data, isPending, error } = useAccounts(showArchived);
	const accounts = data?.accounts ?? [];

	return (
		<section className="space-y-4">
			<div className="flex items-center justify-between gap-2">
				<h1 className="text-2xl font-semibold">Accounts</h1>
				<Button size="lg" onClick={() => setCreating(true)}>
					<PlusIcon /> New account
				</Button>
			</div>
			<div className="flex items-center gap-2">
				<Checkbox
					id="show-archived"
					checked={showArchived}
					onCheckedChange={(v) => setShowArchived(v === true)}
				/>
				<Label htmlFor="show-archived">Show archived</Label>
			</div>
			{isPending ? <Skeleton className="h-20 w-full" /> : null}
			{error ? (
				<p role="alert" className="text-sm text-destructive">
					{errorMessage(error, "Could not load accounts.")}
				</p>
			) : null}
			{!isPending && !error && accounts.length === 0 ? (
				<p className="text-muted-foreground">
					No accounts yet. Create one to start.
				</p>
			) : null}
			<ul className="space-y-2">
				{accounts.map((a) => (
					<li key={a.id}>
						<Card size="sm" className="hover:bg-muted/40">
							<CardContent>
								<Link
									to={`/accounts/${a.id}`}
									className="flex items-center justify-between gap-3 outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
								>
									<div className="min-w-0">
										<div className="truncate font-medium">{a.name}</div>
										<div className="mt-1 flex flex-wrap items-center gap-1.5">
											<Badge variant="secondary">{KIND_LABELS[a.kind]}</Badge>
											<Badge variant="outline">{a.currencyCode}</Badge>
											{a.archived ? (
												<Badge variant="outline">Archived</Badge>
											) : null}
										</div>
									</div>
									{a.balance ? (
										<Amount
											amount={a.balance.amountMinor}
											currencyCode={a.balance.currencyCode}
											className="shrink-0 text-lg font-semibold"
										/>
									) : null}
								</Link>
							</CardContent>
						</Card>
					</li>
				))}
			</ul>
			<CreateAccountDialog open={creating} onOpenChange={setCreating} />
		</section>
	);
}
