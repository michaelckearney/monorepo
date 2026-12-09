import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import DetailPanel from "../DetailPanel.vue";
import type { Project, Task } from "@/types";

vi.mock("@backend", () => ({
  Harness: {
    Item: vi.fn(async () => ({
      issue: { number: 91, url: "", title: "t", body: "", state: "open", user: "u", time: "", labels: [] },
      pr: { number: 92, url: "", title: "t", body: "", state: "open", draft: false, user: "u", time: "", branch: "b", ci: "", reviews: [], files: [] },
      timeline: [],
    })),
    Asset: vi.fn(async () => ""),
    RunPlan: vi.fn(),
  },
}));
vi.mock("@desktop", () => ({ hasFeature: vi.fn(async () => true), feature: vi.fn() }));

const task = (): Task => ({ id: "item-91", kind: "item", band: "waiting", title: "t", num: 91, pr: 92, branch: "b", projects: ["harbor"] }) as Task;
const projects = (): Project[] => [{ name: "harbor", modes: ["prod", "dev"] }];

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
});
