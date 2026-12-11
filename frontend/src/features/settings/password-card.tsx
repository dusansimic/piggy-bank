import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation } from "@connectrpc/connect-query";
import { useForm } from "@tanstack/react-form";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";
import { z } from "zod";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import {
	Field,
	FieldError,
	FieldGroup,
	FieldLabel,
} from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";
import { getMeKey, useMe } from "@/hooks/use-me";
import { errorMessage } from "@/lib/errors";

const schema = z
	.object({
		currentPassword: z.string(),
		newPassword: z.string().min(1, "Enter a new password"),
		confirm: z.string(),
	})
	.refine((v) => v.newPassword === v.confirm, {
		path: ["confirm"],
		message: "Passwords do not match",
	});

function saveError(err: unknown): string {
	if (ConnectError.from(err).code === Code.PermissionDenied) {
		return "The current password is wrong.";
	}
	return errorMessage(err, "Could not change the password.");
}

type FieldName = "currentPassword" | "newPassword" | "confirm";

export function PasswordCard() {
	const me = useMe();
	const queryClient = useQueryClient();
	const change = useMutation(AuthService.method.changePassword);
	const [error, setError] = useState<string | null>(null);

	const form = useForm({
		defaultValues: { currentPassword: "", newPassword: "", confirm: "" },
		validators: { onSubmit: schema },
		onSubmit: async ({ value, formApi }) => {
			setError(null);
			try {
				await change.mutateAsync({
					currentPassword: me.hasPassword ? value.currentPassword : "",
					newPassword: value.newPassword,
				});
			} catch (err) {
				setError(saveError(err));
				return;
			}
			formApi.reset();
			// Other sessions are revoked by the server. Refresh user and sessions.
			await queryClient.invalidateQueries({ queryKey: getMeKey() });
			await queryClient.invalidateQueries({ queryKey: ["connect-query"] });
			toast.success(me.hasPassword ? "Password changed" : "Password set");
		},
	});

	function passwordField(name: FieldName, label: string, autoComplete: string) {
		return (
			<form.Field name={name}>
				{(field) => {
					const invalid =
						field.state.meta.isTouched && !field.state.meta.isValid;
					return (
						<Field data-invalid={invalid}>
							<FieldLabel htmlFor={name}>{label}</FieldLabel>
							<Input
								id={name}
								type="password"
								autoComplete={autoComplete}
								value={field.state.value}
								aria-invalid={invalid}
								onBlur={field.handleBlur}
								onChange={(e) => field.handleChange(e.target.value)}
							/>
							{invalid ? <FieldError errors={field.state.meta.errors} /> : null}
						</Field>
					);
				}}
			</form.Field>
		);
	}

	return (
		<Card>
			<CardHeader>
				<CardTitle>
					{me.hasPassword ? "Change password" : "Set a password"}
				</CardTitle>
			</CardHeader>
			<CardContent>
				<form
					noValidate
					onSubmit={(e) => {
						e.preventDefault();
						void form.handleSubmit();
					}}
				>
					<FieldGroup>
						{me.hasPassword
							? passwordField(
									"currentPassword",
									"Current password",
									"current-password",
								)
							: null}
						{passwordField("newPassword", "New password", "new-password")}
						{passwordField("confirm", "Confirm new password", "new-password")}
						{error ? (
							<Alert variant="destructive" role="alert">
								<AlertDescription>{error}</AlertDescription>
							</Alert>
						) : null}
						<p className="text-sm text-muted-foreground">
							Saving logs out all your other sessions.
						</p>
						<form.Subscribe selector={(s) => s.isSubmitting}>
							{(submitting) => (
								<Button
									type="submit"
									size="lg"
									disabled={submitting}
									className="w-full sm:w-fit"
								>
									{me.hasPassword ? "Change password" : "Set password"}
								</Button>
							)}
						</form.Subscribe>
					</FieldGroup>
				</form>
			</CardContent>
		</Card>
	);
}
