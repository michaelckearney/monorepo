import { reactive } from "vue";
import { Harness } from "@backend";

// Images in issues and pull requests. The Git platform's own files, such
// as attached screenshots, need its token, which only the harness holds,
// so they come through it as data: URLs: so do the built-in platform's,
// harness:raw/<branch>/<path>. Any other image loads from where it is.
const loaded = reactive(new Map<string, string | null | undefined>());

/** What Markdown shows an image from: null while it loads, undefined to load it from its own src. */
export function image(src: string): string | null | undefined {
  if (!/^(https?:\/\/|harness:)/.test(src)) {
    return undefined;
  }
  if (!loaded.has(src)) {
    loaded.set(src, null);
    Harness.Asset(src)
      .then((url) => loaded.set(src, url || undefined))
      .catch(() => loaded.set(src, undefined));
  }
  return loaded.get(src);
}

/** A platform time as the app shows it: the time today, the day otherwise. */
export function when(t: string | undefined): string {
  if (!t) return "";
  const d = new Date(t);
  if (isNaN(d.getTime())) return t;
  const today = new Date().toDateString() === d.toDateString();
  return today
    ? d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })
    : d.toLocaleDateString([], { month: "short", day: "numeric" });
}
