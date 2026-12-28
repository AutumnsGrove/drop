import { bindings, defineConfig, triggers } from "cf/config";

/**
 * Secret-like files were detected but not read or migrated: .dev.vars.example. Only `secrets.required` entries are migrated.
 * @see https://developers.cloudflare.com/workers/configuration/secrets/
 */

export default defineConfig({
	worker: {
		name: "parcel-share",
		compatibilityDate: "2026-10-01",
		entrypoint: "src/index.ts",
		triggers: [
			triggers.scheduled({
				schedule: "23 3 * * *",
			}),
		],
		env: {
			SHARES: bindings.r2({
				name: "parcel-share",
			}),
		},
	},
});
