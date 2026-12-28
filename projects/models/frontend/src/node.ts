import { Control, type Action, type Config } from "@backend";

// Bind every operation to the node that opened the form or confirmation.
export function library(id: string | (() => string)) {
  const act = (op: string, args: Partial<Action> = {}) => Control.Act(typeof id === "function" ? id() : id, { op, ...args } as Action);
  const change = async (op: string, args: Partial<Action> = {}) => { await act(op, args); };
  return {
    Search: async (value: string) => (await act("search", { value })).search,
    References: async (id: string) => (await act("references", { id })).references,
    Recommend: async (config: Config) => (await act("recommend", { config })).recipes,
    Preview: async (config: Config) => (await act("preview", { config })).text,
    Save: async (config: Config) => (await act("save", { config })).text,
    Run: (key: string, value: string) => change("run", { key, value }),
    Enable: (key: string, enabled: boolean) => change("enable", { key, enabled }),
    Delete: (key: string) => change("delete", { key }),
    Download: (id: string, revision: string) => change("download", { id, revision }),
    Cancel: (key: string) => change("cancel", { key }),
    Refresh: () => change("refresh"),
    CheckUpdates: () => change("updates"),
    KeepOffline: (id: string, revision: string, enabled: boolean) => change("offline", { id, revision, enabled }),
    RemoveRevision: (id: string, revision: string) => change("remove", { id, revision }),
  };
}
