import type { RouteObject } from "react-router";
import { AdminGuard, AuthGuard } from "@/app/auth-guard";
import { AppLayout } from "@/app/layout";
import { AccountPage } from "@/features/accounts/account-page";
import { AccountsPage } from "@/features/accounts/accounts-page";
import { AdminPage } from "@/features/admin/admin-page";
import { LoginPage } from "@/features/auth/login-page";
import { DashboardPage } from "@/features/dashboard/dashboard-page";
import { ExpenseEditorPage } from "@/features/expenses/expense-editor-page";
import { ExpensesPage } from "@/features/expenses/expenses-page";
import { NotFound } from "@/features/placeholders/not-found";
import { RecurringEditorPage } from "@/features/recurring/recurring-editor-page";
import { RecurringPage } from "@/features/recurring/recurring-page";
import { SettingsPage } from "@/features/settings/settings-page";

export const routes: RouteObject[] = [
	{ path: "/login", element: <LoginPage /> },
	{
		element: <AuthGuard />,
		children: [
			{
				element: <AppLayout />,
				children: [
					{ index: true, element: <DashboardPage /> },
					{ path: "accounts", element: <AccountsPage /> },
					{ path: "accounts/:accountId", element: <AccountPage /> },
					{ path: "expenses", element: <ExpensesPage /> },
					{ path: "expenses/new", element: <ExpenseEditorPage /> },
					{ path: "expenses/:expenseId", element: <ExpenseEditorPage /> },
					{ path: "recurring", element: <RecurringPage /> },
					{ path: "recurring/new", element: <RecurringEditorPage /> },
					{ path: "recurring/:recurringId", element: <RecurringEditorPage /> },
					{ path: "settings", element: <SettingsPage /> },
					{
						element: <AdminGuard />,
						children: [{ path: "admin", element: <AdminPage /> }],
					},
					{ path: "*", element: <NotFound /> },
				],
			},
		],
	},
];
