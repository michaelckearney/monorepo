// Harbor's themes, from before the desktop app kept them, go to the desktop
// app, which takes them only if it kept none of its own; then Harbor forgets
// them.
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Preferences } from "@backend";
import { handOverThemes } from "../themes";
import { current, mode } from "@ui/appearance";

const asked = vi.hoisted(() => [] as Record<string, unknown>[]);

vi.mock("@wailsio/runtime", () => ({
  hasCapability: async (cap: string) => cap === "appearance",
  bridge: async (_cap: string, args: { op: string; from?: object }) => {
    asked.push(args);
    return args.op === "adopt" ? args.from : { theme: "", mode: "system", themes: [] };
  },
  onShell: () => () => {},
}));

vi.mock("@backend", () => ({
  Preferences: {
    OldThemes: vi.fn(async () => ({ theme: "", mode: "", themes: null })),
    ForgetThemes: vi.fn(async () => {}),
  },
}));

window.matchMedia = vi.fn(() => ({ matches: false, addEventListener() {} })) as unknown as typeof window.matchMedia;

beforeEach(() => {
  vi.clearAllMocks();
  asked.length = 0;
});

describe("handing over the themes", () => {
  it("does nothing when Harbor kept none", async () => {
    await handOverThemes();
    expect(asked.some((a) => a.op === "adopt")).toBe(false);
    expect(Preferences.ForgetThemes).not.toHaveBeenCalled();
  });

  it("gives them to the desktop app, then forgets them", async () => {
    const old = { theme: "Mine", mode: "dark", themes: [{ name: "Mine", light: { primary: "red" }, dark: { primary: "pink" } }] };
    vi.mocked(Preferences.OldThemes).mockResolvedValueOnce(old);
    await handOverThemes();
    expect(asked).toContainEqual({ op: "adopt", from: old });
    expect(Preferences.ForgetThemes).toHaveBeenCalled();
    expect(current.value.name).toBe("Mine");
    expect(mode.value).toBe("dark");
  });
});
