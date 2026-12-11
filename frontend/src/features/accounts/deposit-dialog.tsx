import { useMutation } from "@connectrpc/connect-query";
import { useState } from "react";
import { toast } from "sonner";
import { AccountSelect } from "@/components/account-select";
import { AllocationEditor } from "@/components/allocation-editor";
import { AppDialog } from "@/components/app-dialog";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { FormError } from "@/components/form-error";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useAccountScope } from "@/features/accounts/use-account-scope";
import { type Deposit, DepositService } from "@/gen/piggybank/v1/deposit_pb";
import { useCurrencies, useInvalidateFinance } from "@/hooks/use-finance";
import { useMe } from "@/hooks/use-me";
import {
	type AllocationRow,
	isBlankRow,
	itemsToRows,
	newRow,
	rowsToItems,
	rowToItem,
} from "@/lib/allocation";
import { todayIn } from "@/lib/dates";
import { errorMessage } from "@/lib/errors";
import { mapRowError, parseFieldError } from "@/lib/field-errors";

type DepositDialogProps = {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	/** Fixed account. Without it the dialog shows an account picker. */
	accountId?: string;
	/** Edit this deposit instead of creating one. */
	deposit?: Deposit;
};

export function DepositDialog({
	open,
	onOpenChange,
	accountId,
	deposit,
}: DepositDialogProps) {
	return (
		<AppDialog
			open={open}
			onOpenChange={onOpenChange}
			title={deposit ? "Edit deposit" : "New deposit"}
			description="Split the money between envelopes."
		>
			<DepositForm
				accountId={accountId ?? deposit?.accountId}
				deposit={deposit}
				onDone={() => onOpenChange(false)}
			/>
		</AppDialog>
	);
}

function DepositForm({
	accountId: fixedAccountId,
	deposit,
	onDone,
}: {
	accountId?: string;
	deposit?: Deposit;
	onDone: () => void;
}) {
	const me = useMe();
	const scope = useAccountScope(fixedAccountId);
	const { minorUnits } = useCurrencies();
	const invalidate = useInvalidateFinance();
	const create = useMutation(DepositService.method.createDeposit);
	const update = useMutation(DepositService.method.updateDeposit);
	const remove = useMutation(DepositService.method.deleteDeposit);

	const [date, setDate] = useState(deposit?.occurredOn ?? todayIn(me.timezone));
	const [total, setTotal] = useState<bigint | null>(
		deposit?.amount?.amountMinor ?? null,
	);
	const [note, setNote] = useState(deposit?.note ?? "");
	const [rows, setRows] = useState<AllocationRow[]>(() =>
		deposit ? itemsToRows(deposit.items) : [newRow()],
	);
	const [rowErrors, setRowErrors] = useState<Record<number, string>>({});
	const [totalError, setTotalError] = useState<string>();
	const [formError, setFormError] = useState<string | null>(null);
	const pending = create.isPending || update.isPending;

	const account = scope.account;
	const currency = account?.currencyCode ?? "";

	function changeAccount(id: string) {
		if (id === scope.accountId) return;
		scope.setAccountId(id);
		setRows([newRow()]);
		setRowErrors({});
	}

	async function submit(e: React.FormEvent) {
		e.preventDefault();
		setRowErrors({});
		setTotalError(undefined);
		setFormError(null);
		if (!account) return setFormError("Select an account.");
		if (total === null || total <= 0n) {
			return setTotalError("Enter an amount above zero.");
		}
		const filled = rows.filter((r) => !isBlankRow(r));
		const bad = filled.findIndex((r) => rowToItem(r) === null);
		if (bad >= 0) {
			const at = rows.indexOf(filled[bad] as AllocationRow);
			setRowErrors({ [at]: "Pick an envelope and enter a valid value." });
			return;
		}
		const { items, rowIndexes } = rowsToItems(filled);
		const allIndexes = rowIndexes.map((i) =>
			rows.indexOf(filled[i] as AllocationRow),
		);
		if (items.length === 0) return setFormError("Add at least one envelope.");
		try {
			if (deposit) {
				await update.mutateAsync({
					depositId: deposit.id,
					occurredOn: date,
					amountMinor: total,
					note,
					items,
				});
			} else {
				await create.mutateAsync({
					accountId: account.id,
					occurredOn: date,
					amountMinor: total,
					note,
					items,
				});
			}
		} catch (err) {
			const message = errorMessage(err, "Could not save the deposit.");
			const parsed = parseFieldError(message);
			if (parsed?.field === "amount_minor") setTotalError(parsed.text);
			else {
				const mapped = mapRowError(message, "items", allIndexes);
				setRowErrors(mapped.rows);
				setFormError(mapped.form);
			}
			return;
		}
		await invalidate();
		toast.success(deposit ? "Deposit updated" : "Deposit saved");
		onDone();
	}

	async function onDelete() {
		if (!deposit) return;
		try {
			await remove.mutateAsync({ depositId: deposit.id });
		} catch (err) {
			setFormError(errorMessage(err, "Could not delete the deposit."));
			return;
		}
		onDone();
		await invalidate();
		toast.success("Deposit deleted");
	}

	return (
		<form onSubmit={(e) => void submit(e)} className="space-y-4" noValidate>
			{!fixedAccountId ? (
				<div className="space-y-1.5">
					<Label htmlFor="deposit-account">Account</Label>
					<AccountSelect
						id="deposit-account"
						accounts={scope.accounts}
						value={scope.accountId}
						onChange={changeAccount}
					/>
				</div>
			) : null}
			<div className="space-y-1.5">
				<Label htmlFor="deposit-date">Date</Label>
				<Input
					id="deposit-date"
					type="date"
					value={date}
					onChange={(e) => setDate(e.target.value)}
				/>
			</div>
			{account ? (
				<AllocationEditor
					key={account.id}
					accountId={account.id}
					envelopes={scope.envelopes}
					currencyCode={currency}
					minorUnits={minorUnits(currency)}
					total={total}
					onTotalChange={setTotal}
					rows={rows}
					onRowsChange={setRows}
					rowErrors={rowErrors}
					totalError={totalError}
					preloadDefault={!deposit}
				/>
			) : null}
			<div className="space-y-1.5">
				<Label htmlFor="deposit-note">Note</Label>
				<Input
					id="deposit-note"
					value={note}
					onChange={(e) => setNote(e.target.value)}
				/>
			</div>
			<FormError message={formError} />
			<div className="flex flex-wrap justify-between gap-2">
				{deposit ? (
					<ConfirmDialog
						trigger={
							<Button type="button" variant="destructive">
								Delete
							</Button>
						}
						title="Delete this deposit?"
						description="The money leaves the envelopes again."
						confirmLabel="Delete"
						onConfirm={() => void onDelete()}
					/>
				) : (
					<span />
				)}
				<Button type="submit" size="lg" disabled={pending || !account}>
					{deposit ? "Save deposit" : "Add deposit"}
				</Button>
			</div>
		</form>
	);
}
