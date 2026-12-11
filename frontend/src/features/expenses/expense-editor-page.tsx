import {
	createConnectQueryKey,
	useMutation,
	useQuery,
} from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { RepeatIcon } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, Navigate, useNavigate, useParams } from "react-router";
import { toast } from "sonner";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { ExpenseLinesEditor } from "@/components/expense-lines-editor";
import { FormError } from "@/components/form-error";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { type Expense, ExpenseService } from "@/gen/piggybank/v1/expense_pb";
import { useAccounts, useInvalidateFinance } from "@/hooks/use-finance";
import { useMe } from "@/hooks/use-me";
import { formatDateOnlyDisplay, todayIn } from "@/lib/dates";
import { errorMessage } from "@/lib/errors";
import {
	completeLines,
	type ExpenseLineRow,
	envelopeIndex,
	newLineRow,
} from "@/lib/expense-lines";
import { mapRowError, parseFieldError } from "@/lib/field-errors";
import { useUiStore } from "@/stores/ui-store";

/** Route /expenses/new and /expenses/:id. */
export function ExpenseEditorPage() {
	const { expenseId } = useParams();
	const [deleted, setDeleted] = useState(false);
	const query = useQuery(
		ExpenseService.method.getExpense,
		{ expenseId: expenseId ?? "" },
		{ enabled: expenseId !== undefined && !deleted },
	);
	if (deleted) return <DeletedRedirect />;
	if (expenseId === undefined) return <ExpenseForm />;
	if (query.isPending) return <Skeleton className="h-40 w-full" />;
	if (query.error || !query.data?.expense) {
		return (
			<section className="space-y-2">
				<p role="alert" className="text-destructive">
					{errorMessage(query.error, "Expense not found.")}
				</p>
				<Link to="/expenses" className="underline">
					Back to expenses
				</Link>
			</section>
		);
	}
	return (
		<ExpenseForm
			key={expenseId}
			expense={query.data.expense}
			onDeleted={() => setDeleted(true)}
		/>
	);
}

/**
 * Shown after a delete. The editor (and its queries) is gone first, so no
 * refetch asks for the deleted expense.
 */
function DeletedRedirect() {
	const invalidate = useInvalidateFinance();
	const qc = useQueryClient();
	useEffect(() => {
		qc.removeQueries({
			queryKey: createConnectQueryKey({
				schema: ExpenseService.method.getExpense,
				cardinality: undefined,
			}),
		});
		void invalidate();
		toast.success("Expense deleted");
	}, [invalidate, qc]);
	return <Navigate to="/expenses" replace />;
}

function rowsOf(expense?: Expense): ExpenseLineRow[] {
	if (!expense) return [newLineRow()];
	return expense.lines.map((l) =>
		newLineRow({
			envelopeId: l.envelopeId,
			amount: l.amount?.amountMinor ?? null,
		}),
	);
}

function ExpenseForm({
	expense,
	onDeleted,
}: {
	expense?: Expense;
	onDeleted?: () => void;
}) {
	const me = useMe();
	const navigate = useNavigate();
	const invalidate = useInvalidateFinance();
	// Archived accounts too: old lines may use their envelopes.
	const accountsQuery = useAccounts(true);
	const create = useMutation(ExpenseService.method.createExpense);
	const update = useMutation(ExpenseService.method.updateExpense);
	const remove = useMutation(ExpenseService.method.deleteExpense);
	const lastAccountId = useUiStore((s) => s.lastExpenseAccountId);
	const setLastAccountId = useUiStore((s) => s.setLastExpenseAccountId);

	const [date, setDate] = useState(expense?.occurredOn ?? todayIn(me.timezone));
	const [description, setDescription] = useState(expense?.description ?? "");
	const [note, setNote] = useState(expense?.note ?? "");
	const [rows, setRows] = useState<ExpenseLineRow[]>(() => rowsOf(expense));
	const [rowErrors, setRowErrors] = useState<Record<number, string>>({});
	const [descError, setDescError] = useState<string>();
	const [formError, setFormError] = useState<string | null>(null);

	const accounts = accountsQuery.data?.accounts ?? [];
	const index = envelopeIndex(accounts);
	// Editing: archived envelopes of the saved lines stay selectable.
	const keepEnvelopeIds = new Set(expense?.lines.map((l) => l.envelopeId));

	async function submit(e: React.FormEvent) {
		e.preventDefault();
		setRowErrors({});
		setDescError(undefined);
		setFormError(null);
		if (description.trim() === "") return setDescError("Enter a description.");
		const filled = rows.filter((r) => r.envelopeId !== "" || r.amount !== null);
		const bad = filled.findIndex(
			(r) => r.envelopeId === "" || r.amount === null || r.amount <= 0n,
		);
		if (bad >= 0) {
			const at = rows.indexOf(filled[bad] as ExpenseLineRow);
			setRowErrors({
				[at]: "Pick an envelope and enter an amount above zero.",
			});
			return;
		}
		const { lines, rowIndexes } = completeLines(filled);
		if (lines.length === 0) return setFormError("Add at least one line.");
		const indexes = rowIndexes.map((i) =>
			rows.indexOf(filled[i] as ExpenseLineRow),
		);
		try {
			if (expense) {
				await update.mutateAsync({
					expenseId: expense.id,
					occurredOn: date,
					description: description.trim(),
					note,
					lines,
				});
			} else {
				await create.mutateAsync({
					occurredOn: date,
					description: description.trim(),
					note,
					lines,
				});
			}
		} catch (err) {
			const message = errorMessage(err, "Could not save the expense.");
			const parsed = parseFieldError(message);
			if (parsed?.field === "description") setDescError(parsed.text);
			else {
				const mapped = mapRowError(message, "lines", indexes);
				setRowErrors(mapped.rows);
				setFormError(mapped.form);
			}
			return;
		}
		const first = lines[0] && index.get(lines[0].envelopeId);
		if (first) setLastAccountId(first.account.id);
		await navigate("/expenses");
		await invalidate();
		toast.success(expense ? "Expense updated" : "Expense saved");
	}

	async function onDelete() {
		if (!expense) return;
		try {
			await remove.mutateAsync({ expenseId: expense.id });
		} catch (err) {
			setFormError(errorMessage(err, "Could not delete the expense."));
			return;
		}
		onDeleted?.();
	}

	return (
		<section className="space-y-4">
			<h1 className="text-2xl font-semibold">
				{expense ? "Edit expense" : "New expense"}
			</h1>
			{expense?.recurringExpenseId ? (
				<p className="text-sm text-muted-foreground">
					<Badge asChild variant="secondary">
						<Link to={`/recurring/${expense.recurringExpenseId}`}>
							<RepeatIcon /> Recurring
						</Link>
					</Badge>{" "}
					This expense came from a recurring rule
					{expense.occurrenceOn
						? ` (occurrence of ${formatDateOnlyDisplay(expense.occurrenceOn)})`
						: ""}
					.
				</p>
			) : null}
			<form onSubmit={(e) => void submit(e)} className="space-y-4" noValidate>
				<div className="space-y-1.5">
					<Label htmlFor="expense-date">Date</Label>
					<Input
						id="expense-date"
						type="date"
						value={date}
						onChange={(e) => setDate(e.target.value)}
					/>
				</div>
				<div className="space-y-1.5">
					<Label htmlFor="expense-description">Description</Label>
					<Input
						id="expense-description"
						value={description}
						onChange={(e) => setDescription(e.target.value)}
						aria-invalid={descError ? true : undefined}
					/>
					{descError ? (
						<p role="alert" className="text-sm text-destructive">
							{descError}
						</p>
					) : null}
				</div>
				<div className="space-y-1.5">
					<Label htmlFor="expense-note">Note</Label>
					<Input
						id="expense-note"
						value={note}
						onChange={(e) => setNote(e.target.value)}
					/>
				</div>
				<div className="space-y-1.5">
					<h2 className="text-sm font-medium">Lines</h2>
					<ExpenseLinesEditor
						accounts={accounts}
						rows={rows}
						onRowsChange={setRows}
						occurredOn={date}
						expenseId={expense?.id}
						keepEnvelopeIds={keepEnvelopeIds}
						rowErrors={rowErrors}
						preferredAccountId={lastAccountId ?? undefined}
					/>
				</div>
				<FormError message={formError} />
				<div className="flex flex-wrap justify-between gap-2">
					<Button
						type="submit"
						size="lg"
						disabled={create.isPending || update.isPending}
					>
						Save expense
					</Button>
					{expense ? (
						<ConfirmDialog
							trigger={
								<Button type="button" variant="destructive" size="lg">
									Delete
								</Button>
							}
							title="Delete this expense?"
							description="The money returns to the envelopes."
							confirmLabel="Delete"
							onConfirm={() => void onDelete()}
						/>
					) : null}
				</div>
			</form>
		</section>
	);
}
