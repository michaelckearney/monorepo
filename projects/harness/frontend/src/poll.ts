import { onMounted, onUnmounted, ref, type Ref } from "vue";

/** Loads a value now and every `every` milliseconds: the harness's REST API says nothing when it changes, so the app asks. */
export function usePoll<T>(load: () => Promise<T>, initial: T, every: number) {
  const value = ref(initial) as Ref<T>;
  const error = ref("");
  let timer: ReturnType<typeof setInterval> | undefined;
  const reload = async () => {
    try {
      value.value = await load();
      error.value = "";
    } catch (e) {
      error.value = String(e instanceof Error ? e.message : e);
    }
  };
  onMounted(() => {
    void reload();
    timer = setInterval(reload, every);
  });
  onUnmounted(() => clearInterval(timer));
  return { value, error, reload };
}
