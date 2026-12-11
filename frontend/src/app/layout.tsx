import { useMutation } from "@connectrpc/connect-query";
import { LogOutIcon, UserIcon } from "lucide-react";
import { NavLink, Outlet, useNavigate } from "react-router";
import { NAV_ITEMS } from "@/app/nav";
import { NewMenu } from "@/components/new-menu";
import { ThemeToggle } from "@/components/theme-toggle";
import { Button } from "@/components/ui/button";
import {
	DropdownMenu,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuLabel,
	DropdownMenuSeparator,
	DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { NewDialogs } from "@/features/accounts/new-dialogs";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";
import { useIsAdmin, useMe } from "@/hooks/use-me";
import { cn } from "@/lib/utils";

function useNavItems() {
	const isAdmin = useIsAdmin();
	return NAV_ITEMS.filter((i) => !i.adminOnly || isAdmin);
}

function SideNav() {
	const items = useNavItems();
	return (
		<aside className="hidden w-60 shrink-0 flex-col border-r bg-sidebar p-4 text-sidebar-foreground md:flex">
			<div className="mb-6 flex items-center gap-2 px-2 text-lg font-semibold">
				<img src="/favicon.svg" alt="" className="size-6" />
				piggy-bank
			</div>
			<nav aria-label="Main" className="flex flex-col gap-1">
				{items.map(({ to, label, icon: Icon }) => (
					<NavLink
						key={to}
						to={to}
						end={to === "/"}
						className={({ isActive }) =>
							cn(
								"flex items-center gap-3 rounded-lg px-3 py-2 text-sm outline-none hover:bg-sidebar-accent focus-visible:ring-3 focus-visible:ring-ring/50",
								isActive &&
									"bg-sidebar-accent font-medium text-sidebar-accent-foreground",
							)
						}
					>
						<Icon className="size-4" />
						{label}
					</NavLink>
				))}
			</nav>
		</aside>
	);
}

function BottomNav() {
	const items = useNavItems();
	return (
		<nav
			aria-label="Main"
			className="fixed inset-x-0 bottom-0 z-20 flex border-t bg-background md:hidden"
		>
			{items.map(({ to, label, icon: Icon }) => (
				<NavLink
					key={to}
					to={to}
					end={to === "/"}
					className={({ isActive }) =>
						cn(
							"flex min-w-0 flex-1 flex-col items-center gap-0.5 px-1 py-2 text-[0.65rem] text-muted-foreground outline-none focus-visible:ring-3 focus-visible:ring-ring/50",
							isActive && "text-foreground",
						)
					}
				>
					<Icon className="size-5" />
					<span className="max-w-full truncate">{label}</span>
				</NavLink>
			))}
		</nav>
	);
}

function UserMenu() {
	const me = useMe();
	const navigate = useNavigate();
	const logout = useMutation(AuthService.method.logout);

	async function onLogout() {
		try {
			await logout.mutateAsync({});
		} catch {
			// Session may already be gone. Leave anyway.
		}
		// The login page drops cached user data.
		await navigate("/login", { replace: true });
	}

	return (
		<DropdownMenu>
			<DropdownMenuTrigger asChild>
				<Button variant="ghost" size="icon-lg" aria-label="Account menu">
					<UserIcon />
				</Button>
			</DropdownMenuTrigger>
			<DropdownMenuContent align="end">
				<DropdownMenuLabel>{me.username}</DropdownMenuLabel>
				<DropdownMenuSeparator />
				<DropdownMenuItem onSelect={() => void onLogout()}>
					<LogOutIcon /> Log out
				</DropdownMenuItem>
			</DropdownMenuContent>
		</DropdownMenu>
	);
}

export function AppLayout() {
	return (
		<div className="flex min-h-svh">
			<SideNav />
			<div className="flex min-w-0 flex-1 flex-col">
				<header className="sticky top-0 z-10 flex items-center justify-between gap-2 border-b bg-background/95 px-4 py-2 backdrop-blur">
					<div className="flex items-center gap-2 font-semibold md:invisible">
						<img src="/favicon.svg" alt="" className="size-5" />
						piggy-bank
					</div>
					<div className="flex items-center gap-1">
						<NewMenu />
						<ThemeToggle />
						<UserMenu />
					</div>
				</header>
				<main className="mx-auto w-full max-w-4xl flex-1 p-4 pb-24 md:pb-6">
					<Outlet />
				</main>
			</div>
			<BottomNav />
			<NewDialogs />
		</div>
	);
}
