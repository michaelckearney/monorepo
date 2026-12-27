export function define() {
  return {
    id: "discord",
    title: "Discord",
    roles: ["messaging"],
    fields: [
      { Key: "discord_server", Label: "Server ID" },
      { Key: "discord_bot_token", Label: "Bot token", Secret: true },
    ],
  };
}
