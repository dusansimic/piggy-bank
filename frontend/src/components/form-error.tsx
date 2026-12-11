import { Alert, AlertDescription } from "@/components/ui/alert";

/** Form level error (errors that do not point at one field). */
export function FormError({ message }: { message: string | null }) {
	if (!message) return null;
	return (
		<Alert variant="destructive" role="alert">
			<AlertDescription>{message}</AlertDescription>
		</Alert>
	);
}
