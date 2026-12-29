import { expect, it } from "vitest";
import type { Download, Model, Snapshot } from "@backend";
import { overview } from "../overview";

function revision(id: string, commit: string, complete = true): Snapshot {
  return { id, commit, complete, verified: complete, bytes: 10, reclaim: 10, offline: false };
}

function download(id: string): Download {
  return { id, revision: "main", progress: 16, total: 24, problem: "", repair: false, needsRepair: false, recipeID: "", image: false };
}

it("shows one row per repository, including transfers before the first cache scan", () => {
  const rows = overview({
    revisions: [revision("a", "one", false), revision("b", "one"), revision("b", "two")],
    models: [{ id: "b", commit: "two", name: "Default", status: "Unloaded" } as Model],
    downloads: [download("a"), download("c")],
  });
  expect(rows.map(r => [r.id, r.phase])).toEqual([["b", "Ready"], ["a", "Downloading"], ["c", "Downloading"]]);
  expect(rows[0].revision?.commit).toBe("two");
  expect(rows[1].download?.progress).toBe(16);
  expect(rows[2].revision).toBeUndefined();
});

it("keeps a running configuration visible during a download of another revision", () => {
  const running = { id: "a", commit: "one", name: "Default", status: "Running" } as Model;
  const rows = overview({
    revisions: [revision("a", "two"), revision("a", "one")],
    models: [running],
    downloads: [download("a")],
  });
  expect(rows).toHaveLength(1);
  expect(rows[0]).toMatchObject({ phase: "Running", model: running, revision: { commit: "one" }, download: { revision: "main" } });
});

it("distinguishes a failed download, a missing revision and a cache without a configuration", () => {
  const rows = overview({
    revisions: [revision("b", "one")],
    models: [{ id: "c", commit: "one", name: "Default", status: "Unloaded" } as Model],
    downloads: [{ ...download("a"), problem: "Interrupted" }],
  });
  expect(rows.map(r => r.phase)).toEqual(["Failed", "Needs configuration", "Missing"]);
});
