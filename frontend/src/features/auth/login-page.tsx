import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useForm } from "@tanstack/react-form";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { useNavigate, useSearchParams } from "react-router";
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
import { oauthErrorMessage } from "@/features/auth/oauth-errors";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";
import { getMeKey } from "@/hooks/use-me";
import { safeReturnPath } from "@/lib/redirect";

const schema = z.object({
	username: z.string().trim().min(1, "Enter your username"),
	password: z.string().min(1, "Enter your password"),
});

function loginErrorMessage(err: unknown): string {
	switch (ConnectError.from(err).code) {
		case Code.ResourceExhausted:
			return "Too many login attempts. Wait a minute and try again.";
		case Code.Unauthenticated:
			return "Wrong username or password.";
		default:
			return "Could not log in. Check your connection and try again.";
	}
}

export function LoginPage() {
	const [params] = useSearchParams();
	const navigate = useNavigate();
	const queryClient = useQueryClient();
	const returnTo = safeReturnPath(params.get("return"));
	const urlError = oauthErrorMessage(params.get("error"));
	const [formError, setFormError] = useState<string | null>(null);

	// Opening the login page drops cached data of the previous user.
	// biome-ignore lint/correctness/useExhaustiveDependencies: run once on mount
	useEffect(() => {
		queryClient.removeQueries({
			predicate: (q) =>
				(q.queryKey[1] as { methodName?: string } | undefined)?.methodName !==
				"ListAuthProviders",
		});
	}, []);

	const providers = useQuery(AuthService.method.listAuthProviders, {});
	const login = useMutation(AuthService.method.login);

	const form = useForm({
		defaultValues: { username: "", password: "" },
		validators: { onSubmit: schema },
		onSubmit: async ({ value }) => {
			setFormError(null);
			try {
				await login.mutateAsync({
					username: value.username.trim(),
					password: value.password,
				});
			} catch (err) {
				setFormError(loginErrorMessage(err));
				return;
			}
			queryClient.removeQueries({ queryKey: getMeKey() });
			await navigate(returnTo, { replace: true });
		},
	});

	const enabled = providers.data?.providers ?? [];

	return (
		<main className="flex min-h-svh items-center justify-center p-4">
			<Card className="w-full max-w-sm">
				<CardHeader>
					<CardTitle className="text-xl">Log in to piggy-bank</CardTitle>
				</CardHeader>
				<CardContent className="space-y-4">
					{urlError ? (
						<Alert variant="destructive">
							<AlertDescription>{urlError}</AlertDescription>
						</Alert>
					) : null}
					<form
						noValidate
						onSubmit={(e) => {
							e.preventDefault();
							void form.handleSubmit();
						}}
					>
						<FieldGroup>
							<form.Field name="username">
								{(field) => {
									const invalid =
										field.state.meta.isTouched && !field.state.meta.isValid;
									return (
										<Field data-invalid={invalid}>
											<FieldLabel htmlFor="username">Username</FieldLabel>
											<Input
												id="username"
												name="username"
												autoComplete="username"
												autoCapitalize="none"
												value={field.state.value}
												aria-invalid={invalid}
												onBlur={field.handleBlur}
												onChange={(e) => field.handleChange(e.target.value)}
											/>
											{invalid ? (
												<FieldError errors={field.state.meta.errors} />
											) : null}
										</Field>
									);
								}}
							</form.Field>
							<form.Field name="password">
								{(field) => {
									const invalid =
										field.state.meta.isTouched && !field.state.meta.isValid;
									return (
										<Field data-invalid={invalid}>
											<FieldLabel htmlFor="password">Password</FieldLabel>
											<Input
												id="password"
												name="password"
												type="password"
												autoComplete="current-password"
												value={field.state.value}
												aria-invalid={invalid}
												onBlur={field.handleBlur}
												onChange={(e) => field.handleChange(e.target.value)}
											/>
											{invalid ? (
												<FieldError errors={field.state.meta.errors} />
											) : null}
										</Field>
									);
								}}
							</form.Field>
							{formError ? (
								<Alert variant="destructive" role="alert">
									<AlertDescription>{formError}</AlertDescription>
								</Alert>
							) : null}
							<form.Subscribe selector={(s) => s.isSubmitting}>
								{(submitting) => (
									<Button type="submit" size="lg" disabled={submitting}>
										{submitting ? "Logging in..." : "Log in"}
									</Button>
								)}
							</form.Subscribe>
						</FieldGroup>
					</form>
					{enabled.length > 0 ? (
						<div className="space-y-2 border-t pt-4">
							{enabled.map((p) => (
								<Button
									key={p.name}
									asChild
									variant="outline"
									size="lg"
									className="w-full"
								>
									<a
										href={`/auth/${encodeURIComponent(p.name)}?intent=login&return=${encodeURIComponent(returnTo)}`}
									>
										Continue with {p.displayName}
									</a>
								</Button>
							))}
						</div>
					) : null}
				</CardContent>
			</Card>
		</main>
	);
}
