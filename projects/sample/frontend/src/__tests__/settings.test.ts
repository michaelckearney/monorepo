// The framework's Settings, as every app has it, here in the sample: opened
// from the desktop app's menu or on ⌘,, with Appearance, which the desktop
// app keeps, and Connections, which asks the desktop app for its servers.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";

// The desktop app, behind the bridge: what it keeps, and what it was asked.
const shell = vi.hoisted(() => ({
  inDesktop: true,
  appearance: { theme: "", mode: "system", themes: [] as { name: string; light: object; dark: object }[] },
  servers: [
    { id: "local", name: "This computer" },
    { id: "h1", name: "Home server", url: "https://home.example" },
  ],
  shown: "local",
  asked: [] as Record<string, unknown>[],
  events: new Map<string, (data: unknown) => void>(),
}));

vi.mock("@wailsio/runtime", () => ({
  // No server: useLive watches nothing, and the list stays empty.
  captureCall: () => null,
  client: "test",
  Events: { On: () => () => {} },
  Call: { ByName: async () => null },
  onReconnect: () => () => {},
  inShell: true,
  hasCapability: async (cap: string) => shell.inDesktop && ["appearance", "servers"].includes(cap),
  onShell: (name: string, fn: (data: unknown) => void) => {
    shell.events.set(name, fn);
    return () => {};
  },
  bridge: async (cap: string, args: Record<string, unknown>) => {
    shell.asked.push({ cap, ...args });
    if (cap === "appearance") {
      if (args.op === "use") shell.appearance = { ...shell.appearance, theme: String(args.name) };
      if (args.op === "mode") shell.appearance = { ...shell.appearance, mode: String(args.mode) };
      if (args.op === "save") {
        const t = args.theme as { name: string; light: object; dark: object };
        shell.appearance = { ...shell.appearance, themes: [...shell.appearance.themes, t], theme: t.name };
      }
      return shell.appearance;
    }
    if (args.op === "select") shell.shown = String(args.id);
    if (args.op === "remove") shell.servers = shell.servers.filter((s) => s.id !== args.id);
    return { servers: shell.servers, shown: shell.shown };
  },
}));

// jsdom has no matchMedia; the system is light.
vi.hoisted(() => {
  window.matchMedia = ((q: string) => ({ matches: false, media: q, addEventListener: () => {}, removeEventListener: () => {} })) as unknown as typeof window.matchMedia;
});

vi.mock("@backend", () => ({
  Todos: { List: vi.fn(async () => []), Add: vi.fn(), Toggle: vi.fn(), Remove: vi.fn() },
}));

import App from "../App.vue";
import { settingsOpen } from "@ui/settings";

enableAutoUnmount(afterEach);

beforeEach(() => {
  settingsOpen.value = null;
  shell.asked = [];
});

const mountApp = () => mount(App, { attachTo: document.body });
const dialog = () => document.querySelector('[role="dialog"]') as HTMLElement | null;
const button = (root: ParentNode, name: string) =>
  [...root.querySelectorAll("button")].find((b) => b.textContent?.trim() === name || b.getAttribute("aria-label") === name)!;
const section = async (name: string) => {
  button(dialog()!.querySelector("nav")!, name).click();
  await flushPromises();
  return dialog()!.querySelector(`section[aria-label="${name}"]`) as HTMLElement;
};

describe("Settings", () => {
  it("opens from the desktop app's menu and on ⌘,, with Appearance and Connections", async () => {
    mountApp();
    await flushPromises();
    expect(dialog()).toBeNull();
    shell.events.get("settings")!(null);
    await flushPromises();
    expect([...dialog()!.querySelectorAll("nav button")].map((b) => b.textContent?.trim())).toEqual(["Appearance", "Connections"]);
    button(dialog()!, "Close").click();
    await flushPromises();
    expect(dialog()).toBeNull();

    window.dispatchEvent(new KeyboardEvent("keydown", { key: ",", metaKey: true }));
    await flushPromises();
    expect(dialog()?.querySelector('section[aria-label="Appearance"]')).not.toBeNull();
  });

  it("keeps the theme and mode in the desktop app, and wears them", async () => {
    mountApp();
    settingsOpen.value = "appearance";
    await flushPromises();
    const pane = dialog()!.querySelector('section[aria-label="Appearance"]')!;
    button(pane, "Nord").click();
    await flushPromises();
    expect(shell.asked).toContainEqual({ cap: "appearance", op: "use", name: "Nord" });
    expect(document.documentElement.style.getPropertyValue("--primary")).toBe("#5e81ac");
    button(pane, "Dark").click();
    await flushPromises();
    expect(shell.asked).toContainEqual({ cap: "appearance", op: "mode", mode: "dark" });
    expect(document.documentElement.classList.contains("dark")).toBe(true);
    expect(pane.textContent).not.toContain("until you reload");
  });

  it("lists the servers, and asks the desktop app to switch and remove them", async () => {
    mountApp();
    settingsOpen.value = "connections";
    await flushPromises();
    const pane = dialog()!.querySelector('section[aria-label="Connections"]')!;
    expect(pane.querySelector(".address")!.textContent).toBe(location.origin);
    // Each server: its name, and what its row offers.
    const rows = () =>
      [...pane.querySelectorAll('[aria-label="Servers"] li')].map((li) =>
        [li.querySelector(".font-medium")!.textContent, ...[...li.querySelectorAll("button, .text-small")].map((e) => e.textContent?.trim())].join(" "),
      );
    expect(rows()).toEqual(["This computer Connected", "Home server https://home.example Switch Edit Remove"]);

    button(pane, "Edit Home server").click();
    await flushPromises();
    expect(shell.asked).toContainEqual({ cap: "servers", op: "edit", id: "h1" });

    button(pane, "Switch to Home server").click();
    await flushPromises();
    expect(shell.asked).toContainEqual({ cap: "servers", op: "select", id: "h1" });
    expect(rows()).toEqual(["This computer Switch", "Home server https://home.example Connected Edit Remove"]);

    button(pane, "Remove Home server").click();
    await flushPromises();
    expect(shell.asked).toContainEqual({ cap: "servers", op: "remove", id: "h1" });
    expect(rows()).toEqual(["This computer Switch"]);
  });
});
