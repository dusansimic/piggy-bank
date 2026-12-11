import { useMutation, useQuery } from "@connectrpc/connect-query";
import { PencilIcon, PlusIcon } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { AllocationEditor } from "@/components/allocation-editor";
import { AppDialog } from "@/components/app-dialog";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { FormError } from "@/components/form-error";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import type { Account } from "@/gen/piggybank/v1/account_pb";
import {
	type SplitPreset,
	SplitPresetService,
} from "@/gen/piggybank/v1/split_preset_pb";
import { useCurrencies, useInvalidateFinance } from "@/hooks/use-finance";
import {
	type AllocationRow,
	basisPointsToPercent,
	isBlankRow,
	itemsToRows,
	newRow,
	rowsToItems,
	rowToItem,
} from "@/lib/allocation";
import { errorMessage } from "@/lib/errors";
import { mapRowError, parseFieldError } from "@/lib/field-errors";

function summary(preset: SplitPreset, names: Map<string, string>): string {
	return preset.items
		.map((i) => {
			const name = names.get(i.envelopeId) ?? "?";
			if (i.rule.case === "ratioWeight") {
				return `${name} ${basisPointsToPercent(i.rule.value)}%`;
			}
			return `${name} fixed`;
		})
		.join(", ");
}

export function PresetsTab({ account }: { account: Account }) {
	const { data, isPending } = useQuery(
		SplitPresetService.method.listSplitPresets,
		{ accountId: account.id },
	);
	const remove = useMutation(SplitPresetService.method.deleteSplitPreset);
	const invalidate = useInvalidateFinance();
	const [editing, setEditing] = useState<SplitPreset | "new" | null>(null);
	const [error, setError] = useState<string | null>(null);
	const names = new Map(account.envelopes.map((e) => [e.id, e.name]));
	const presets = data?.presets ?? [];

	async function onDelete(id: string) {
		setError(null);
		try {
			await remove.mutateAsync({ presetId: id });
		} catch (err) {
			setError(errorMessage(err, "Could not delete the preset."));
			return;
		}
		await invalidate();
		toast.success("Preset deleted");
	}

	return (
		<div className="space-y-3">
			<FormError message={error} />
			{!isPending && presets.length === 0 ? (
				<p className="text-muted-foreground">
					No presets yet. A default preset fills the deposit form for you.
				</p>
			) : null}
			<ul className="space-y-2">
				{presets.map((p) => (
					<li key={p.id}>
						<Card size="sm">
							<CardContent className="space-y-2">
								<div className="flex items-center justify-between gap-2">
									<div className="flex items-center gap-2">
										<span className="font-medium">{p.name}</span>
										{p.isDefault ? <Badge>Default</Badge> : null}
									</div>
									<div className="flex gap-1">
										<Button
											variant="ghost"
											size="icon-sm"
											aria-label={`Edit ${p.name}`}
											onClick={() => setEditing(p)}
										>
											<PencilIcon />
										</Button>
										<ConfirmDialog
											trigger={
												<Button variant="ghost" size="sm">
													Delete
												</Button>
											}
											title={`Delete preset ${p.name}?`}
											description="Deposits made with it are not changed."
											confirmLabel="Delete"
											onConfirm={() => void onDelete(p.id)}
										/>
									</div>
								</div>
								<p className="text-sm text-muted-foreground">
									{summary(p, names)}
								</p>
							</CardContent>
						</Card>
					</li>
				))}
			</ul>
			<Button variant="outline" onClick={() => setEditing("new")}>
				<PlusIcon /> New preset
			</Button>
			{editing ? (
				<AppDialog
					open
					onOpenChange={() => setEditing(null)}
					title={editing === "new" ? "New preset" : "Edit preset"}
				>
					<PresetForm
						account={account}
						preset={editing === "new" ? undefined : editing}
						onDone={() => setEditing(null)}
					/>
				</AppDialog>
			) : null}
		</div>
	);
}

function PresetForm({
	account,
	preset,
	onDone,
}: {
	account: Account;
	preset?: SplitPreset;
	onDone: () => void;
}) {
	const { minorUnits } = useCurrencies();
	const invalidate = useInvalidateFinance();
	const create = useMutation(SplitPresetService.method.createSplitPreset);
	const update = useMutation(SplitPresetService.method.updateSplitPreset);
	const [name, setName] = useState(preset?.name ?? "");
	const [isDefault, setIsDefault] = useState(preset?.isDefault ?? false);
	const [rows, setRows] = useState<AllocationRow[]>(() =>
		preset ? itemsToRows(preset.items) : [newRow()],
	);
	const [rowErrors, setRowErrors] = useState<Record<number, string>>({});
	const [nameError, setNameError] = useState<string>();
	const [formError, setFormError] = useState<string | null>(null);
	const envelopes = account.envelopes.filter((e) => !e.archived);

	async function submit(e: React.FormEvent) {
		e.preventDefault();
		setRowErrors({});
		setNameError(undefined);
		setFormError(null);
		if (name.trim() === "") return setNameError("Enter a name.");
		const filled = rows.filter((r) => !isBlankRow(r));
		const bad = filled.find((r) => rowToItem(r) === null);
		if (bad) {
			setRowErrors({
				[rows.indexOf(bad)]: "Pick an envelope and enter a valid value.",
			});
			return;
		}
		const { items } = rowsToItems(filled);
		if (items.length === 0) return setFormError("Add at least one envelope.");
		const indexes = filled.map((r) => rows.indexOf(r));
		try {
			if (preset) {
				await update.mutateAsync({
					presetId: preset.id,
					name: name.trim(),
					isDefault,
					items,
				});
			} else {
				await create.mutateAsync({
					accountId: account.id,
					name: name.trim(),
					isDefault,
					items,
				});
			}
		} catch (err) {
			const message = errorMessage(err, "Could not save the preset.");
			if (parseFieldError(message)?.field === "name") {
				setNameError(parseFieldError(message)?.text);
			} else {
				const mapped = mapRowError(message, "items", indexes);
				setRowErrors(mapped.rows);
				setFormError(mapped.form);
			}
			return;
		}
		await invalidate();
		toast.success("Preset saved");
		onDone();
	}

	return (
		<form onSubmit={(e) => void submit(e)} className="space-y-4" noValidate>
			<div className="space-y-1.5">
				<Label htmlFor="preset-form-name">Name</Label>
				<Input
					id="preset-form-name"
					value={name}
					onChange={(e) => setName(e.target.value)}
					aria-invalid={nameError ? true : undefined}
				/>
				{nameError ? (
					<p role="alert" className="text-sm text-destructive">
						{nameError}
					</p>
				) : null}
			</div>
			<div className="flex items-center gap-2">
				<Checkbox
					id="preset-form-default"
					checked={isDefault}
					onCheckedChange={(v) => setIsDefault(v === true)}
				/>
				<Label htmlFor="preset-form-default">Use as default for deposits</Label>
			</div>
			<AllocationEditor
				hideTotal
				envelopes={envelopes}
				currencyCode={account.currencyCode}
				minorUnits={minorUnits(account.currencyCode)}
				total={null}
				onTotalChange={() => {}}
				rows={rows}
				onRowsChange={setRows}
				rowErrors={rowErrors}
			/>
			<FormError message={formError} />
			<Button
				type="submit"
				size="lg"
				disabled={create.isPending || update.isPending}
			>
				Save preset
			</Button>
		</form>
	);
}
