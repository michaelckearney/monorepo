import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import DetailPanel from "../DetailPanel.vue";
import { feature, hasFeature } from "@desktop";
import type { Project, Task } from "@/types";

vi.mock("@backend", () => ({
  Harness: {
    Item: vi.fn(async () => ({
      issue: { number: 91, url: "", title: "t", body: "", state: "open", user: "u", time: "", labels: [] },
      pr: { number: 92, url: "", title: "t", body: "", state: "open", draft: false, user: "u", time: "", branch: "b", ci: "", reviews: [], files: [] },
      timeline: [],
    })),
    Asset: vi.fn(async () => ""),
    RunPlan: vi.fn(async () => ({ command: "run" })),
  },
}));
vi.mock("@desktop", async () => {
  const { shallowRef } = await import("vue");
  // A live function's first result, as the server would send it.
  const useLive = (fn: () => PromiseLike<unknown> | null, initial: unknown) => {
    const r = shallowRef(initial);
    void fn()?.then((v) => (r.value = v));
    return r;
  };
  return { hasFeature: vi.fn(async () => true), feature: vi.fn(), useLive };
});

const task = (): Task => ({ id: "item-91", kind: "item", band: "waiting", title: "t", num: 91, pr: 92, branch: "b", projects: ["harbor"] }) as Task;
const projects = (): Project[] => [{ name: "harbor", modes: ["prod", "dev"], released: true }];
const runOut = { id: "r1", now: "running…", output: "building the app", done: false, result: "" };

beforeEach(() => {
  vi.mocked(hasFeature).mockReset().mockResolvedValue(true);
  vi.mocked(feature).mockReset();
});

describe("running a branch", () => {
  it("keeps the mode you picked as the harness's state refreshes", async () => {
    const w = mount(DetailPanel, { props: { task: task(), projects: projects(), tab: "pr" } });
    await flushPromises();
    const mode = () => w.findAll("select")[1].element as HTMLSelectElement;
    await w.findAll("select")[1].setValue("dev");
    expect(mode().value).toBe("dev");

    // A refresh: the same item and projects, as new objects.
    await w.setProps({ task: task(), projects: projects() });
    await flushPromises();
    expect(mode().value).toBe("dev");

    // Another item starts again from the first mode.
    await w.setProps({ task: { ...task(), id: "item-93", num: 93 } });
    await flushPromises();
    expect(mode().value).toBe("prod");
  });

  it("sits above the tabs, not in the PR tab", async () => {
    const w = mount(DetailPanel, { props: { task: task(), projects: projects(), tab: "issue" } });
    await flushPromises();
    // Visible without opening the PR tab, and between the Now line and the tabs.
    expect(w.findAll("select")).toHaveLength(2);
    expect(w.findAll("button").some((b) => b.text() === "Run")).toBe(true);
    const above = [...w.element.querySelectorAll(".dnow, .runbar, .tabs")].map((n) => n.className.split(" ")[0]);
    expect(above).toEqual(["dnow", "runbar", "tabs"]);

    // The PR tab itself no longer holds them.
    await w.setProps({ tab: "pr" });
    await flushPromises();
    expect(w.find(".tabbody .runbar").exists()).toBe(false);
    expect(w.find(".tabbody .rout").exists()).toBe(false);
    expect(w.find(".runbar").exists()).toBe(true);
  });

  it("notes the desktop app above the tabs when the app can't run branches", async () => {
    vi.mocked(hasFeature).mockResolvedValueOnce(false);
    const w = mount(DetailPanel, { props: { task: task(), projects: projects(), tab: "issue" } });
    await flushPromises();
    expect(w.find(".runbar").exists()).toBe(false);
    expect(w.text()).toContain("Open this in the Harness desktop app");
  });

  it("opens a Logs tab on Run and shows the output there", async () => {
    vi.mocked(feature).mockImplementation(async (name: string) => (name === "runBranch" ? { ...runOut } : { ...runOut, done: true, result: "ok" }));
    vi.useFakeTimers();
    const w = mount(DetailPanel, { props: { task: task(), projects: projects(), tab: "pr" } });
    await flushPromises();
    expect(w.findAll('[role="tab"]').map((b) => b.text())).toEqual(["Issue", "PR", "Prompt", "History"]);

    await w.findAll("button").find((b) => b.text() === "Run")!.trigger("click");
    await flushPromises();
    expect(w.emitted("update:tab")?.[0]).toEqual(["logs"]);
    expect(w.findAll('[role="tab"]').map((b) => b.text())).toEqual(["Issue", "PR", "Prompt", "History", "Logs"]);

    // The parent keeps the picked tab, as App.vue's v-model does.
    await w.setProps({ tab: "logs" });
    await flushPromises();
    expect(w.find(".tabbody .rout").text()).toContain("building the app");
    expect(w.find('[role="tab"][aria-selected="true"]').text()).toBe("Logs");

    // The run ends: the tab stays and keeps the output.
    await vi.advanceTimersByTimeAsync(700);
    await flushPromises();
    vi.useRealTimers();
    expect(w.findAll('[role="tab"]').map((b) => b.text())).toEqual(["Issue", "PR", "Prompt", "History", "Logs"]);
    expect(w.find(".rs").text()).toBe("ok");
    expect(w.find(".tabbody .rout").text()).toContain("building the app");
  });

  it("closes the Logs tab on another item, opening the issue in its place", async () => {
    vi.mocked(feature).mockImplementation(async () => ({ ...runOut }));
    vi.useFakeTimers();
    const w = mount(DetailPanel, { props: { task: task(), projects: projects(), tab: "logs" } });
    await flushPromises();
    await w.findAll("button").find((b) => b.text() === "Run")!.trigger("click");
    await flushPromises();
    expect(w.findAll('[role="tab"]').map((b) => b.text())).toContain("Logs");

    await w.setProps({ task: { ...task(), id: "item-93", num: 93 } });
    await flushPromises();
    vi.useRealTimers();
    expect(w.findAll('[role="tab"]').map((b) => b.text())).toEqual(["Issue", "PR", "Prompt", "History"]);
    // Not a blank body: the issue tab shows.
    expect(w.find(".tabbody .state").exists()).toBe(true);
  });
});

describe("History sessions", () => {
  it.each([
    ["impl", "implementer", "claude-code", "Read", "file_path"],
    ["impl", "implementer", "codex", "view_image", "path"],
    ["coord", "coordinator", "opencode", "read", "filePath"],
  ])("opens a %s session on %s (%s) down to its tool result", async (actor, bot, agent, tool, field) => {
    const time = "2026-12-24T10:00:00Z";
    const path = "layout.png";
    const detail = {
      session: "s1", bot, agent, label: "Review layout", provider: 2, result: "ok",
      prompt: "Check the layout.",
      calls: [["comment", "Posted feedback"]],
      turns: [
        { time, role: "agent", tool, input: JSON.stringify({ [field]: path }) },
        { time, role: "tool", output: "Loaded layout.png" },
        { time, role: "agent", text: "**Checked** the layout." },
      ],
    };
    const item = { ...task(), hist: [{ time, actor, text: "session finished", detail }] };
    const w = mount(DetailPanel, { props: { task: item, projects: projects(), tab: "history" } });
    await flushPromises();

    const open = async (selector: string) => {
      const details = w.get(selector);
      expect(details.attributes("open")).toBeUndefined();
      await details.get("summary").trigger("click");
      expect(details.attributes("open")).toBeDefined();
      return details;
    };
    await open(".hist .steps");
    const session = await open(".hist .step");
    expect(session.get(".actor").text()).toBe(bot);
    expect(session.get(".what").text()).toBe("session on " + agent);
    const prompt = await open(".session > details");
    expect(prompt.get("pre").text()).toBe(detail.prompt);
    expect(session.get(".calls").text()).toContain("comment Posted feedback");
    expect(session.get(".turns strong").text()).toBe("Checked");
    await open(".turns .steps");
    const call = await open(".turns .step");
    expect(call.get(".what").text()).toBe(tool + " " + path);
    const [input, output] = call.findAll("pre");
    expect(JSON.parse(input.text())).toEqual({ [field]: path });
    expect(output.text()).toBe("Loaded layout.png");
    w.unmount();
  });
});
