import { useMutation } from "@connectrpc/connect-query";
import { useForm } from "@tanstack/react-form";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";
import { z } from "zod";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field";
import {
	NativeSelect,
	NativeSelectOption,
} from "@/components/ui/native-select";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";
import { getMeKey, useMe } from "@/hooks/use-me";
import { errorMessage } from "@/lib/errors";

const schema = z.object({
	timezone: z.string().min(1),
	weekStart: z.enum(["0", "1"]),
});

export function timeZones(current: string): string[] {
	const list = Intl.supportedValuesOf("timeZone");
	return list.includes(current) ? list : [current, ...list];
}

export function ProfileCard() {
	const me = useMe();
	const queryClient = useQueryClient();
	const update = useMutation(AuthService.method.updateSettings);
	const [error, setError] = useState<string | null>(null);
	const zones = timeZones(me.timezone);

	const form = useForm({
		defaultValues: {
			timezone: me.timezone,
			weekStart: me.weekStart === 0 ? "0" : "1",
		} as z.infer<typeof schema>,
		validators: { onSubmit: schema },
		onSubmit: async ({ value }) => {
			setError(null);
			try {
				await update.mutateAsync({
					timezone: value.timezone,
					weekStart: Number(value.weekStart),
				});
			} catch (err) {
				setError(errorMessage(err, "Could not save settings."));
				return;
			}
			await queryClient.invalidateQueries({ queryKey: getMeKey() });
			toast.success("Settings saved");
		},
	});

	return (
		<Card>
			<CardHeader>
				<CardTitle>Profile</CardTitle>
			</CardHeader>
			<CardContent>
				<form
					onSubmit={(e) => {
						e.preventDefault();
						void form.handleSubmit();
					}}
				>
					<FieldGroup>
						<Field>
							<FieldLabel>Username</FieldLabel>
							<p className="text-sm">{me.username}</p>
						</Field>
						<form.Field name="timezone">
							{(field) => (
								<Field>
									<FieldLabel htmlFor="timezone">Time zone</FieldLabel>
									<NativeSelect
										className="w-full"
										id="timezone"
										value={field.state.value}
										onChange={(e) => field.handleChange(e.target.value)}
									>
										{zones.map((z) => (
											<NativeSelectOption key={z} value={z}>
												{z}
											</NativeSelectOption>
										))}
									</NativeSelect>
								</Field>
							)}
						</form.Field>
						<form.Field name="weekStart">
							{(field) => (
								<Field>
									<FieldLabel htmlFor="week-start">Week starts on</FieldLabel>
									<NativeSelect
										className="w-full"
										id="week-start"
										value={field.state.value}
										onChange={(e) =>
											field.handleChange(e.target.value as "0" | "1")
										}
									>
										<NativeSelectOption value="1">Monday</NativeSelectOption>
										<NativeSelectOption value="0">Sunday</NativeSelectOption>
									</NativeSelect>
								</Field>
							)}
						</form.Field>
						{error ? (
							<Alert variant="destructive" role="alert">
								<AlertDescription>{error}</AlertDescription>
							</Alert>
						) : null}
						<form.Subscribe selector={(s) => s.isSubmitting}>
							{(submitting) => (
								<Button
									type="submit"
									size="lg"
									disabled={submitting}
									className="w-full sm:w-fit"
								>
									Save
								</Button>
							)}
						</form.Subscribe>
					</FieldGroup>
				</form>
			</CardContent>
		</Card>
	);
}
