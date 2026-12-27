export function define() {
  return {
    id: "slack",
    title: "Slack",
    roles: ["messaging"],
    fields: [
      { Key: "slack_token", Label: "Bot token", Secret: true },
      { Key: "slack_signing_secret", Label: "Signing secret", Secret: true },
    ],
  };
}
