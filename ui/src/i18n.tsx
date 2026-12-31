/// <reference types="vite/client" />
import { createContext, useContext, useEffect, useState, useMemo } from "react";
import type { ReactNode } from "react";
import english from "./locales/en.json";

type Key = keyof typeof english;
type Pack = Partial<typeof english> & { languageName: string };
const modules = import.meta.glob<Pack>("./locales/*.json", { eager: true, import: "default" });
const packs = new Map(
  Object.entries(modules).map(([path, pack]) => [path.slice("./locales/".length, -5), pack]),
);
const storageKey = "noodle.locale";

export function resolveLocale(saved: string | null, languages: readonly string[]) {
  if (saved && packs.has(saved)) {
    return saved;
  }
  for (const tag of languages) {
    const locale = tag.toLowerCase();
    const exact = [...packs.keys()].find((code) => code.toLowerCase() === locale);
    if (exact) {
      return exact;
    }
    if (/^zh-(tw|hk|mo|hant)(-|$)/.test(locale)) {
      continue;
    }
    if (locale === "zh" || /^zh-(cn|sg|hans)(-|$)/.test(locale)) {
      return "zh-CN";
    }
    const [base] = locale.split("-");
    if (packs.has(base)) {
      return base;
    }
  }
  return "en";
}

function initialLocale() {
  let saved = null;
  try {
    saved = localStorage.getItem(storageKey);
  } catch {
    /* Storage may be blocked. */
  }
  return resolveLocale(saved, navigator.languages);
}

export function translator(pack: Pack) {
  return (key: Key) => pack[key] || english[key];
}

const LocaleContext = createContext({
  locale: "en",
  setLocale: (_code: string): void => undefined,
  t: translator(english),
});
export function LocaleProvider({ children }: { children: ReactNode }) {
  const [locale, select] = useState(initialLocale);
  useEffect(() => {
    document.documentElement.lang = locale;
  }, [locale]);
  const value = useMemo(() => {
    function setLocale(code: string) {
      if (!packs.has(code)) {
        return;
      }
      select(code);
      try {
        localStorage.setItem(storageKey, code);
      } catch {
        /* Keep the in-memory preference. */
      }
    }
    return { locale, setLocale, t: translator(packs.get(locale) ?? english) };
  }, [locale]);
  return <LocaleContext.Provider value={value}>{children}</LocaleContext.Provider>;
}

export function useLocale() {
  return useContext(LocaleContext);
}

export function LanguagePicker() {
  const { locale, setLocale, t } = useLocale();
  return (
    <label className="flex items-center justify-between px-5 py-3 text-xs text-text-secondary">
      {t("language")}
      <select
        className="bg-bg-depth text-text-primary border border-border-subtle px-2 py-1"
        value={locale}
        onChange={(e) => setLocale(e.target.value)}
      >
        {[...packs].map(([code, pack]) => (
          <option key={code} lang={code} value={code}>
            {pack.languageName}
          </option>
        ))}
      </select>
    </label>
  );
}

export function statusText(t: ReturnType<typeof translator>, value: string) {
  const key = `status.${value}`;
  return Object.hasOwn(english, key) ? t(key as Key) : value;
}

export function labelText(t: ReturnType<typeof translator>, value: string) {
  const key = `label.${value}`;
  return Object.hasOwn(english, key) ? t(key as Key) : value;
}
