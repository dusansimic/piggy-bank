import { useQuery } from "@connectrpc/connect-query";
import { Field, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import {
	NativeSelect,
	NativeSelectOption,
} from "@/components/ui/native-select";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";
import { errorText, type FieldLike } from "./form-utils";

export function FieldMessage({ message }: { message?: string }) {
	if (!message) return null;
	return (
		<p role="alert" className="text-sm text-destructive">
			{message}
		</p>
	);
}

type Props = {
	idPrefix: string;
	providerField: FieldLike;
	emailField: FieldLike;
};

/** Provider select and email input for an OAuth invite. */
export function InviteFields({ idPrefix, providerField, emailField }: Props) {
	const providers = useQuery(AuthService.method.listAuthProviders, {});
	const list = providers.data?.providers ?? [];
	const providerError = errorText(providerField.state.meta.errors);
	const emailError = errorText(emailField.state.meta.errors);
	return (
		<>
			<Field>
				<FieldLabel htmlFor={`${idPrefix}-provider`}>Provider</FieldLabel>
				<NativeSelect
					className="w-full"
					id={`${idPrefix}-provider`}
					value={providerField.state.value}
					onChange={(e) => providerField.handleChange(e.target.value)}
					onBlur={providerField.handleBlur}
					aria-invalid={providerError ? true : undefined}
				>
					<NativeSelectOption value="">Select a provider</NativeSelectOption>
					{list.map((p) => (
						<NativeSelectOption key={p.name} value={p.name}>
							{p.displayName}
						</NativeSelectOption>
					))}
				</NativeSelect>
				<FieldMessage message={providerError} />
			</Field>
			<Field>
				<FieldLabel htmlFor={`${idPrefix}-email`}>
					Email at the provider
				</FieldLabel>
				<Input
					id={`${idPrefix}-email`}
					type="email"
					autoComplete="off"
					value={emailField.state.value}
					onChange={(e) => emailField.handleChange(e.target.value)}
					onBlur={emailField.handleBlur}
					aria-invalid={emailError ? true : undefined}
				/>
				<FieldMessage message={emailError} />
			</Field>
		</>
	);
}
