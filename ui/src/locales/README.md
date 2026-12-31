# Dashboard translations

Use the language selector in the sidebar to switch languages without reloading the page.
A saved choice in `noodle.locale` takes precedence over the browser language list.
English is the fallback when no language matches or a translation is missing.
If browser storage is unavailable, the choice lasts until the page reloads.

## Adding a language

1. Copy `en.json` into this directory using a BCP 47 filename, such as `fr.json` or `pt-BR.json`.
2. Set `languageName` to the native name shown in the selector and translate the values.
   Keep the keys unchanged. Omit unfinished entries to use the English fallback.
3. Rebuild the UI. Vite discovers the JSON files automatically. Check the sidebar,
   dashboard, live feed, reviews, topology and onboarding in both languages.

Use `useLocale().t` for interface strings. Keep API values, user content, agent output,
commands and identifiers unchanged. Translate known status codes and event labels only
at display time. When adding keys, update both bundled catalogs and run
`pnpm --filter noodle-ui test` and `pnpm --filter noodle-ui verify`.
