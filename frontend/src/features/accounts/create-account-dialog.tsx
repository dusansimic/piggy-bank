import type { MessageInitShape } from "@bufbuild/protobuf";
import { useMutation } from "@connectrpc/connect-query";
import { PlusIcon, Trash2Icon } from "lucide-react";
import { useState } from "react";
import { useNavigate } from "react-router";
import { toast } from "sonner";
import { AllocationEditor } from "@/components/allocation-editor";
import { AppDialog } from "@/components/app-dialog";
import { FormError } from "@/components/form-error";
import { MoneyInput } from "@/components/money-input";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
	NativeSelect,
	NativeSelectOption,
} from "@/components/ui/native-select";
import {
	AccountService,
	type OpeningAllocationItemSchema,
} from "@/gen/piggybank/v1/account_pb";
import { AccountKind } from "@/gen/piggybank/v1/common_pb";
import { useCurrencies, useInvalidateFinance } from "@/hooks/use-finance";
import { useMe } from "@/hooks/use-me";
import { KIND_CHOICES, KIND_LABELS } from "@/lib/accounts";
import {
	type AllocationRow,
	isBlankRow,
	newRow,
	rowToItem,
} from "@/lib/allocation";
import { todayIn } from "@/lib/dates";
import { errorMessage } from "@/lib/errors";
import { mapRowError, parseFieldError } from "@/lib/field-errors";

type Props = { open: boolean; onOpenChange: (open: boolean) => void };

export function CreateAccountDialog({ open, onOpenChange }: Props) {
	return (
		<AppDialog
			open={open}
			onOpenChange={onOpenChange}
			title="New account"
			description="An account holds money in one currency. Envelopes split it by purpose."
		>
			<CreateAccountForm onDone={() => onOpenChange(false)} />
		</AppDialog>
	);
}

type EnvName = { key: number; name: string };

function CreateAccountForm({ onDone }: { onDone: () => void }) {
	const me = useMe();
	const navigate = useNavigate();
	const { currencies, minorUnits } = useCurrencies();
	const invalidate = useInvalidateFinance();
	const create = useMutation(AccountService.method.createAccount);

	const [name, setName] = useState("");
	const [kind, setKind] = useState<AccountKind>(AccountKind.CASH);
	const [currency, setCurrency] = useState("RSD");
	const [currencyFilter, setCurrencyFilter] = useState("");
	const [envNames, setEnvNames] = useState<EnvName[]>([{ key: 1, name: "" }]);
	const [nextKey, setNextKey] = useState(2);
	const [opening, setOpening] = useState<bigint | null>(null);
	const [rows, setRows] = useState<AllocationRow[]>([newRow()]);
	const [errors, setErrors] = useState<Record<string, string>>({});
	const [envErrors, setEnvErrors] = useState<Record<number, string>>({});
	const [rowErrors, setRowErrors] = useState<Record<number, string>>({});
	const [formError, setFormError] = useState<string | null>(null);

	const named = envNames.filter((e) => e.name.trim() !== "");
	const editorEnvelopes = named.map((e, i) => ({
		id: String(i),
		name: e.name.trim(),
	}));
	const needsItems = opening !== null && opening > 0n && named.length > 1;

	const filter = currencyFilter.trim().toLowerCase();
	const shown = currencies.filter(
		(c) =>
			filter === "" ||
			c.code.toLowerCase().includes(filter) ||
			c.name.toLowerCase().includes(filter) ||
			c.code === currency,
	);

	async function submit(e: React.FormEvent) {
		e.preventDefault();
		setErrors({});
		setEnvErrors({});
		setRowErrors({});
		setFormError(null);
		const next: Record<string, string> = {};
		if (name.trim() === "") next.name = "Enter a name.";
		if (named.length === 0) next.envelope_names = "Add at least one envelope.";
		const filled = rows.filter((r) => !isBlankRow(r));
		const openingItems: MessageInitShape<typeof OpeningAllocationItemSchema>[] =
			[];
		const rowMap: number[] = [];
		if (needsItems) {
			const bad = filled.findIndex((r) => rowToItem(r) === null);
			if (bad >= 0) {
				setRowErrors({
					[rows.indexOf(filled[bad] as AllocationRow)]:
						"Pick an envelope and enter a valid value.",
				});
				return;
			}
			if (filled.length === 0) {
				next.opening = "Allocate the opening balance to the envelopes.";
			}
			for (const r of filled) {
				const item = rowToItem(r);
				const rule = item?.rule;
				if (rule?.case === "fixedMinor") {
					openingItems.push({
						envelopeIndex: Number(r.envelopeId),
						rule: { case: "fixedMinor", value: rule.value },
					});
				} else if (rule?.case === "ratioWeight") {
					openingItems.push({
						envelopeIndex: Number(r.envelopeId),
						rule: { case: "ratioWeight", value: rule.value },
					});
				} else continue;
				rowMap.push(rows.indexOf(r));
			}
		}
		if (Object.keys(next).length > 0) {
			setErrors(next);
			return;
		}
		try {
			const res = await create.mutateAsync({
				name: name.trim(),
				kind,
				currencyCode: currency,
				envelopeNames: named.map((n) => n.name.trim()),
				openingBalanceMinor: opening ?? 0n,
				openingItems,
				openingOn: opening && opening > 0n ? todayIn(me.timezone) : "",
			});
			await invalidate();
			toast.success("Account created");
			onDone();
			if (res.account) await navigate(`/accounts/${res.account.id}`);
		} catch (err) {
			const message = errorMessage(err, "Could not create the account.");
			const parsed = parseFieldError(message);
			if (parsed?.field === "envelope_names" && parsed.index !== undefined) {
				const target = envNames.indexOf(named[parsed.index] as EnvName);
				setEnvErrors({ [target]: parsed.text });
			} else if (parsed?.field === "opening_items") {
				const mapped = mapRowError(message, "opening_items", rowMap);
				setRowErrors(mapped.rows);
				setFormError(mapped.form);
			} else if (parsed) {
				setErrors({ [parsed.field]: parsed.text });
			} else {
				setFormError(message);
			}
		}
	}

	const fieldError = (key: string) =>
		errors[key] ? (
			<p role="alert" className="text-sm text-destructive">
				{errors[key]}
			</p>
		) : null;

	return (
		<form onSubmit={(e) => void submit(e)} className="space-y-4" noValidate>
			<div className="space-y-1.5">
				<Label htmlFor="account-name">Name</Label>
				<Input
					id="account-name"
					value={name}
					onChange={(e) => setName(e.target.value)}
					aria-invalid={errors.name ? true : undefined}
				/>
				{fieldError("name")}
			</div>
			<div className="space-y-1.5">
				<Label htmlFor="account-kind">Kind</Label>
				<NativeSelect
					className="w-full"
					id="account-kind"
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
				<Label htmlFor="account-currency">Currency</Label>
				<Input
					aria-label="Filter currencies"
					placeholder="Search currency"
					value={currencyFilter}
					onChange={(e) => setCurrencyFilter(e.target.value)}
				/>
				<NativeSelect
					className="w-full"
					id="account-currency"
					value={currency}
					onChange={(e) => setCurrency(e.target.value)}
					aria-invalid={errors.currency_code ? true : undefined}
				>
					{shown.map((c) => (
						<NativeSelectOption key={c.code} value={c.code}>
							{c.code} - {c.name}
						</NativeSelectOption>
					))}
				</NativeSelect>
				{fieldError("currency_code")}
			</div>
			<fieldset className="space-y-2">
				<legend className="text-sm font-medium">Envelopes</legend>
				{envNames.map((env, i) => (
					<div key={env.key} className="space-y-1">
						<div className="flex items-center gap-2">
							<Input
								aria-label={`Envelope name ${i + 1}`}
								placeholder={i === 0 ? "For example Rent" : "Envelope name"}
								value={env.name}
								aria-invalid={envErrors[i] ? true : undefined}
								onChange={(e) =>
									setEnvNames(
										envNames.map((n) =>
											n.key === env.key ? { ...n, name: e.target.value } : n,
										),
									)
								}
							/>
							<Button
								type="button"
								variant="ghost"
								size="icon"
								aria-label={`Remove envelope ${i + 1}`}
								disabled={envNames.length === 1}
								onClick={() =>
									setEnvNames(envNames.filter((n) => n.key !== env.key))
								}
							>
								<Trash2Icon />
							</Button>
						</div>
						{envErrors[i] ? (
							<p role="alert" className="text-sm text-destructive">
								{envErrors[i]}
							</p>
						) : null}
					</div>
				))}
				{fieldError("envelope_names")}
				<Button
					type="button"
					variant="outline"
					size="sm"
					onClick={() => {
						setEnvNames([...envNames, { key: nextKey, name: "" }]);
						setNextKey(nextKey + 1);
					}}
				>
					<PlusIcon /> Add envelope
				</Button>
			</fieldset>
			<div className="space-y-1.5">
				<Label htmlFor="account-opening">Opening balance (optional)</Label>
				<MoneyInput
					id="account-opening"
					value={opening}
					onChange={setOpening}
					minorUnits={minorUnits(currency)}
					currencyCode={currency}
				/>
				{named.length === 1 && opening && opening > 0n ? (
					<p className="text-sm text-muted-foreground">
						The whole balance goes to {named[0]?.name.trim()}.
					</p>
				) : null}
			</div>
			{needsItems ? (
				<AllocationEditor
					hideTotal
					envelopes={editorEnvelopes}
					currencyCode={currency}
					minorUnits={minorUnits(currency)}
					total={opening}
					onTotalChange={setOpening}
					rows={rows}
					onRowsChange={setRows}
					rowErrors={rowErrors}
				/>
			) : null}
			{fieldError("opening")}
			{fieldError("opening_balance_minor")}
			<FormError message={formError} />
			<Button
				type="submit"
				size="lg"
				className="w-full sm:w-fit"
				disabled={create.isPending}
			>
				Create account
			</Button>
		</form>
	);
}
