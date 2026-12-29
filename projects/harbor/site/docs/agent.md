# Harbor's agent

Harbor's agent writes services and dashboards for you. It needs a model provider first.

1. Open **Settings ▸ Providers**.
2. Add an OpenAI API key, or the address of any server with OpenAI's API, such as a model you run yourself.

Then start a chat from the sidebar and say what you want, for example "a service that reads my open issues on GitHub", or "a dashboard of today's weather". The agent writes the service, tests it in its own browser, and saves it. Anything that changes something on a website, or deletes a service or dashboard, asks you first.

## Signing in

A service that needs you signed in uses Harbor's browser, with your logins. Save logins and passkeys in **Settings ▸ Logins & passkeys**, and a service can sign in by itself when it needs to.

When a tool can't go ahead until you sign in, it tells you which site to sign in to, such as "Sign in to Locked shop first." Use the **Sign in** button beside **Signed out**, then run the tool again.
