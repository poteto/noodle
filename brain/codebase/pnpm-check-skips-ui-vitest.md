# pnpm check Skips UI Vitest

- Root `pnpm check` runs Go tests, vet, lint:arch, fixtures, and the UI build. It does not run `ui/` vitest or `tsc`.
- Run UI verification separately: `pnpm --filter noodle-ui test`, `typecheck`, `lint`, and `fmt:check`.
- CI (`.github/workflows/test.yml`) also builds UI but runs only `go test`, vet, lint:arch, and the skill snapshot check. UI tests run only when someone runs them locally.
- `noodle-ui` lint has a pre-existing `no-array-index-key` error in `src/components/Sidebar.tsx`.
