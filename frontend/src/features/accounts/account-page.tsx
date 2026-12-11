import { useQuery } from "@connectrpc/connect-query";
import {
	ArrowLeftRightIcon,
	BanknoteIcon,
	SlidersHorizontalIcon,
} from "lucide-react";
import { useState } from "react";
import { Link, useParams, useSearchParams } from "react-router";
import { Amount } from "@/components/amount";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { AccountSettingsTab } from "@/features/accounts/account-settings-tab";
import { ActivityTab } from "@/features/accounts/activity-tab";
import { AdjustDialog } from "@/features/accounts/adjust-dialog";
import { DepositDialog } from "@/features/accounts/deposit-dialog";
import { EnvelopesTab } from "@/features/accounts/envelopes-tab";
import { PresetsTab } from "@/features/accounts/presets-tab";
import { TransferDialog } from "@/features/accounts/transfer-dialog";
import { AccountService } from "@/gen/piggybank/v1/account_pb";
import { KIND_LABELS } from "@/lib/accounts";
import { errorMessage } from "@/lib/errors";

const TABS = ["envelopes", "activity", "presets", "settings"] as const;
type Tab = (typeof TABS)[number];
type Action = "deposit" | "transfer" | "adjust";

export function AccountPage() {
	const { accountId = "" } = useParams();
	const [params, setParams] = useSearchParams();
	const [action, setAction] = useState<Action | null>(null);
	const { data, isPending, error } = useQuery(
		AccountService.method.getAccount,
		{ accountId },
	);
	const account = data?.account;
	const tabParam = params.get("tab");
	const tab: Tab = TABS.find((t) => t === tabParam) ?? "envelopes";

	if (isPending) return <Skeleton className="h-40 w-full" />;
	if (error || !account) {
		return (
			<section className="space-y-2">
				<p role="alert" className="text-destructive">
					{errorMessage(error, "Account not found.")}
				</p>
				<Link to="/accounts" className="underline">
					Back to accounts
				</Link>
			</section>
		);
	}

	return (
		<section className="space-y-4">
			<div className="space-y-1">
				<Link
					to="/accounts"
					className="text-sm text-muted-foreground underline"
				>
					Accounts
				</Link>
				<div className="flex items-start justify-between gap-3">
					<div className="min-w-0">
						<h1 className="truncate text-2xl font-semibold">{account.name}</h1>
						<div className="mt-1 flex flex-wrap gap-1.5">
							<Badge variant="secondary">{KIND_LABELS[account.kind]}</Badge>
							<Badge variant="outline">{account.currencyCode}</Badge>
							{account.archived ? (
								<Badge variant="outline">Archived</Badge>
							) : null}
						</div>
					</div>
					{account.balance ? (
						<Amount
							amount={account.balance.amountMinor}
							currencyCode={account.balance.currencyCode}
							className="shrink-0 text-2xl font-semibold"
						/>
					) : null}
				</div>
			</div>
			<div className="flex flex-wrap gap-2">
				<Button onClick={() => setAction("deposit")}>
					<BanknoteIcon /> Deposit
				</Button>
				<Button variant="outline" onClick={() => setAction("transfer")}>
					<ArrowLeftRightIcon /> Transfer
				</Button>
				<Button variant="outline" onClick={() => setAction("adjust")}>
					<SlidersHorizontalIcon /> Adjust
				</Button>
			</div>
			<Tabs
				value={tab}
				onValueChange={(v) => setParams({ tab: v }, { replace: true })}
			>
				<TabsList className="w-full sm:w-fit">
					<TabsTrigger value="envelopes">Envelopes</TabsTrigger>
					<TabsTrigger value="activity">Activity</TabsTrigger>
					<TabsTrigger value="presets">Presets</TabsTrigger>
					<TabsTrigger value="settings">Settings</TabsTrigger>
				</TabsList>
				<TabsContent value="envelopes">
					<EnvelopesTab account={account} />
				</TabsContent>
				<TabsContent value="activity">
					<ActivityTab account={account} />
				</TabsContent>
				<TabsContent value="presets">
					<PresetsTab account={account} />
				</TabsContent>
				<TabsContent value="settings">
					<AccountSettingsTab key={account.id} account={account} />
				</TabsContent>
			</Tabs>
			{action === "deposit" ? (
				<DepositDialog
					open
					onOpenChange={() => setAction(null)}
					accountId={account.id}
				/>
			) : null}
			{action === "transfer" ? (
				<TransferDialog
					open
					onOpenChange={() => setAction(null)}
					accountId={account.id}
				/>
			) : null}
			{action === "adjust" ? (
				<AdjustDialog
					open
					onOpenChange={() => setAction(null)}
					accountId={account.id}
				/>
			) : null}
		</section>
	);
}
