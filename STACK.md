# Stack

Every dependency, licence and reason. Go: standard library first.

| Dependency | Licence | Why |
|---|---|---|
| modernc.org/sqlite | BSD-3-Clause | pure Go SQLite, house standard |
| svelte, @sveltejs/kit, @sveltejs/adapter-static, @sveltejs/vite-plugin-svelte | MIT | the frontend, house standard |
| vite, vitest | MIT | build and unit tests |
| @playwright/test | Apache-2.0 | end-to-end browser tests against the real binary |
| @axe-core/playwright | MPL-2.0 | accessibility checks on every screen state |
| typescript | Apache-2.0 | strict types |
| svelte-check, typescript-eslint, eslint, eslint-plugin-svelte, globals | MIT | checks |
| prettier, prettier-plugin-svelte | MIT | formatting |
| @types/node | MIT | types for build config |
| @autumnsgrove/shell | MIT | the house service worker |
| @lucide/svelte | ISC | thin stroke icons, bundled into the build (no runtime request) |
| Lexend | OFL-1.1 | the body typeface, vendored as woff2 with its licence in `web/static/fonts/` |
| Bricolage Grotesque | OFL-1.1 | the display typeface, vendored the same way |
