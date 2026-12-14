import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import type { TranscriptSteps } from "@ui/transcript";
import Transcript from "@ui/components/Transcript.vue";
import { historyDays, turnItems, type Detail, type Hist, type Turn } from "@/history";

// Local times, so the days and clocks do not depend on the time zone.
const at = (d: number, h: number, m: number) => new Date(2026, 11, d, h, m).toISOString();
const now = new Date(2026, 11, 13, 20, 0);
const session = (result: string): Detail => ({ session: "s1", bot: "implementer", label: "", agent: "claude", provider: 3, result, turns: [] });

const hist: Hist[] = [
  { time: at(11, 9, 5), actor: "you", text: "Add dates to **History**", said: true },
  { time: at(11, 9, 6), actor: "chat", text: "On it.\n\n- one\n- two", said: true },
  { time: at(12, 19, 49), actor: "chat", text: "opened #7 Dates, from your ask" },
  { time: at(12, 19, 49), actor: "cp", text: "draft PR #8 for #7" },
  { time: at(12, 19, 50), actor: "impl", text: "session on claude: ok", detail: session("ok") },
  { time: at(13, 17, 6), actor: "ci", text: "CI passed on #8" },
  { time: at(13, 17, 7), actor: "cp", text: "CI passed on #8, so review is requested from you" },
  { time: at(13, 17, 10), actor: "impl", text: "Done: see the PR.", said: true },
  { time: at(13, 17, 30), actor: "impl", text: "session on claude: the agent stopped", detail: session("the agent stopped") },
];

describe("historyDays", () => {
  const { days, details } = historyDays(hist, now);

  it("breaks at each new day, oldest first, and names today and yesterday", () => {
    expect(days.map((d) => d.label)).toEqual([expect.stringContaining("11"), "Yesterday", "Today"]);
  });

  it("makes the owner's words theirs and the bots' the agent's, with who and when", () => {
    expect(days[0].items).toEqual([
      { kind: "you", key: "h0", text: "Add dates to **History**", time: "09:05", actor: "you" },
      { kind: "agent", key: "h1", text: "On it.\n\n- one\n- two", time: "09:06", actor: "chat" },
    ]);
  });

  it("folds everything else into runs of steps, each with who and when, and a line saying what they did", () => {
    const run = days[1].items[0] as TranscriptSteps;
    expect(days[1].items).toHaveLength(1);
    expect(run.summary).toBe("opened #7 Dates, draft PR #8 for #7, session on claude · 3 steps");
    expect(run.steps.map((s) => [s.actor, s.time, s.text, s.opens])).toEqual([
      ["chat", "19:49", "opened #7 Dates, from your ask", false],
      ["control plane", "19:49", "draft PR #8 for #7", false],
      ["implementer", "19:50", "session on claude", true],
    ]);
    expect(details.get("h4")?.session).toBe("s1");
  });

  it("starts a new run after words, and shows a session that went wrong", () => {
    expect(days[2].items.map((i) => i.kind)).toEqual(["steps", "agent", "steps"]);
    expect((days[2].items[0] as TranscriptSteps).summary).toBe("CI passed on #8 · 2 steps");
    const failed = (days[2].items[2] as TranscriptSteps).steps[0];
    expect([failed.state, failed.tone]).toEqual(["the agent stopped", "destructive"]);
  });
});

describe("turnItems", () => {
  const t = (role: string, rest: Partial<Turn> = {}): Turn => ({ role, time: new Date(2026, 11, 13, 10, 1).toISOString(), ...rest });

  it("shows what it was told, its words, and runs of tools with what each answered", () => {
    const { items, tools } = turnItems([
      t("user", { text: "Do the item" }),
      t("agent", { text: "Looking **now**." }),
      t("agent", { tool: "Bash", input: '{"command":"go test ./...\\necho done"}' }),
      t("tool", { output: "ok" }),
      t("agent", { tool: "Read", input: '{"file_path":"a.go"}' }),
      t("tool", { output: "package a" }),
      t("agent", { text: "Done." }),
    ]);
    expect(items.map((i) => i.kind)).toEqual(["you", "agent", "steps", "agent"]);
    expect(items[1]).toMatchObject({ text: "Looking **now**.", time: "10:01" });
    const run = items[2] as TranscriptSteps;
    expect(run.summary).toBe("Bash, Read · 2 steps");
    expect(run.steps.map((s) => s.text)).toEqual(["Bash go test ./...", "Read a.go"]);
    expect(tools.get(run.steps[0].key)).toEqual({ input: '{\n  "command": "go test ./...\\necho done"\n}', output: "ok" });
    expect(tools.get(run.steps[1].key)?.output).toBe("package a");
  });

  it("says what each agent's tools did: Codex's and OpenCode's too", () => {
    const { items, tools } = turnItems([
      t("agent", { tool: "exec_command", input: '{"cmd":"go test ./...","workdir":"/work"}' }),
      t("tool", { output: "ok" }),
      t("agent", { tool: "shell", input: '{"command":["bash","-lc","ls -la"],"workdir":"/work"}' }),
      t("agent", { tool: "apply_patch", input: "*** Begin Patch\n*** Update File: a.go\n" }),
      t("agent", { tool: "read", input: '{"filePath":"/work/a.go"}' }),
    ]);
    const run = items[0] as TranscriptSteps;
    expect(run.steps.map((s) => s.text)).toEqual(["exec_command go test ./...", "shell ls -la", "apply_patch *** Begin Patch", "read /work/a.go"]);
    expect(tools.get(run.steps[0].key)?.output).toBe("ok");
    expect(tools.get(run.steps[2].key)?.input).toBe("*** Begin Patch\n*** Update File: a.go\n");
  });

  it("leaves out a time the agent did not record", () => {
    const { items } = turnItems([{ role: "agent", text: "hi", time: "0001-01-01T00:00:00Z" }]);
    expect(items[0]).toMatchObject({ kind: "agent", time: undefined });
  });
});

describe("Transcript", () => {
  it("shows who and when for each message and step it is given them for", () => {
    const w = mount(Transcript, { props: { items: historyDays(hist, now).days[2].items } });
    expect(w.findAll(".message .when span").map((e) => e.text())).toEqual(["implementer", "17:10"]);
    expect(w.findAll(".step .actor").map((e) => e.text())).toEqual(["CI", "control plane", "implementer"]);
    expect(w.findAll(".step .time").map((e) => e.text())).toEqual(["17:06", "17:07", "17:30"]);
    expect(w.findAll(".steps > summary > .time").map((e) => e.text())).toEqual(["17:06", "17:30"]);
  });

  it("looks as it did without them", () => {
    const w = mount(Transcript, {
      props: {
        items: [
          { kind: "you", key: "a", text: "hi" },
          { kind: "agent", key: "b", text: "hello" },
          { kind: "steps", key: "c", summary: "Ran 1 step", attention: false, open: false, steps: [{ key: "d", text: "x", state: "", tone: "muted", opens: false, open: false, attention: false }] },
        ],
      },
    });
    expect(w.find(".when").exists()).toBe(false);
    expect(w.find(".actor").exists()).toBe(false);
    expect(w.find(".time").exists()).toBe(false);
    expect(w.findAll(".contents")).toHaveLength(2);
  });
});
