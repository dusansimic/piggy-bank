import { useMutation } from "@connectrpc/connect-query";
import { useForm } from "@tanstack/react-form";
import { useState } from "react";
import { toast } from "sonner";
import { z } from "zod";
import { AppDialog } from "@/components/app-dialog";
import { FormError } from "@/components/form-error";
import { Button } from "@/components/ui/button";
import { FieldGroup } from "@/components/ui/field";
import { AdminService } from "@/gen/piggybank/v1/admin_pb";
import { errorMessage } from "@/lib/errors";
import { parseFieldError } from "@/lib/field-errors";
import { useInvalidateAdmin } from "./admin-cache";
import { InviteFields } from "./invite-fields";

type Props = {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	userId: string;
	username: string;
};

export function InviteDialog({ open, onOpenChange, userId, username }: Props) {
	return (
		<AppDialog
			open={open}
			onOpenChange={onOpenChange}
			title={`Invite ${username}`}
			description="The user can log in with this provider after the first login with this email."
		>
			<InviteForm userId={userId} onDone={() => onOpenChange(false)} />
		</AppDialog>
	);
}

const schema = z.object({
	provider: z.string().min(1, "Select a provider."),
	email: z.string().refine((v) => v.includes("@"), "Enter an email address."),
});

function InviteForm({
	userId,
	onDone,
}: {
	userId: string;
	onDone: () => void;
}) {
	const invite = useMutation(AdminService.method.inviteIdentity);
	const invalidate = useInvalidateAdmin();
	const [formError, setFormError] = useState<string | null>(null);

	const form = useForm({
		defaultValues: { provider: "", email: "" } as z.infer<typeof schema>,
		validators: { onSubmit: schema },
		onSubmit: async ({ value }) => {
			setFormError(null);
			for (const f of ["provider", "email"] as const) {
				form.setFieldMeta(f, (m) => ({
					...m,
					errorMap: { ...m.errorMap, onServer: undefined },
				}));
			}
			try {
				await invite.mutateAsync({
					userId,
					invite: { provider: value.provider, email: value.email.trim() },
				});
			} catch (err) {
				const message = errorMessage(err, "Could not create the invite.");
				const parsed = parseFieldError(message);
				const sub = parsed?.subField;
				if (
					parsed?.field === "invite" &&
					(sub === "provider" || sub === "email")
				) {
					form.setFieldMeta(sub, (m) => ({
						...m,
						errorMap: { ...m.errorMap, onServer: parsed.text },
					}));
				} else {
					setFormError(message);
				}
				return;
			}
			await invalidate();
			toast.success("Invite created");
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
				<form.Field name="provider">
					{(providerField) => (
						<form.Field name="email">
							{(emailField) => (
								<InviteFields
									idPrefix="invite"
									providerField={providerField}
									emailField={emailField}
								/>
							)}
						</form.Field>
					)}
				</form.Field>
				<FormError message={formError} />
				<Button type="submit" disabled={invite.isPending}>
					Invite
				</Button>
			</FieldGroup>
		</form>
	);
}
