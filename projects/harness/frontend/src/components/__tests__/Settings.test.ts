import { beforeEach, describe, expect, it, vi } from "vitest";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { afterEach } from "vitest";
import { ref } from "vue";
import Settings from "../Settings.vue";
import { reloadLook } from "../../look";

const look = vi.hoisted(() => ({ mode: "system", theme: "", themes: [] as { name: string; tokens: string }[] }));
const servers = vi.hoisted(() => ({
  list: null as null | { servers: { id: string; name: string; url?: string }[]; shown: string },
  add: vi.fn(async (_address: string, _name: string) => {}),
  remove: vi.fn(async (_id: string) => {}),
  switchTo: vi.fn(async (_id: string) => {}),
}));

vi.mock("@backend", () => ({
  Preferences: {
    Look: vi.fn(async () => ({ ...look })),
    SetMode: vi.fn(async (m: string) => {
      look.mode = m;
    }),
    UseTheme: vi.fn(async (n: string) => {
      look.theme = n;
    }),
    DeleteTheme: vi.fn(async () => {}),
    SaveTheme: vi.fn(async () => {}),
  },
}));

vi.mock("@desktop", () => ({
  useServers: () => ({ list: ref(servers.list), add: servers.add, remove: servers.remove, switchTo: servers.switchTo }),
}));

const { Preferences } = await import("@backend");

enableAutoUnmount(afterEach);

beforeEach(() => {
  vi.clearAllMocks();
  look.mode = "system";
  look.theme = "";
  servers.list = null;
});

function open(section: string) {
  return mount(Settings, { props: { open: section, "onUpdate:open": () => {} } });
}

const sectionNames = (w: ReturnType<typeof open>) => w.findAll('[role="dialog"] nav button').map((b) => b.text());
const button = (w: ReturnType<typeof open>, text: string) => w.findAll("button").find((b) => b.text() === text)!;

describe("Settings", () => {
  it("has Appearance, and no Servers in a plain browser", async () => {
    const w = open("appearance");
    await flushPromises();
    expect(sectionNames(w)).toEqual(["Appearance"]);
  });

  it("chooses a theme and a mode, and the window wears them", async () => {
    const w = open("appearance");
    await flushPromises();
    const pane = w.get('section[aria-label="Appearance"]');
    await button(w, "Dark").trigger("click");
    await flushPromises();
    expect(Preferences.SetMode).toHaveBeenCalledWith("dark");
    await pane.findAll("button").find((b) => b.text() === "Nord")!.trigger("click");
    await flushPromises();
    expect(Preferences.UseTheme).toHaveBeenCalledWith("Nord");
    await reloadLook();
    await flushPromises();
    expect(w.get('section[aria-label="Appearance"] [aria-label="Theme colours"] h3').text()).toBe("Nord");
  });

  it("has the desktop app's servers, and asks it to add, switch and remove them", async () => {
    servers.list = {
      servers: [
        { id: "local", name: "This computer" },
        { id: "spark", name: "Spark", url: "https://spark.example" },
      ],
      shown: "spark",
    };
    const w = open("servers");
    await flushPromises();
    expect(sectionNames(w)).toEqual(["Appearance", "Servers"]);
    const pane = w.get('section[aria-label="Servers"]');
    expect(pane.findAll("li").map((li) => li.text())).toEqual([
      "This computerSwitch",
      "Sparkhttps://spark.exampleShowingRemove",
    ]);
    await pane.get('[aria-label="Switch to This computer"]').trigger("click");
    expect(servers.switchTo).toHaveBeenCalledWith("local");
    await pane.get('[aria-label="Remove Spark"]').trigger("click");
    expect(servers.remove).toHaveBeenCalledWith("spark");
    await pane.get('input[aria-label="Address"]').setValue("home.example");
    await pane.get("form").trigger("submit");
    await flushPromises();
    expect(servers.add).toHaveBeenCalledWith("home.example", "");
  });
});
