import { computed, ref } from "vue";
import { Preferences } from "@backend";
import { applyTheme, builtInThemes, type Mode, type Theme, type Tokens } from "@ui/themes";

// The app's look: the built-in themes and those you add, the one in use, and
// whether the window is light, dark or the system's, which the backend keeps
// (Preferences). One copy for the whole app: Settings changes it, and the
// window wears it.

type Look = Awaited<ReturnType<typeof Preferences.Look>>;

const look = ref<Look>({ mode: "system", theme: "", themes: [] });

const themes = computed<Theme[]>(() => [
  ...builtInThemes,
  ...(look.value.themes ?? []).map((t) => ({ name: t.name, ...(JSON.parse(t.tokens) as { light: Tokens; dark: Tokens }), builtIn: false })),
]);
const current = computed(() => themes.value.find((t) => t.name === look.value.theme) ?? builtInThemes[0]);
const mode = computed(() => (look.value.mode || "system") as Mode);

/** Reads the look again from the backend. */
export async function reloadLook() {
  look.value = await Preferences.Look();
}

/** Does what Settings asks, then reads the look again. */
async function then(change: Promise<unknown>) {
  await change;
  await reloadLook();
}

/** The themes, the one in use and the mode, and what changes them. */
export function useLook() {
  return {
    themes,
    current,
    mode,
    setMode: (m: Mode) => then(Preferences.SetMode(m)),
    use: (name: string) => then(Preferences.UseTheme(name)),
    remove: (name: string) => then(Preferences.DeleteTheme(name)),
    save: (original: string, name: string, tokens: string) => then(Preferences.SaveTheme(original, name, tokens)),
  };
}

/** Keeps the window in the theme and mode you chose, or the editor's draft while you edit one. */
export function wearLook() {
  applyTheme(() => current.value, () => mode.value);
  void reloadLook().catch(() => {});
}
