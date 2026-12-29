import type { TranscriptItem, TranscriptStep, TranscriptSteps } from "@ui/transcript";
import { ACTORS } from "@/actors";
import type { Task } from "@/types";

// A task's history as transcripts, one for each day: the owner's words as
// theirs, the bots' as the agent's, and everything else in runs of steps,
// each with who did it and when. A session's step opens to its record,
// whose conversation is a transcript too.

export type Hist = NonNullable<Task["hist"]>[number];
export type Detail = NonNullable<Hist["detail"]>;
export type Turn = NonNullable<Detail["turns"]>[number];

export interface Day {
  key: string;
  /** "Today", "Yesterday", or the date. */
  label: string;
  items: TranscriptItem[];
}

const pad = (n: number) => String(n).padStart(2, "0");
/** The local day a time is on, as YYYY-MM-DD. */
const dayOf = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
/** A time as the app shows it, 15:04, local. */
export const clock = (d: Date) => `${pad(d.getHours())}:${pad(d.getMinutes())}`;

function dayLabel(d: Date, now: Date): string {
  const yesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1);
  if (dayOf(d) === dayOf(now)) return "Today";
  if (dayOf(d) === dayOf(yesterday)) return "Yesterday";
  return d.toLocaleDateString(undefined, {
    weekday: "long",
    day: "numeric",
    month: "long",
    ...(d.getFullYear() === now.getFullYear() ? {} : { year: "numeric" }),
  });
}

/** A step's words, short, for a run's line: "CI passed on #95, so review…" is "CI passed on #95". */
const short = (text: string) => text.split(/[:,]/)[0].trim();

/** A run's line: what its steps did, each once, and how many there were. */
function summary(steps: readonly TranscriptStep[]): string {
  const said = [...new Set(steps.map((s) => short(s.text)))].join(", ");
  return steps.length > 1 ? `${said} · ${steps.length} steps` : said;
}

/** A session's result beside its step: nothing when it went well. */
function result(d: Detail): Pick<TranscriptStep, "state" | "tone"> {
  if (d.result === "ok") return { state: "", tone: "muted" };
  if (d.result === "running") return { state: "running…", tone: "muted" };
  return { state: d.result, tone: "destructive" };
}

/**
 * The days of a history, oldest first, and each session step's record by
 * its key, for the transcript's step slot.
 */
export function historyDays(hist: readonly Hist[], now = new Date()): { days: Day[]; details: Map<string, Detail> } {
  const days: Day[] = [];
  const details = new Map<string, Detail>();
  let run: TranscriptSteps | null = null;
  hist.forEach((h, i) => {
    const at = new Date(h.time);
    const key = `h${i}`;
    const when = { time: clock(at), actor: ACTORS[h.actor] ?? h.actor };
    let day = days.at(-1);
    if (!day || day.key !== dayOf(at)) {
      day = { key: dayOf(at), label: dayLabel(at, now), items: [] };
      days.push(day);
      run = null;
    }
    if (h.said) {
      day.items.push({ kind: h.actor === "you" ? "you" : "agent", key, text: h.text, ...when });
      run = null;
      return;
    }
    if (h.detail) details.set(key, h.detail);
    const step: TranscriptStep = {
      key,
      text: h.detail ? `session on ${h.detail.agent}` : h.text,
      ...(h.detail ? result(h.detail) : { state: "", tone: "muted" }),
      opens: !!h.detail,
      open: false,
      attention: false,
      ...when,
    };
    if (!run) {
      run = { kind: "steps", key, summary: "", attention: false, open: false, steps: [] };
      day.items.push(run);
    }
    run.steps.push(step);
    run.summary = summary(run.steps);
  });
  return { days, details };
}

/** What a tool step was given and what it gave back, for the step slot. */
export interface ToolCall {
  input: string;
  output: string;
}

/**
 * The part of a tool's input that says what it did, such as a command or a
 * file, in each agent's words: Claude Code's command and file_path,
 * OpenCode's filePath, Codex's cmd, or its command as a list of words. A
 * tool given plain text, such as Codex's apply_patch, is its first line.
 */
function gist(input: string): string {
  let v: unknown;
  try {
    v = JSON.parse(input);
  } catch {
    return input.trim().split("\n")[0];
  }
  if (!v || typeof v !== "object") return String(v ?? "");
  const o = v as Record<string, unknown>;
  const said = (x: unknown) =>
    typeof x === "string" ? x : Array.isArray(x) && x.every((w) => typeof w === "string") ? (x.at(-1) ?? "") : undefined;
  const keys = ["cmd", "command", "file_path", "filePath", "path", "pattern", "url", "query", "description"];
  const first = keys.map((k) => said(o[k])).find((x) => x) ?? Object.values(o).find((x) => typeof x === "string") ?? "";
  return String(first).trim().split("\n")[0];
}

/** A JSON input, laid out to read. */
function pretty(input: string): string {
  try {
    return JSON.stringify(JSON.parse(input), null, 2);
  } catch {
    return input;
  }
}

/**
 * A session's conversation as a transcript: what it was told, its words, and
 * runs of the tools it called, each with what the tool answered.
 */
export function turnItems(turns: readonly Turn[]): { items: TranscriptItem[]; tools: Map<string, ToolCall> } {
  const items: TranscriptItem[] = [];
  const tools = new Map<string, ToolCall>();
  let run: TranscriptSteps | null = null;
  let last: ToolCall | null = null;
  turns.forEach((u, i) => {
    const key = `t${i}`;
    const at = new Date(u.time);
    // A turn without a time has Go's zero time.
    const time = at.getFullYear() > 1 ? clock(at) : undefined;
    if (u.role === "tool") {
      if (last) last.output = u.output ?? "";
      return;
    }
    if (u.tool) {
      last = { input: pretty(u.input ?? ""), output: "" };
      tools.set(key, last);
      const g = gist(u.input ?? "");
      const step: TranscriptStep = { key, text: g ? `${u.tool} ${g}` : u.tool, state: "", tone: "muted", opens: true, open: false, attention: false, time };
      if (!run) {
        run = { kind: "steps", key, summary: "", attention: false, open: false, steps: [] };
        items.push(run);
      }
      run.steps.push(step);
      const names = [...new Set(run.steps.map((s) => s.text.split(" ")[0]))].join(", ");
      run.summary = run.steps.length > 1 ? `${names} · ${run.steps.length} steps` : step.text;
      return;
    }
    run = null;
    if (!u.text) return;
    items.push(u.role === "user" ? { kind: "you", key, text: u.text, time, actor: "told" } : { kind: "agent", key, text: u.text, time });
  });
  return { items, tools };
}
