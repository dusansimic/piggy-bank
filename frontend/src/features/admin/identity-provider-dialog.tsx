import { useMutation } from "@connectrpc/connect-query";
import { useForm } from "@tanstack/react-form";
import { useState } from "react";
import { toast } from "sonner";
import { z } from "zod";
import { AppDialog } from "@/components/app-dialog";
import { FormError } from "@/components/form-error";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
	NativeSelect,
	NativeSelectOption,
} from "@/components/ui/native-select";
import {
	AdminService,
	type IdentityProvider,
	IdentityProviderKind,
} from "@/gen/piggybank/v1/admin_pb";
import { errorMessage } from "@/lib/errors";
import { parseFieldError } from "@/lib/field-errors";
import { useInvalidateAdmin } from "./admin-cache";
import { CopyButton } from "./copy-button";
import { errorText } from "./form-utils";
import { FieldMessage } from "./invite-fields";

const NAME_RE = /^[a-z][a-z0-9_-]{0,31}$/;
const DEFAULT_SCOPES = "openid email profile";
const NAME_HELP =
	"Use lowercase letters, digits, - and _. Start with a letter. Up to 32 characters.";

const schema = z
	.object({
		kind: z.number(),
		name: z.string().regex(NAME_RE, NAME_HELP),
		displayName: z.string(),
		issuer: z.string(),
		clientId: z.string().trim().min(1, "Enter the client ID."),
		clientSecret: z.string(),
		scopes: z.string(),
		trustEmail: z.boolean(),
		enabled: z.boolean(),
		editing: z.boolean(),
	})
	.superRefine((v, ctx) => {
		if (v.kind === IdentityProviderKind.OIDC && v.issuer.trim() === "") {
			ctx.addIssue({
				code: "custom",
				path: ["issuer"],
				message: "Enter the issuer URL.",
			});
		}
		if (!v.editing && v.clientSecret === "") {
			ctx.addIssue({
				code: "custom",
				path: ["clientSecret"],
				message: "Enter the client secret.",
			});
		}
	});

type FieldName =
	| "name"
	| "kind"
	| "displayName"
	| "issuer"
	| "clientId"
	| "clientSecret"
	| "scopes"
	| "trustEmail";

type Props = {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	/** Provider to edit. Without it the dialog creates a provider. */
	provider?: IdentityProvider;
	publicUrl: string;
};

export function IdentityProviderDialog({
	open,
	onOpenChange,
	provider,
	publicUrl,
}: Props) {
	return (
		<AppDialog
			open={open}
			onOpenChange={onOpenChange}
			title={
				provider
					? `Edit ${provider.displayName || provider.name}`
					: "Add provider"
			}
			description="Users can log in with this provider after an admin invites them."
		>
			<ProviderForm
				provider={provider}
				publicUrl={publicUrl}
				onDone={() => onOpenChange(false)}
			/>
		</AppDialog>
	);
}

const FIELD_KEYS: Record<string, FieldName> = {
	name: "name",
	kind: "kind",
	display_name: "displayName",
	issuer: "issuer",
	client_id: "clientId",
	client_secret: "clientSecret",
	scopes: "scopes",
	trust_email: "trustEmail",
};

function ProviderForm({
	provider,
	publicUrl,
	onDone,
}: {
	provider?: IdentityProvider;
	publicUrl: string;
	onDone: () => void;
}) {
	const editing = provider !== undefined;
	const create = useMutation(AdminService.method.createIdentityProvider);
	const update = useMutation(AdminService.method.updateIdentityProvider);
	const test = useMutation(AdminService.method.testIdentityProvider);
	const invalidate = useInvalidateAdmin();
	const [formError, setFormError] = useState<string | null>(null);
	const [testResult, setTestResult] = useState<{
		ok: boolean;
		message: string;
	} | null>(null);

	function setServerError(name: FieldName, text: string | undefined) {
		// Fields that are not on screen have no meta yet. Skip them.
		if (!form.getFieldMeta(name)) return;
		form.setFieldMeta(name, (m) => ({
			...m,
			errorMap: { ...m.errorMap, onServer: text },
		}));
	}

	const form = useForm({
		defaultValues: {
			kind: provider?.kind ?? IdentityProviderKind.OIDC,
			name: provider?.name ?? "",
			displayName: provider?.displayName ?? "",
			issuer: provider?.issuer ?? "",
			clientId: provider?.clientId ?? "",
			clientSecret: "",
			scopes: provider?.scopes.length
				? provider.scopes.join(" ")
				: DEFAULT_SCOPES,
			trustEmail: provider?.trustEmail ?? false,
			enabled: provider?.enabled ?? true,
			editing,
		} as z.infer<typeof schema>,
		validators: { onSubmit: schema },
		onSubmit: async ({ value }) => {
			setFormError(null);
			for (const f of Object.values(FIELD_KEYS)) setServerError(f, undefined);
			const isOidc = value.kind === IdentityProviderKind.OIDC;
			const input = {
				name: value.name,
				kind: value.kind as IdentityProviderKind,
				displayName: value.displayName.trim(),
				issuer: isOidc ? value.issuer.trim() : "",
				clientId: value.clientId.trim(),
				clientSecret: value.clientSecret,
				scopes: isOidc ? value.scopes.split(/\s+/).filter((s) => s !== "") : [],
				trustEmail: isOidc ? value.trustEmail : false,
				enabled: value.enabled,
			};
			try {
				if (editing) await update.mutateAsync({ provider: input });
				else await create.mutateAsync({ provider: input });
			} catch (err) {
				const message = errorMessage(err, "Could not save the provider.");
				const parsed = parseFieldError(message);
				const key = parsed ? FIELD_KEYS[parsed.field] : undefined;
				if (parsed && key) setServerError(key, parsed.text);
				else setFormError(message);
				return;
			}
			await invalidate();
			toast.success(editing ? "Provider saved" : "Provider added");
			onDone();
		},
	});

	async function runTest(issuer: string) {
		setTestResult(null);
		try {
			const res = await test.mutateAsync({ issuer: issuer.trim() });
			setTestResult({ ok: res.ok, message: res.message });
		} catch (err) {
			setTestResult({
				ok: false,
				message: errorMessage(err, "Could not test the issuer."),
			});
		}
	}

	return (
		<form
			onSubmit={(e) => {
				e.preventDefault();
				void form.handleSubmit();
			}}
			noValidate
		>
			<FieldGroup>
				<form.Field name="kind">
					{(field) => (
						<Field>
							<FieldLabel htmlFor="idp-kind">Type</FieldLabel>
							<NativeSelect
								className="w-full"
								id="idp-kind"
								value={String(field.state.value)}
								disabled={editing}
								onChange={(e) => field.handleChange(Number(e.target.value))}
							>
								<NativeSelectOption value={String(IdentityProviderKind.OIDC)}>
									OIDC
								</NativeSelectOption>
								<NativeSelectOption value={String(IdentityProviderKind.GOOGLE)}>
									Google
								</NativeSelectOption>
							</NativeSelect>
						</Field>
					)}
				</form.Field>
				<form.Field name="name">
					{(field) => {
						const err = errorText(field.state.meta.errors);
						const live =
							field.state.value !== "" && !NAME_RE.test(field.state.value);
						return (
							<Field>
								<FieldLabel htmlFor="idp-name">Name</FieldLabel>
								<Input
									id="idp-name"
									autoComplete="off"
									value={field.state.value}
									disabled={editing}
									onChange={(e) => field.handleChange(e.target.value)}
									onBlur={field.handleBlur}
									aria-invalid={live || err ? true : undefined}
								/>
								{live && !err ? (
									<p className="text-sm text-destructive">
										Use lowercase letters, digits, - and _. Start with a letter.
									</p>
								) : null}
								<FieldMessage message={err} />
							</Field>
						);
					}}
				</form.Field>
				<form.Field name="displayName">
					{(field) => (
						<Field>
							<FieldLabel htmlFor="idp-display-name">Display name</FieldLabel>
							<Input
								id="idp-display-name"
								value={field.state.value}
								onChange={(e) => field.handleChange(e.target.value)}
								onBlur={field.handleBlur}
							/>
							<FieldMessage message={errorText(field.state.meta.errors)} />
						</Field>
					)}
				</form.Field>

				<form.Subscribe selector={(s) => s.values.kind}>
					{(kind) => {
						const isOidc = kind === IdentityProviderKind.OIDC;
						return (
							<>
								{isOidc ? (
									<form.Field name="issuer">
										{(field) => {
											const err = errorText(field.state.meta.errors);
											return (
												<Field>
													<FieldLabel htmlFor="idp-issuer">
														Issuer URL
													</FieldLabel>
													<div className="flex gap-2">
														<Input
															id="idp-issuer"
															value={field.state.value}
															onChange={(e) =>
																field.handleChange(e.target.value)
															}
															onBlur={field.handleBlur}
															aria-invalid={err ? true : undefined}
														/>
														<Button
															type="button"
															variant="outline"
															disabled={
																field.state.value.trim() === "" ||
																test.isPending
															}
															onClick={() => void runTest(field.state.value)}
														>
															Test
														</Button>
													</div>
													{testResult ? (
														<p
															role="status"
															className={
																testResult.ok
																	? "text-sm text-green-600"
																	: "text-sm text-destructive"
															}
														>
															{testResult.message ||
																(testResult.ok
																	? "The issuer works."
																	: "The test failed.")}
														</p>
													) : null}
													<FieldMessage message={err} />
												</Field>
											);
										}}
									</form.Field>
								) : null}

								<form.Field name="clientId">
									{(field) => (
										<Field>
											<FieldLabel htmlFor="idp-client-id">Client ID</FieldLabel>
											<Input
												id="idp-client-id"
												autoComplete="off"
												value={field.state.value}
												onChange={(e) => field.handleChange(e.target.value)}
												onBlur={field.handleBlur}
												aria-invalid={
													errorText(field.state.meta.errors) ? true : undefined
												}
											/>
											<FieldMessage
												message={errorText(field.state.meta.errors)}
											/>
										</Field>
									)}
								</form.Field>
								<form.Field name="clientSecret">
									{(field) => (
										<Field>
											<FieldLabel htmlFor="idp-client-secret">
												Client secret
											</FieldLabel>
											<Input
												id="idp-client-secret"
												type="password"
												autoComplete="new-password"
												placeholder={editing ? "Unchanged" : ""}
												value={field.state.value}
												onChange={(e) => field.handleChange(e.target.value)}
												onBlur={field.handleBlur}
												aria-invalid={
													errorText(field.state.meta.errors) ? true : undefined
												}
											/>
											<FieldMessage
												message={errorText(field.state.meta.errors)}
											/>
										</Field>
									)}
								</form.Field>

								{isOidc ? (
									<>
										<form.Field name="scopes">
											{(field) => (
												<Field>
													<FieldLabel htmlFor="idp-scopes">Scopes</FieldLabel>
													<Input
														id="idp-scopes"
														value={field.state.value}
														onChange={(e) => field.handleChange(e.target.value)}
														onBlur={field.handleBlur}
														aria-invalid={
															errorText(field.state.meta.errors)
																? true
																: undefined
														}
													/>
													<FieldMessage
														message={errorText(field.state.meta.errors)}
													/>
												</Field>
											)}
										</form.Field>
										<form.Field name="trustEmail">
											{(field) => (
												<div className="space-y-2">
													<div className="flex items-center gap-2">
														<Checkbox
															id="idp-trust-email"
															checked={field.state.value}
															onCheckedChange={(v) =>
																field.handleChange(v === true)
															}
														/>
														<Label htmlFor="idp-trust-email">
															Trust email addresses
														</Label>
													</div>
													{field.state.value ? (
														<Alert>
															<AlertDescription>
																With this option, anyone who can set an email at
																the provider can take over an invite for that
																email. Use it only when admins control the
																emails at the provider.
															</AlertDescription>
														</Alert>
													) : null}
													<FieldMessage
														message={errorText(field.state.meta.errors)}
													/>
												</div>
											)}
										</form.Field>
									</>
								) : null}
							</>
						);
					}}
				</form.Subscribe>

				<form.Field name="enabled">
					{(field) => (
						<div className="flex items-center gap-2">
							<Checkbox
								id="idp-enabled"
								checked={field.state.value}
								onCheckedChange={(v) => field.handleChange(v === true)}
							/>
							<Label htmlFor="idp-enabled">Enabled</Label>
						</div>
					)}
				</form.Field>

				<form.Subscribe selector={(s) => s.values.name}>
					{(name) => {
						const callbackUrl = `${publicUrl.replace(/\/+$/, "")}/auth/${name}/callback`;
						return (
							<Field>
								<FieldLabel htmlFor="idp-callback">Callback URL</FieldLabel>
								<div className="flex gap-2">
									<Input id="idp-callback" readOnly value={callbackUrl} />
									<CopyButton value={callbackUrl} />
								</div>
								<p className="text-sm text-muted-foreground">
									Register this redirect URI at the provider.
								</p>
							</Field>
						);
					}}
				</form.Subscribe>

				<FormError message={formError} />
				<Button type="submit" disabled={create.isPending || update.isPending}>
					{editing ? "Save" : "Add provider"}
				</Button>
			</FieldGroup>
		</form>
	);
}
