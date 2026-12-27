// The browser and the manifest reader share this module contract.
export function prepare(source: string) {
  return { source, module: "harbor", global: "__harborService" };
}
