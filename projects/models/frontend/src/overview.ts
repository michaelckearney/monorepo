import type { Download, Model, Snapshot, State } from "@backend";

export const pending = (m: Model) => !["Running", "Unloaded"].includes(m.status);
export const status = (s: Snapshot) => s.verified ? "Verified" : s.complete ? "External cache" : s.bytes ? "Incomplete" : "Missing";

export function overview(state: Pick<State, "models" | "revisions" | "downloads">) {
  const rows = new Map<string, { id: string; revisions: Snapshot[]; configs: Model[]; download?: Download }>();
  function group(id: string) {
    let row = rows.get(id);
    if (!row) {
      row = { id, revisions: [], configs: [] };
      rows.set(id, row);
    }
    return row;
  }
  for (const s of state.revisions ?? []) group(s.id).revisions.push(s);
  for (const m of state.models ?? []) {
    const row = group(m.id);
    row.configs.push(m);
    if (!row.revisions.some(s => s.commit === m.commit)) {
      row.revisions.push({ id: m.id, commit: m.commit, bytes: 0, reclaim: 0, offline: false, complete: false, verified: false });
    }
  }
  for (const d of state.downloads ?? []) group(d.id).download = d;

  return [...rows.values()].map(row => {
    const { configs, revisions, download } = row;
    configs.sort((a, b) => a.name.localeCompare(b.name) || a.key.localeCompare(b.key));
    const running = configs.filter(m => m.status === "Running");
    const ready = configs.filter(m => revisions.some(s => s.commit === m.commit && s.complete));
    const model = running.find(m => m.enabled) ?? running[0] ?? configs.find(pending) ?? ready.find(m => m.enabled) ?? ready[0];
    const revision: Snapshot | undefined = revisions.find(s => s.commit === model?.commit) ?? revisions.find(s => s.verified) ??
      revisions.find(s => s.complete) ?? revisions[0];
    let phase = "Ready";
    if (running.length) phase = "Running";
    else if (model && pending(model)) phase = model.status;
    else if (download?.problem) phase = "Failed";
    else if (download) phase = download.repair ? "Repairing" : "Downloading";
    else if (!model && revision) phase = revision.complete ? "Needs configuration" : status(revision);
    return { ...row, running, ready, model, revision, phase };
  }).sort((a, b) => rank(a.phase) - rank(b.phase) || a.id.localeCompare(b.id));
}

function rank(phase: string) {
  if (phase === "Running") return 0;
  if (phase === "Ready") return 1;
  if (phase === "Downloading" || phase === "Repairing") return 2;
  return 3;
}

export type ModelRow = ReturnType<typeof overview>[number];
