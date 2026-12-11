import { spawnSync } from "node:child_process";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");

/** Runs a command in the app container of the e2e Compose stack. Returns stdout. */
export function appExec(args: string[], stdin = ""): string {
	const project = process.env.E2E_PROJECT ?? "piggy-e2e";
	const res = spawnSync(
		"docker",
		[
			"compose",
			"--env-file",
			"compose.e2e.env",
			"-p",
			project,
			"-f",
			"compose.yaml",
			"-f",
			"compose.e2e.yaml",
			"exec",
			"-T",
			"app",
			...args,
		],
		{ cwd: root, input: stdin, encoding: "utf8" },
	);
	if (res.status !== 0) {
		throw new Error(
			`docker compose exec ${args.join(" ")} failed: ${res.stderr}`,
		);
	}
	return res.stdout;
}
