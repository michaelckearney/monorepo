import { computed, effectScope, ref, type ComputedRef, type Ref } from "vue";
import { Preferences } from "@backend";
import { panelOf, savePanel, type Panel } from "@ui/panels";
import { openSettings as openFrameworkSettings, settingsOpen } from "@ui/settings";

export type Kind = "service" | "dashboard";

/**
 * What the middle of the window shows. A document's id 0 is a new, unsaved
 * one, which is always shown in the editor. null shows the dashboard you
 * last opened, or your first.
 */
export type Place = { kind: Kind; id: number; editing: boolean } | { kind: "services" };

// One window, so one place: every component shares it.
export const place = ref<Place | null>(null);

/**
 * What the window shows in dev mode, as chosen in the developer bar: Harbor
 * itself, or a developer tool. Harbor keeps its place underneath, so going
 * back finds it as it was.
 */
export type DevView = "harbor" | "tools" | "benchmarks" | "components";
export const devView = ref<DevView>("harbor");

export function open(kind: Kind, id: number, editing = false) {
  place.value = { kind, id, editing: editing || id === 0 };
  if (kind === "dashboard" && id !== 0 && !editing) {
    void Preferences.OpenedDashboard(id);
  }
}

export function openServices() {
  place.value = { kind: "services" };
}

/** A part of Settings: Harbor's own, or the framework's Appearance and Connections. */
export type SettingsSection = "providers" | "logins" | "mcp" | "appearance" | "connections";

/**
 * The part of Settings open over the window, or null when Settings is closed.
 * Settings is the framework's (@ui/settings); it opens over the place, which
 * stays as it was underneath.
 */
export const settings = settingsOpen as Ref<SettingsSection | null>;

export function openSettings(section: SettingsSection = "providers") {
  openFrameworkSettings(section);
}

export function close() {
  place.value = null;
}

/** The chat in the agent's panel. "" is a new chat, saved when you send its first message. */
export const chat = ref("");

/** A side panel of the window, which you resize by dragging its inner edge. */
export type Side = "sidebar" | "agent";

/** How wide each side panel starts. The desktop app keeps them as you leave them. */
export const defaultPanels: Record<Side, Panel> = {
  sidebar: { width: 240, collapsed: false },
  agent: { width: 384, collapsed: false },
};

/** A side panel, as you left it. */
export function sidePanel(side: Side): Panel {
  return panelOf(side, defaultPanels[side]);
}

/** Opens a side panel collapsed to its strip, at the width it had. */
export function expand(side: Side) {
  const panel = sidePanel(side);
  if (panel.collapsed) {
    void savePanel(side, { ...panel, collapsed: false });
  }
}

/** A message put in a new chat's box for you to send, as askAgent leaves it. */
export const prefill = ref("");

/** Starts a new chat with text in its box, unsent: you read it, and send it. */
export function askAgent(text: string) {
  prefill.value = text;
  openChat();
}

/** Shows a chat in the agent's panel, and opens the panel if it is collapsed. */
export function openChat(id = "") {
  chat.value = id;
  expand("agent");
}
