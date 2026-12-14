import { Preferences } from "@backend";
import { adoptThemes, type Appearance } from "@ui/appearance";

export { builtInThemes, colourVariables, complete, dark, parseThemeCSS } from "@ui/themes";
export type { Kind, Mode, Theme, Tokens, Variable } from "@ui/themes";

// The themes, and the one in use, are the desktop app's, which keeps them for
// every app and server: see @ui/appearance. Harbor kept them in its database
// before; it hands those to the desktop app, which takes them if it has kept
// none of its own yet, and then forgets them.

/** Hands the desktop app the themes Harbor kept, and forgets them once it has them. */
export async function handOverThemes() {
  const old = await Preferences.OldThemes();
  const themes = old.themes ?? [];
  if (!old.theme && !old.mode && themes.length === 0) {
    return;
  }
  if (await adoptThemes({ ...old, themes } as Appearance)) {
    await Preferences.ForgetThemes();
  }
}
