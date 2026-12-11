import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useState } from "react";
import { Link, Navigate, useNavigate, useParams } from "react-router";
import { toast } from "sonner";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { ExpenseLinesEditor } from "@/components/expense-lines-editor";
import { FormError } from "@/components/form-error";
import {
	type ScheduleErrors,
	ScheduleFields,
	type ScheduleValue,
} from "@/components/schedule-fields";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import {
	type RecurringExpense,
	RecurringExpenseService,
} from "@/gen/piggybank/v1/recurring_expense_pb";
import { useAccounts, useInvalidateFinance } from "@/hooks/use-finance";
import { useMe } from "@/hooks/use-me";
import { addDaysToDateOnly, formatDateOnlyDisplay, todayIn } from "@/lib/dates";
import { errorMessage } from "@/lib/errors";
import {
	completeLines,
	type ExpenseLineRow,
	newLineRow,
} from "@/lib/expense-lines";
import { mapRowError, parseFieldError } from "@/lib/field-errors";
import { freqFromEnum, freqToEnum } from "@/lib/recurrence";

/** Route /recurring/new and /recurring/:id. */
export function RecurringEditorPage() {
	const { recurringId } = useParams();
	const [deleted, setDeleted] = useState(false);
	const query = useQuery(
		RecurringExpenseService.method.getRecurringExpense,
		{ recurringExpenseId: recurringId ?? "" },
		{ enabled: recurringId !== undefined && !deleted },
	);
	if (deleted) return <Navigate to="/recurring" replace />;
	if (recurringId === undefined) return <RuleForm />;
	if (query.isPending) return <Skeleton className="h-40 w-full" />;
	const rule = query.data?.recurringExpense;
	if (query.error || !rule) {
		return (
			<section className="space-y-2">
				<p role="alert" className="text-destructive">
					{errorMessage(query.error, "Recurring rule not found.")}
				</p>
				<Link to="/recurring" className="underline">
					Back to recurring rules
				</Link>
			</section>
		);
	}
	return (
		<RuleForm
			key={`${rule.id}-${rule.updatedAt?.seconds ?? 0}`}
			rule={rule}
			onDeleted={() => setDeleted(true)}
		/>
	);
}

function scheduleOf(
	rule: RecurringExpense | undefined,
	today: string,
): ScheduleValue {
	if (!rule)
		return { freq: "monthly", interval: "1", startOn: today, endOn: "" };
	return {
		freq: freqFromEnum(rule.freq) ?? "monthly",
		interval: String(rule.interval),
		startOn: rule.startOn,
		endOn: rule.endOn,
	};
}

const SCHEDULE_FIELDS = {
	freq: "freq",
	interval: "interval",
	start_on: "startOn",
	end_on: "endOn",
} as const;

function RuleForm({
	rule,
	onDeleted,
}: {
	rule?: RecurringExpense;
	onDeleted?: () => void;
}) {
	const me = useMe();
	const navigate = useNavigate();
	const invalidate = useInvalidateFinance();
	const accountsQuery = useAccounts();
	const create = useMutation(
		RecurringExpenseService.method.createRecurringExpense,
	);
	const update = useMutation(
		RecurringExpenseService.method.updateRecurringExpense,
	);
	const remove = useMutation(
		RecurringExpenseService.method.deleteRecurringExpense,
	);
	const today = todayIn(me.timezone);

	const [description, setDescription] = useState(rule?.description ?? "");
	const [note, setNote] = useState(rule?.note ?? "");
	const [schedule, setSchedule] = useState(() => scheduleOf(rule, today));
	const [rows, setRows] = useState<ExpenseLineRow[]>(() =>
		rule
			? rule.lines.map((l) =>
					newLineRow({
						envelopeId: l.envelopeId,
						amount: l.amount?.amountMinor ?? null,
					}),
				)
			: [newLineRow()],
	);
	const [rowErrors, setRowErrors] = useState<Record<number, string>>({});
	const [descError, setDescError] = useState<string>();
	const [scheduleErrors, setScheduleErrors] = useState<ScheduleErrors>({});
	const [formError, setFormError] = useState<string | null>(null);

	const accounts = accountsQuery.data?.accounts ?? [];

	// Preview: the same dates the server returns for upcoming occurrences. When
	// only the end date changed, the server keeps the saved position.
	const original = scheduleOf(rule, today);
	const samePosition =
		rule !== undefined &&
		schedule.freq === original.freq &&
		schedule.interval === original.interval &&
		schedule.startOn === original.startOn;
	// A new rule creates every occurrence up to today at once (catch-up), so its
	// upcoming dates start tomorrow. An edited rule resumes at its next date.
	const previewFrom = !rule
		? addDaysToDateOnly(today, 1)
		: samePosition && rule.nextRunOn > today
			? rule.nextRunOn
			: today;
	const missed = !rule && schedule.startOn !== "" && schedule.startOn < today;

	async function submit(e: React.FormEvent) {
		e.preventDefault();
		setRowErrors({});
		setDescError(undefined);
		setScheduleErrors({});
		setFormError(null);
		if (description.trim() === "") return setDescError("Enter a description.");
		const interval = Number(schedule.interval);
		if (!Number.isInteger(interval) || interval < 1 || interval > 365) {
			return setScheduleErrors({ interval: "Enter a number from 1 to 365." });
		}
		if (schedule.startOn === "") {
			return setScheduleErrors({ startOn: "Pick a start date." });
		}
		if (schedule.endOn !== "" && schedule.endOn < schedule.startOn) {
			return setScheduleErrors({
				endOn: "The end date cannot be before the start date.",
			});
		}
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
		const fields = {
			description: description.trim(),
			note,
			freq: freqToEnum(schedule.freq),
			interval,
			startOn: schedule.startOn,
			endOn: schedule.endOn,
			lines,
		};
		try {
			if (rule) {
				await update.mutateAsync({ recurringExpenseId: rule.id, ...fields });
			} else {
				await create.mutateAsync(fields);
			}
		} catch (err) {
			const message = errorMessage(err, "Could not save the rule.");
			const parsed = parseFieldError(message);
			if (parsed?.field === "description") setDescError(parsed.text);
			else if (parsed && parsed.field in SCHEDULE_FIELDS) {
				const key =
					SCHEDULE_FIELDS[parsed.field as keyof typeof SCHEDULE_FIELDS];
				setScheduleErrors({ [key]: parsed.text });
			} else {
				const mapped = mapRowError(message, "lines", indexes);
				setRowErrors(mapped.rows);
				setFormError(mapped.form);
			}
			return;
		}
		await navigate("/recurring");
		await invalidate();
		toast.success(rule ? "Rule updated" : "Rule created");
	}

	async function onDelete() {
		if (!rule) return;
		try {
			await remove.mutateAsync({ recurringExpenseId: rule.id });
		} catch (err) {
			setFormError(errorMessage(err, "Could not delete the rule."));
			return;
		}
		void invalidate();
		toast.success("Rule deleted");
		onDeleted?.();
	}

	return (
		<section className="space-y-4">
			<h1 className="text-2xl font-semibold">
				{rule ? "Edit recurring expense" : "New recurring expense"}
			</h1>
			{rule ? (
				<div className="flex flex-wrap items-center gap-1.5 text-sm text-muted-foreground">
					<span>
						{rule.nextRunOn
							? `Next: ${formatDateOnlyDisplay(rule.nextRunOn)}`
							: "Finished"}
					</span>
					{rule.paused ? <Badge variant="secondary">Paused</Badge> : null}
					{rule.lastError ? (
						<Badge variant="destructive" title={rule.lastError}>
							Last run failed
						</Badge>
					) : null}
				</div>
			) : null}
			{rule?.lastError ? (
				<p role="alert" className="text-sm text-destructive">
					{rule.lastError}
				</p>
			) : null}
			<form onSubmit={(e) => void submit(e)} className="space-y-4" noValidate>
				<div className="space-y-1.5">
					<Label htmlFor="rule-description">Description</Label>
					<Input
						id="rule-description"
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
					<Label htmlFor="rule-note">Note</Label>
					<Input
						id="rule-note"
						value={note}
						onChange={(e) => setNote(e.target.value)}
					/>
				</div>
				<div className="space-y-1.5">
					<h2 className="text-sm font-medium">Schedule</h2>
					<ScheduleFields
						value={schedule}
						onChange={setSchedule}
						previewFrom={previewFrom}
						errors={scheduleErrors}
					/>
					{missed ? (
						<p className="text-sm text-amber-500" data-testid="missed-hint">
							Missed occurrences since {formatDateOnlyDisplay(schedule.startOn)}{" "}
							will be created.
						</p>
					) : null}
				</div>
				<div className="space-y-1.5">
					<h2 className="text-sm font-medium">Lines</h2>
					<ExpenseLinesEditor
						accounts={accounts}
						rows={rows}
						onRowsChange={setRows}
						occurredOn={rule?.nextRunOn || schedule.startOn}
						rowErrors={rowErrors}
						hideLimitHints
					/>
				</div>
				<FormError message={formError} />
				<div className="flex flex-wrap justify-between gap-2">
					<Button
						type="submit"
						size="lg"
						disabled={create.isPending || update.isPending}
					>
						Save rule
					</Button>
					{rule ? (
						<ConfirmDialog
							trigger={
								<Button type="button" variant="destructive" size="lg">
									Delete
								</Button>
							}
							title="Delete this recurring rule?"
							description="Expenses that the rule already created stay. No new ones are created."
							confirmLabel="Delete"
							onConfirm={() => void onDelete()}
						/>
					) : null}
				</div>
			</form>
		</section>
	);
}
