import { useInfiniteQuery } from "@connectrpc/connect-query";
import { PlusIcon, RepeatIcon } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";
import { Amount } from "@/components/amount";
import { EnvelopeSelect } from "@/components/envelope-select";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
	NativeSelect,
	NativeSelectOption,
} from "@/components/ui/native-select";
import { ExpenseService } from "@/gen/piggybank/v1/expense_pb";
import { useAccounts, useDebounced } from "@/hooks/use-finance";
import { formatDateOnlyDisplay } from "@/lib/dates";
import { errorMessage } from "@/lib/errors";
import { envelopeIndex } from "@/lib/expense-lines";
import { dotClass } from "@/lib/palette";
import { cn } from "@/lib/utils";

const PAGE_SIZE = 30;

export function ExpensesPage() {
	const accountsQuery = useAccounts(true);
	const accounts = accountsQuery.data?.accounts ?? [];
	const index = envelopeIndex(accounts);
	const [from, setFrom] = useState("");
	const [to, setTo] = useState("");
	const [accountId, setAccountId] = useState("");
	const [envelopeId, setEnvelopeId] = useState("");
	const [text, setText] = useState("");
	const dText = useDebounced(text.trim(), 300);

	const query = useInfiniteQuery(
		ExpenseService.method.listExpenses,
		{
			fromOn: from,
			toOn: to,
			accountId,
			envelopeId,
			text: dText,
			pageSize: PAGE_SIZE,
			pageToken: "",
		},
		{
			pageParamKey: "pageToken",
			getNextPageParam: (last) => last.nextPageToken || undefined,
		},
	);
	const expenses = query.data?.pages.flatMap((p) => p.expenses) ?? [];
	const account = accounts.find((a) => a.id === accountId);
	const envelopeGroups = (account ? [account] : accounts).map((a) => ({
		id: a.id,
		label: account ? undefined : a.name,
		envelopes: a.envelopes,
	}));

	return (
		<section className="space-y-4">
			<div className="flex items-center justify-between gap-2">
				<h1 className="text-2xl font-semibold">Expenses</h1>
				<Button asChild size="lg">
					<Link to="/expenses/new">
						<PlusIcon /> New expense
					</Link>
				</Button>
			</div>
			<search className="grid gap-3 sm:grid-cols-2">
				<div className="space-y-1.5">
					<Label htmlFor="filter-from">From</Label>
					<Input
						id="filter-from"
						type="date"
						value={from}
						onChange={(e) => setFrom(e.target.value)}
					/>
				</div>
				<div className="space-y-1.5">
					<Label htmlFor="filter-to">To</Label>
					<Input
						id="filter-to"
						type="date"
						value={to}
						onChange={(e) => setTo(e.target.value)}
					/>
				</div>
				<div className="space-y-1.5">
					<Label htmlFor="filter-account">Account</Label>
					<NativeSelect
						className="w-full"
						id="filter-account"
						value={accountId}
						onChange={(e) => {
							setAccountId(e.target.value);
							setEnvelopeId("");
						}}
					>
						<NativeSelectOption value="">All accounts</NativeSelectOption>
						{accounts.map((a) => (
							<NativeSelectOption key={a.id} value={a.id}>
								{a.name}
							</NativeSelectOption>
						))}
					</NativeSelect>
				</div>
				<div className="space-y-1.5">
					<Label htmlFor="filter-envelope">Envelope</Label>
					<EnvelopeSelect
						id="filter-envelope"
						value={envelopeId}
						onChange={setEnvelopeId}
						groups={envelopeGroups}
						placeholder="All envelopes"
					/>
				</div>
				<div className="space-y-1.5 sm:col-span-2">
					<Label htmlFor="filter-text">Search</Label>
					<Input
						id="filter-text"
						type="search"
						placeholder="Description or note"
						value={text}
						onChange={(e) => setText(e.target.value)}
					/>
				</div>
			</search>
			{query.error ? (
				<p role="alert" className="text-sm text-destructive">
					{errorMessage(query.error, "Could not load expenses.")}
				</p>
			) : null}
			{!query.isPending && !query.error && expenses.length === 0 ? (
				<p className="text-muted-foreground">No expenses found.</p>
			) : null}
			<ul className="space-y-2">
				{expenses.map((x) => (
					<li key={x.id}>
						<Card
							size="sm"
							className="hover:bg-muted/40"
							data-testid="expense-row"
						>
							<CardContent>
								<Link
									to={`/expenses/${x.id}`}
									className="block space-y-2 outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
								>
									<div className="flex items-start justify-between gap-3">
										<div className="min-w-0">
											<div className="truncate font-medium">
												{x.description}
											</div>
											<div className="text-xs text-muted-foreground">
												{formatDateOnlyDisplay(x.occurredOn)}
											</div>
										</div>
										<div className="shrink-0 text-right text-sm font-medium">
											{x.subtotals.map((s) => (
												<div key={s.currencyCode}>
													<Amount
														amount={s.amountMinor}
														currencyCode={s.currencyCode}
													/>
												</div>
											))}
										</div>
									</div>
									<div className="flex flex-wrap gap-1.5">
										{x.lines.map((l) => {
											const info = index.get(l.envelopeId);
											return (
												<Badge
													key={l.envelopeId}
													variant="outline"
													className="gap-1.5"
												>
													<span
														aria-hidden
														className={cn(
															"size-2 rounded-full",
															dotClass(info?.envelope.color ?? "slate"),
														)}
													/>
													{info?.envelope.name ?? "Envelope"}
												</Badge>
											);
										})}
									</div>
								</Link>
								{x.recurringExpenseId ? (
									<Badge asChild variant="secondary" className="mt-2">
										<Link
											to={`/recurring/${x.recurringExpenseId}`}
											aria-label="Recurring rule of this expense"
										>
											<RepeatIcon /> Recurring
										</Link>
									</Badge>
								) : null}
							</CardContent>
						</Card>
					</li>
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
		</section>
	);
}
