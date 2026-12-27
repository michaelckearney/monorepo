export function define() {
  return {
    id: "github",
    title: "GitHub",
    roles: ["git","reviews","issues","ci","artifacts","releases"],
    fields: [
      { Key: "github_app_id", Label: "App ID", Secret: true },
      { Key: "github_app_private_key", Label: "App private key", Secret: true, Multiline: true },
      { Key: "owner_github_token", Label: "Owner token", Secret: true },
      { Key: "artifact_github_token", Label: "Artifact token (optional)", Secret: true },
      { Key: "issues_repo", Label: "Issues repository" },
      { Key: "ci_repo", Label: "CI repository" },
    ],
  };
}
