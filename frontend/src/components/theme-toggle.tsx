import { MoonIcon, SunIcon } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useUiStore } from "@/stores/ui-store";

export function ThemeToggle() {
	const theme = useUiStore((s) => s.theme);
	const toggle = useUiStore((s) => s.toggleTheme);
	return (
		<Button
			variant="ghost"
			size="icon-lg"
			onClick={toggle}
			aria-label={
				theme === "dark" ? "Switch to light theme" : "Switch to dark theme"
			}
		>
			{theme === "dark" ? <SunIcon /> : <MoonIcon />}
		</Button>
	);
}
