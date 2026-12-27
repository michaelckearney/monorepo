export function define() {
  return {
    id: "codex",
    title: "Codex",
    roles: ["agent"],
    fields: [
      { Key: "codex_model", Label: "Model" },
      { Key: "codex_auth", Label: "Sign-in (auth.json)", Secret: true, Multiline: true },
    ],
  };
}

export function launch(s: {
  Model: string; Continue: boolean; Program: string; Prompt: string;
  Output: string; Proxy: string; State: string; Token: string; Import: string;
}) {
  const args = ["exec", "--dangerously-bypass-approvals-and-sandbox", "--skip-git-repo-check", "--output-last-message", s.Output + "/answer"];
  if (s.Model) args.push("--model", s.Model);
  const script = ['printf "%s" "$HARNESS_CODEX_CONFIG" > "$CODEX_HOME/config.toml" || exit 1'];
  if (s.Continue) script.push(
    'last=$(ls -t "$CODEX_HOME"/sessions/*/*/*/rollout-*.jsonl 2>/dev/null | head -n 1)',
    'if [ -n "$last" ]; then',
    '  id=$(basename "$last" .jsonl | grep -oE "[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")',
    '  exec "$@" resume "$id" - < "$PROMPT"',
    'fi',
  );
  script.push('exec "$@" - < "$PROMPT"');
  const config = [
    'model_provider = "harness"', 'check_for_update_on_startup = false', '',
    '[model_providers.harness]', 'name = "harness"',
    'base_url = ' + JSON.stringify(s.Proxy + "/backend-api/codex"),
    'wire_api = "responses"', 'env_key = "HARNESS_CODEX_KEY"', 'supports_websockets = false', '',
  ].join("\n");
  return {
    Provider: "https://chatgpt.com",
    Command: ["sh", "-c", script.join("\n"), "codex", s.Program, ...args],
    Env: ["PROMPT=" + s.Prompt, "CODEX_HOME=" + s.State, "HARNESS_CODEX_CONFIG=" + config, "HARNESS_CODEX_KEY=" + s.Token],
  };
}
