// The frontend mounts the component with the matching Vue runtime.
export function prepare(source: string) {
  return { source, renderer: "vue" };
}
