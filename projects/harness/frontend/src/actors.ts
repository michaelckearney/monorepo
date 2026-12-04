// Who did something: the names the app shows for each actor.
export const ACTORS: Record<string, string> = {
  you: "you",
  chat: "chat",
  disc: "discovery",
  impl: "implementer",
  coord: "coordinator",
  cp: "control plane",
  ci: "CI",
};

// The order rows start in: chat, the coordinator, your items, discovery's
// items, then discovery scans. The harness schedules in the same order.
export function rank(t: { kind: string; origin?: string }): number {
  if (t.kind === "chat") return 0;
  if (t.kind === "coord") return 1;
  if (t.kind === "item") return t.origin === "you" ? 2 : 3;
  return 4;
}

export const KIND_ACTOR: Record<string, string> = { chat: "chat", coord: "coord", disc: "disc", item: "impl" };
