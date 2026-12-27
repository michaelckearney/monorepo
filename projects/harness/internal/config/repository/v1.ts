// A repository owns its project paths and bot rules. The server reads
// only the files selected here, from the same commit as repo.yaml.
export function layout() {
  return { directory: "projects", file: "project.yaml" };
}

export function validate(repo: {
  bots?: Record<string, { agents?: string[]; repo_agents?: string[]; cap?: number; tasks?: object }>;
}) {
  const bots = repo.bots ?? {};
  for (const [name, bot] of Object.entries(bots)) {
    if (name === "discovery") {
      if (!bot.cap || bot.cap < 1) return "bots.discovery.cap must be at least 1";
      if (!Object.keys(bot.tasks ?? {}).length) return "bots.discovery needs at least one task";
    } else if (bot.cap || Object.keys(bot.tasks ?? {}).length) {
      return "tasks and cap are discovery's only, not " + name + "'s";
    }
    if (name !== "implementer" && bot.repo_agents?.length) {
      return "repo_agents is the implementer's only, not " + name + "'s";
    }
    if (name === "implementer" && !bot.repo_agents?.length) {
      return "bots.implementer needs repo_agents, the agents for items for the whole repo, as well as agents, for items in one project";
    }
  }
  return "";
}
