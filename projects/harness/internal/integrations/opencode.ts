export function define() {
  return {
    id: "opencode",
    title: "OpenCode",
    roles: ["agent"],
    fields: [
      { Key: "opencode_api", Label: "API endpoint" },
      { Key: "opencode_model", Label: "Model" },
    ],
  };
}

export function launch(s: {
  Model: string; Continue: boolean; Program: string; Prompt: string;
  Output: string; Proxy: string; State: string; Token: string; Import: string;
}) {
  const model = "harness/" + s.Model;
  const config = {
    $schema: "https://opencode.ai/config.json",
    autoupdate: false, share: "disabled", model,
    permission: { edit: "allow", bash: "allow", webfetch: "allow" },
    provider: { harness: {
      npm: "@ai-sdk/openai-compatible", name: "harness",
      options: { baseURL: s.Proxy, apiKey: s.Token, timeout: false },
      models: { [s.Model]: {
        name: s.Model, tool_call: true, attachment: true,
        modalities: { input: ["text", "image"], output: ["text"] },
      } },
    } },
  };
  const args = ["run", "--format", "json", "--model", model];
  if (s.Continue) args.push("--continue");
  const script = [
    'if [ -f "$IMPORT" ]; then "$1" import "$IMPORT" >/dev/null && rm "$IMPORT" || exit 1; fi',
    'exec "$@" "$(cat "$PROMPT")" > "$RESULT"',
  ].join("\n");
  return {
    Provider: "",
    Command: ["sh", "-c", script, "opencode", s.Program, ...args],
    Env: [
      "PROMPT=" + s.Prompt, "RESULT=" + s.Output + "/answer", "IMPORT=" + s.State + "/" + s.Import,
      "OPENCODE_CONFIG_CONTENT=" + JSON.stringify(config), "XDG_DATA_HOME=" + s.State,
    ],
  };
}
