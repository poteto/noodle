# Docs VitePress Breaks on esbuild 0.28

- VitePress 1.6.4 still depends on Vite 5. Overriding that Vite to 6.4.6 clears the Vite CVEs.
- A global `esbuild` override to 0.28.2 then fails `pnpm --filter noodle-docs build` with: `Transforming destructuring to the configured target environment ("chrome87" ... "safari14") is not supported yet`.
- Keep docs on esbuild 0.25.12 (Vite 6's line). Override only `esbuild@0.27` / `vite@7>esbuild` to 0.28.2 for the UI.
- Air 1.68.0 drops the vulnerable Hugo dependency, but requires Go 1.26. Hugo 0.170+ needs Go 1.27, so dropping Hugo via Air is the Go 1.26-compatible fix.

See also [[codebase/root-tests-require-ui-dist-assets]]
