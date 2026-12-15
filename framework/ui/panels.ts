import { reactive } from "vue";
import { bridge, inShell } from "@wailsio/runtime";

/** How wide a side panel is, in pixels, and whether it is collapsed to a strip. */
export interface Panel {
  width: number;
  collapsed: boolean;
}

// The side panels as you left them, by name. The desktop app keeps them, so
// they are the same on every server; a plain browser keeps them itself.
const saved = reactive<Record<string, Panel>>({});
// Each panel's width before you change it, for the panel beside it to leave
// room for.
const initials = reactive<Record<string, Panel>>({});
const storageKey = "desktop:panels";
let loading: Promise<void> | null = null;

function load(): Promise<void> {
  loading ??= (async () => {
    try {
      const panels = inShell
        ? await bridge<Record<string, Panel>>("layout")
        : (JSON.parse(localStorage.getItem(storageKey) ?? "{}") as Record<string, Panel>);
      Object.assign(saved, panels ?? {});
    } catch (err) {
      console.error("loading the side panels:", err);
    }
  })();
  return loading;
}

/** The panel named name, as you left it, or initial. */
export function panelOf(name: string, initial: Panel): Panel {
  void load();
  initials[name] ??= initial;
  return saved[name] ?? initial;
}

/** The panel named name as you left it, if it is on the page. */
export function otherPanel(name: string | undefined): Panel {
  if (!name) {
    return { width: 0, collapsed: true };
  }
  return saved[name] ?? initials[name] ?? { width: 0, collapsed: true };
}

/** Keeps a panel as you left it. */
export async function savePanel(name: string, panel: Panel): Promise<void> {
  saved[name] = panel;
  if (inShell) {
    await bridge("layout", { name, panel });
  } else {
    localStorage.setItem(storageKey, JSON.stringify(saved));
  }
}
