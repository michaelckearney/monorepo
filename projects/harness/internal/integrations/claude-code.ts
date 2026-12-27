export function define() {
  return {
    id: "claude-code",
    title: "Claude Code",
    roles: ["agent"],
    fields: [
      { Key: "claude_model", Label: "Model" },
      { Key: "claude_code_oauth_token", Label: "Subscription token", Secret: true },
    ],
  };
}

export function launch(s: {
  Model: string; Continue: boolean; Program: string; Prompt: string;
  Output: string; Proxy: string; State: string; Token: string; Import: string;
}) {
  const args = ["-p", "--output-format", "json", "--dangerously-skip-permissions"];
  if (s.Model) args.push("--model", s.Model);
  if (s.Continue) args.push("--continue");
  return {
    Provider: "https://api.anthropic.com",
    Command: ["sh", "-c", 'exec "$@" < "$PROMPT" > "$RESULT"', "claude", s.Program, ...args],
    Env: [
      "PROMPT=" + s.Prompt, "RESULT=" + s.Output + "/answer",
      "ANTHROPIC_BASE_URL=" + s.Proxy, "ANTHROPIC_API_KEY=" + s.Token,
      "CLAUDE_CONFIG_DIR=" + s.State, "DISABLE_AUTOUPDATER=1",
      "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "IS_SANDBOX=1",
    ],
  };
}
