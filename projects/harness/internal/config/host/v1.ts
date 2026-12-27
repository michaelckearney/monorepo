export function defaults() {
  return { containers: "docker", port: 8080, pollSeconds: 15 };
}

export function platforms(input: { git: string; messaging: string; issues: string; ci: string; artifacts: string }) {
  const git = input.git || "builtin";
  const ci = input.ci || git;
  return { git, messaging: input.messaging || "builtin", issues: input.issues || git, ci, artifacts: input.artifacts || ci };
}
