import type { Harness } from "@backend";

// The REST API's types, as the backend's State returns them.
export type State = Awaited<ReturnType<typeof Harness.State>>;
export type Task = NonNullable<State["tasks"]>[number];
export type Project = NonNullable<State["projects"]>[number];
export type Item = Awaited<ReturnType<typeof Harness.Item>>;
/** An issue or pull request on the built-in platform, with its conversation. */
export type Detail = Awaited<ReturnType<typeof Harness.Issue>>;
