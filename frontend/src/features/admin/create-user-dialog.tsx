import { useMutation } from "@connectrpc/connect-query";
import { useForm } from "@tanstack/react-form";
import { useState } from "react";
import { toast } from "sonner";
import { z } from "zod";
import { AppDialog } from "@/components/app-dialog";
import { FormError } from "@/components/form-error";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
	NativeSelect,
	NativeSelectOption,
} from "@/components/ui/native-select";
import { timeZones } from "@/features/settings/profile-card";
import { AdminService } from "@/gen/piggybank/v1/admin_pb";
import { errorMessage } from "@/lib/errors";
import { parseFieldError } from "@/lib/field-errors";
import { useInvalidateAdmin } from "./admin-cache";
import { CopyButton } from "./copy-button";
import { errorText } from "./form-utils";
import { FieldMessage, InviteFields } from "./invite-fields";
import { generatePassword } from "./password";

const MIN_PASSWORD = 10;

const schema = z
	.object({
		username: z.string().trim().min(1, "Enter a username."),
		usePassword: z.boolean(),
		useInvite: z.boolean(),
		password: z.string(),
		timezone: z.string().min(1),
		weekStart: z.enum(["0", "1"]),
		provider: z.string(),
		email: z.string(),
	})
	.superRefine((v, ctx) => {
		if (!v.usePassword && !v.useInvite) {
			ctx.addIssue({
				code: "custom",
				path: ["usePassword"],
				message: "Select at least one login method.",
			});
		}
		if (v.usePassword && [...v.password].length < MIN_PASSWORD) {
			ctx.addIssue({
				code: "custom",
				path: ["password"],
				message: `The password must have at least ${MIN_PASSWORD} characters.`,
			});
		}
		if (v.useInvite) {
			if (v.provider === "") {
				ctx.addIssue({
					code: "custom",
					path: ["provider"],
					message: "Select a provider.",
				});
			}
			if (!v.email.includes("@")) {
				ctx.addIssue({
					code: "custom",
					path: ["email"],
					message: "Enter an email address.",
				});
			}
		}
	});

type Values = z.infer<typeof schema>;
type ServerField =
	| "username"
	| "password"
	| "timezone"
	| "weekStart"
	| "provider"
	| "email";
const SERVER_FIELDS: ServerField[] = [
	"username",
	"password",
	"timezone",
	"weekStart",
	"provider",
	"email",
];

type Props = { open: boolean; onOpenChange: (open: boolean) => void };

export function CreateUserDialog({ open, onOpenChange }: Props) {
	return (
		<AppDialog
			open={open}
			onOpenChange={onOpenChange}
			title="New user"
			description="Create a regular user. Choose how this user can log in."
		>
			<CreateUserForm onDone={() => onOpenChange(false)} />
		</AppDialog>
	);
}

function CreateUserForm({ onDone }: { onDone: () => void }) {
	const create = useMutation(AdminService.method.createUser);
	const invalidate = useInvalidateAdmin();
	const browserZone = Intl.DateTimeFormat().resolvedOptions().timeZone;
	const [showPassword, setShowPassword] = useState(false);
	const [formError, setFormError] = useState<string | null>(null);
	const zones = timeZones(browserZone);

	function setServerError(name: ServerField, text: string | undefined) {
		// Fields that are not on screen have no meta yet. Skip them.
		if (!form.getFieldMeta(name)) return;
		form.setFieldMeta(name, (m) => ({
			...m,
			errorMap: { ...m.errorMap, onServer: text },
		}));
	}

	const form = useForm({
		defaultValues: {
			username: "",
			usePassword: true,
			useInvite: false,
			password: "",
			timezone: browserZone,
			weekStart: "1",
			provider: "",
			email: "",
		} as Values,
		validators: { onSubmit: schema },
		onSubmit: async ({ value }) => {
			setFormError(null);
			for (const f of SERVER_FIELDS) setServerError(f, undefined);
			try {
				await create.mutateAsync({
					username: value.username.trim(),
					password: value.usePassword ? value.password : "",
					timezone: value.timezone,
					weekStart: Number(value.weekStart),
					invite: value.useInvite
						? { provider: value.provider, email: value.email.trim() }
						: undefined,
				});
			} catch (err) {
				const message = errorMessage(err, "Could not create the user.");
				const parsed = parseFieldError(message);
				let target: ServerField | undefined;
				if (parsed?.field === "invite") {
					if (parsed.subField === "provider") target = "provider";
					if (parsed.subField === "email") target = "email";
				} else if (parsed?.field === "username") target = "username";
				else if (parsed?.field === "password") target = "password";
				else if (parsed?.field === "timezone") target = "timezone";
				else if (parsed?.field === "week_start") target = "weekStart";
				if (parsed && target) setServerError(target, parsed.text);
				else setFormError(message);
				return;
			}
			await invalidate();
			toast.success("User created");
			onDone();
		},
	});

	return (
		<form
			onSubmit={(e) => {
				e.preventDefault();
				void form.handleSubmit();
			}}
			noValidate
		>
			<FieldGroup>
				<form.Field name="username">
					{(field) => (
						<Field>
							<FieldLabel htmlFor="new-user-name">Username</FieldLabel>
							<Input
								id="new-user-name"
								autoComplete="off"
								value={field.state.value}
								onChange={(e) => field.handleChange(e.target.value)}
								onBlur={field.handleBlur}
								aria-invalid={
									errorText(field.state.meta.errors) ? true : undefined
								}
							/>
							<FieldMessage message={errorText(field.state.meta.errors)} />
						</Field>
					)}
				</form.Field>

				<fieldset className="space-y-2">
					<legend className="mb-1 text-sm font-medium">Login methods</legend>
					<form.Field name="usePassword">
						{(field) => (
							<>
								<div className="flex items-center gap-2">
									<Checkbox
										id="new-user-use-password"
										checked={field.state.value}
										onCheckedChange={(v) => field.handleChange(v === true)}
									/>
									<Label htmlFor="new-user-use-password">Password</Label>
								</div>
								<FieldMessage message={errorText(field.state.meta.errors)} />
							</>
						)}
					</form.Field>
					<form.Field name="useInvite">
						{(field) => (
							<div className="flex items-center gap-2">
								<Checkbox
									id="new-user-use-invite"
									checked={field.state.value}
									onCheckedChange={(v) => field.handleChange(v === true)}
								/>
								<Label htmlFor="new-user-use-invite">OAuth invite</Label>
							</div>
						)}
					</form.Field>
				</fieldset>

				<form.Subscribe selector={(s) => s.values.usePassword}>
					{(usePassword) =>
						usePassword ? (
							<form.Field name="password">
								{(field) => (
									<Field>
										<FieldLabel htmlFor="new-user-password">
											Password
										</FieldLabel>
										<Input
											id="new-user-password"
											type={showPassword ? "text" : "password"}
											autoComplete="new-password"
											value={field.state.value}
											onChange={(e) => field.handleChange(e.target.value)}
											onBlur={field.handleBlur}
											aria-invalid={
												errorText(field.state.meta.errors) ? true : undefined
											}
										/>
										<div className="flex flex-wrap gap-2">
											<Button
												type="button"
												variant="outline"
												size="sm"
												onClick={() => setShowPassword((v) => !v)}
											>
												{showPassword ? "Hide" : "Show"}
											</Button>
											<Button
												type="button"
												variant="outline"
												size="sm"
												onClick={() => {
													field.handleChange(generatePassword(20));
													setShowPassword(true);
												}}
											>
												Generate
											</Button>
											<CopyButton
												value={field.state.value}
												disabled={field.state.value === ""}
											/>
										</div>
										<FieldMessage
											message={errorText(field.state.meta.errors)}
										/>
									</Field>
								)}
							</form.Field>
						) : null
					}
				</form.Subscribe>

				<form.Subscribe selector={(s) => s.values.useInvite}>
					{(useInvite) =>
						useInvite ? (
							<form.Field name="provider">
								{(providerField) => (
									<form.Field name="email">
										{(emailField) => (
											<InviteFields
												idPrefix="new-user"
												providerField={providerField}
												emailField={emailField}
											/>
										)}
									</form.Field>
								)}
							</form.Field>
						) : null
					}
				</form.Subscribe>

				<form.Field name="timezone">
					{(field) => (
						<Field>
							<FieldLabel htmlFor="new-user-timezone">Time zone</FieldLabel>
							<NativeSelect
								className="w-full"
								id="new-user-timezone"
								value={field.state.value}
								onChange={(e) => field.handleChange(e.target.value)}
							>
								{zones.map((z) => (
									<NativeSelectOption key={z} value={z}>
										{z}
									</NativeSelectOption>
								))}
							</NativeSelect>
							<FieldMessage message={errorText(field.state.meta.errors)} />
						</Field>
					)}
				</form.Field>
				<form.Field name="weekStart">
					{(field) => (
						<Field>
							<FieldLabel htmlFor="new-user-week-start">
								Week starts on
							</FieldLabel>
							<NativeSelect
								className="w-full"
								id="new-user-week-start"
								value={field.state.value}
								onChange={(e) =>
									field.handleChange(e.target.value as "0" | "1")
								}
							>
								<NativeSelectOption value="1">Monday</NativeSelectOption>
								<NativeSelectOption value="0">Sunday</NativeSelectOption>
							</NativeSelect>
							<FieldMessage message={errorText(field.state.meta.errors)} />
						</Field>
					)}
				</form.Field>

				<FormError message={formError} />
				<Button type="submit" disabled={create.isPending}>
					Create user
				</Button>
			</FieldGroup>
		</form>
	);
}
