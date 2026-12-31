import { render, screen, fireEvent } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { LanguagePicker, LocaleProvider, resolveLocale, translator, statusText } from "./i18n";
import en from "./locales/en.json";
import zh from "./locales/zh-CN.json";

afterEach(() => {
  vi.restoreAllMocks();
  localStorage.removeItem("noodle.locale");
  document.documentElement.lang = "en";
});

it("prefers saved choices, then matching browser languages, then English", () => {
  expect(resolveLocale("en", ["zh-CN"])).toBe("en");
  expect(resolveLocale("missing", ["fr", "zh-Hans-CN"])).toBe("zh-CN");
  expect(resolveLocale(null, ["zh-SG"])).toBe("zh-CN");
  expect(resolveLocale(null, ["en-US", "zh"])).toBe("en");
  expect(resolveLocale(null, ["zh-Hant", "ja"])).toBe("en");
});

it("keeps the shipped Chinese catalog in sync and falls back per key", () => {
  expect(Object.keys(zh).toSorted()).toEqual(Object.keys(en).toSorted());
  const t = translator({ languageName: "Example", dashboard: "Panel" });
  expect(t("dashboard")).toBe("Panel");
  expect(t("reviews")).toBe("Reviews");
  expect(statusText(t, "unknown")).toBe("unknown");
});

it("changes the document language and restores the preference on remount", () => {
  localStorage.setItem("noodle.locale", "en");
  const ui = (
    <LocaleProvider>
      <LanguagePicker />
    </LocaleProvider>
  );
  const view = render(ui);
  fireEvent.change(screen.getByRole("combobox", { name: "Language" }), {
    target: { value: "zh-CN" },
  });
  expect(document.documentElement.lang).toBe("zh-CN");
  view.unmount();
  render(ui);
  expect(screen.getByRole("combobox", { name: "语言" })).toHaveValue("zh-CN");
});

it("can switch even if storage is unavailable", () => {
  vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
    throw new Error("blocked");
  });
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new Error("blocked");
  });
  render(
    <LocaleProvider>
      <LanguagePicker />
    </LocaleProvider>,
  );
  fireEvent.change(screen.getByRole("combobox"), { target: { value: "zh-CN" } });
  expect(screen.getByRole("combobox")).toHaveValue("zh-CN");
});
