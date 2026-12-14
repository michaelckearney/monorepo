import { computed, effectScope, ref } from "vue";
import { bridge, hasCapability } from "@wailsio/runtime";
import { applyTheme, builtInThemes, type Mode, type Theme, type Tokens } from "./themes";

// The theme and mode every app wears, which the desktop app keeps, not a
// server: your themes follow you from server to server, and a shared server
// doesn't collect everyone's. The page asks the desktop app for them through
// the bridge. A server opened in a plain browser, which has no desktop app,
// wears the default theme, and what you choose lasts until the page reloads.

/** A theme you added, as the desktop app keeps it. */
export interface SavedTheme {
  name: string;
  light: Tokens;
  dark: Tokens;
}

/** What the desktop app keeps: the theme in use ("" is the default), the mode, and your themes. */
export interface Appearance {
  theme: string;
  mode: Mode;
  themes: SavedTheme[];
}

const state = ref<Appearance>({ theme: "", mode: "system", themes: [] });

/** Whether the desktop app keeps the appearance: false in a plain browser, until it says so. */
export const kept = ref(false);

/** Every theme: the built-in ones, then yours. */
export const themes = computed<Theme[]>(() => [
  ...builtInThemes,
  ...state.value.themes.map((t) => ({ ...t, builtIn: false })),
]);

/** The theme in use. */
export const current = computed(() => themes.value.find((t) => t.name === state.value.theme) ?? builtInThemes[0]);

/** Whether the window is light, dark, or follows the system. */
export const mode = computed(() => state.value.mode);

let started: Promise<void> | null = null;

/**
 * Puts the window in the theme and mode you chose, from the desktop app, and
 * keeps it there. Settings starts it; calling it again does nothing more.
 */
export function startAppearance(): Promise<void> {
  started ??= (async () => {
    // Outside any component, so it lasts as long as the page does.
    effectScope(true).run(() => applyTheme(() => current.value, () => mode.value));
    if (await hasCapability("appearance")) {
      state.value = await bridge<Appearance>("appearance", { op: "get" });
      kept.value = true;
    }
  })();
  return started;
}

// change asks the desktop app for a change and takes what it answers; in a
// plain browser, it makes the change here, for this page only.
async function change(args: Record<string, unknown>, here: (a: Appearance) => Appearance): Promise<void> {
  await startAppearance();
  if (kept.value) {
    state.value = await bridge<Appearance>("appearance", args);
    return;
  }
  state.value = here(state.value);
}

export function setMode(m: Mode): Promise<void> {
  return change({ op: "mode", mode: m }, (a) => ({ ...a, mode: m }));
}

export function useTheme(name: string): Promise<void> {
  return change({ op: "use", name }, (a) => ({ ...a, theme: name }));
}

/** Saves a theme of yours, given its colours as JSON, and uses it. original is the theme it changes, or "". */
export function saveTheme(original: string, name: string, tokens: string): Promise<void> {
  const { light, dark } = JSON.parse(tokens) as { light: Tokens; dark: Tokens };
  const theme: SavedTheme = { name, light, dark };
  return change({ op: "save", original, theme }, (a) => {
    if (name !== original && a.themes.some((t) => t.name === name)) {
      throw new Error("A theme with this name exists.");
    }
    const i = original ? a.themes.findIndex((t) => t.name === original) : -1;
    const next = i >= 0 ? a.themes.map((t, j) => (j === i ? theme : t)) : [...a.themes, theme];
    return { ...a, themes: next, theme: name };
  });
}

export function removeTheme(name: string): Promise<void> {
  return change({ op: "remove", name }, (a) => ({
    ...a,
    themes: a.themes.filter((t) => t.name !== name),
    theme: a.theme === name ? "" : a.theme,
  }));
}

/**
 * Hands the desktop app the themes an app kept itself before the desktop app
 * kept them. It takes them only if it has never kept an appearance, and says
 * whether it is there to take them: the app forgets its own once it is.
 */
export async function adoptThemes(from: Appearance): Promise<boolean> {
  await startAppearance();
  if (!kept.value) {
    return false;
  }
  state.value = await bridge<Appearance>("appearance", { op: "adopt", from });
  return true;
}
