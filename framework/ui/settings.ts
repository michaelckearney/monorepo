import { ref, type InjectionKey } from "vue";
import { onShell } from "@wailsio/runtime";

/** What closes the SettingsDialog a SettingsPane is in. */
export const closeSettingsKey: InjectionKey<() => void> = Symbol("closeSettings");

/**
 * The section of Settings open over the window, or null when it is closed.
 * Settings is the framework's, the same in every app: the app's own sections,
 * then Appearance and Connections.
 */
export const settingsOpen = ref<string | null>(null);

/** Opens Settings at a section, or at its first. */
export function openSettings(section = "") {
  settingsOpen.value = section;
}

export function closeSettings() {
  settingsOpen.value = null;
}

let listening = false;

/**
 * Opens Settings as every app does: from Settings… in the desktop app's menu,
 * and on ⌘, (Ctrl+, elsewhere), which a plain browser has too. Settings
 * starts it.
 */
export function listenForSettings() {
  if (listening) {
    return;
  }
  listening = true;
  onShell("settings", () => openSettings());
  window.addEventListener("keydown", (e) => {
    if (e.key === "," && (e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey) {
      e.preventDefault();
      openSettings();
    }
  });
}
