import { useMutation } from "@connectrpc/connect-query";
import { useState } from "react";
import { useNavigate } from "react-router";
import { toast } from "sonner";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { FormError } from "@/components/form-error";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
	NativeSelect,
	NativeSelectOption,
} from "@/components/ui/native-select";
import { type Account, AccountService } from "@/gen/piggybank/v1/account_pb";
import type { AccountKind } from "@/gen/piggybank/v1/common_pb";
import { useCurrencies, useInvalidateFinance } from "@/hooks/use-finance";
import { KIND_CHOICES, KIND_LABELS } from "@/lib/accounts";
import { errorMessage } from "@/lib/errors";
import { parseFieldError } from "@/lib/field-errors";

export function AccountSettingsTab({ account }: { account: Account }) {
	const navigate = useNavigate();
	const { currencies } = useCurrencies();
	const invalidate = useInvalidateFinance();
	const update = useMutation(AccountService.method.updateAccount);
	const archive = useMutation(AccountService.method.archiveAccount);
	const remove = useMutation(AccountService.method.deleteAccount);
	const [name, setName] = useState(account.name);
	const [kind, setKind] = useState<AccountKind>(account.kind);
	const [currency, setCurrency] = useState(account.currencyCode);
	const [errors, setErrors] = useState<Record<string, string>>({});
	const [formError, setFormError] = useState<string | null>(null);

	async function save(e: React.FormEvent) {
		e.preventDefault();
		setErrors({});
		setFormError(null);
		if (name.trim() === "") return setErrors({ name: "Enter a name." });
		try {
			await update.mutateAsync({
				accountId: account.id,
				name: name.trim(),
				kind,
				currencyCode: currency,
				sortOrder: account.sortOrder,
			});
		} catch (err) {
			const message = errorMessage(err, "Could not save the account.");
			const parsed = parseFieldError(message);
			if (parsed) setErrors({ [parsed.field]: parsed.text });
			else setFormError(message);
			// Currency change is refused after entries. Show the reason here.
			if (!parsed && message.includes("currency")) {
				setErrors({ currency_code: message });
				setFormError(null);
			}
			return;
		}
		await invalidate();
		toast.success("Account saved");
	}

	async function leave(
		fn: () => Promise<unknown>,
		ok: string,
		fallback: string,
	) {
		setFormError(null);
		try {
			await fn();
		} catch (err) {
			setFormError(errorMessage(err, fallback));
			return;
		}
		await invalidate();
		toast.success(ok);
		await navigate("/accounts");
	}

	const fieldError = (key: string) =>
		errors[key] ? (
			<p role="alert" className="text-sm text-destructive">
				{errors[key]}
			</p>
		) : null;

	return (
		<div className="space-y-6">
			<form onSubmit={(e) => void save(e)} className="space-y-4" noValidate>
				<div className="space-y-1.5">
					<Label htmlFor="settings-name">Name</Label>
					<Input
						id="settings-name"
						value={name}
						onChange={(e) => setName(e.target.value)}
						aria-invalid={errors.name ? true : undefined}
					/>
					{fieldError("name")}
				</div>
				<div className="space-y-1.5">
					<Label htmlFor="settings-kind">Kind</Label>
					<NativeSelect
						className="w-full"
						id="settings-kind"
						value={String(kind)}
						onChange={(e) => setKind(Number(e.target.value) as AccountKind)}
					>
						{KIND_CHOICES.map((k) => (
							<NativeSelectOption key={k} value={String(k)}>
								{KIND_LABELS[k]}
							</NativeSelectOption>
						))}
					</NativeSelect>
				</div>
				<div className="space-y-1.5">
					<Label htmlFor="settings-currency">Currency</Label>
					<NativeSelect
						className="w-full"
						id="settings-currency"
						value={currency}
						onChange={(e) => setCurrency(e.target.value)}
						aria-invalid={errors.currency_code ? true : undefined}
					>
						{currencies.map((c) => (
							<NativeSelectOption key={c.code} value={c.code}>
								{c.code} - {c.name}
							</NativeSelectOption>
						))}
					</NativeSelect>
					<p className="text-sm text-muted-foreground">
						The currency cannot change after the account has entries.
					</p>
					{fieldError("currency_code")}
				</div>
				<FormError message={formError} />
				<Button type="submit" size="lg" disabled={update.isPending}>
					Save
				</Button>
			</form>
			<div className="space-y-2 border-t pt-4">
				<h3 className="font-medium">Archive or delete</h3>
				<p className="text-sm text-muted-foreground">
					Archive hides the account. Every envelope must have a zero balance.
					Delete works only when the account has no entries.
				</p>
				<div className="flex flex-wrap gap-2">
					<ConfirmDialog
						trigger={<Button variant="outline">Archive account</Button>}
						title={`Archive ${account.name}?`}
						description="All envelopes must have a zero balance."
						confirmLabel="Archive"
						onConfirm={() =>
							void leave(
								() => archive.mutateAsync({ accountId: account.id }),
								"Account archived",
								"Could not archive the account.",
							)
						}
					/>
					<ConfirmDialog
						trigger={<Button variant="destructive">Delete account</Button>}
						title={`Delete ${account.name}?`}
						description="This cannot be undone."
						confirmLabel="Delete"
						onConfirm={() =>
							void leave(
								() => remove.mutateAsync({ accountId: account.id }),
								"Account deleted",
								"Could not delete the account.",
							)
						}
					/>
				</div>
			</div>
		</div>
	);
}
