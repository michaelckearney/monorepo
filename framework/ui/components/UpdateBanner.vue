<script setup lang="ts">
import { onMounted, ref } from "vue";
import { X } from "lucide-vue-next";
import { bridge, hasCapability, onShell } from "@wailsio/runtime";
import { Button } from "./button";

// A banner across the top of the window once the desktop app has downloaded
// a new version of itself: Restart puts it in place. Closing it hides it
// until the app opens again, or a newer version is ready.
const ready = ref("");
const dismissed = ref("");
const restarting = ref(false);
const problem = ref("");

onShell("update", (v) => (ready.value = String(v ?? "")));
onMounted(async () => {
  if (await hasCapability("update")) {
    ready.value = (await bridge<string>("update")) ?? "";
  }
});

async function restart() {
  restarting.value = true;
  problem.value = "";
  try {
    await bridge("update", { restart: true });
  } catch (err) {
    problem.value = err instanceof Error ? err.message : String(err);
    restarting.value = false;
  }
}
</script>

<template>
  <div
    v-if="ready && dismissed !== ready"
    role="status"
    class="flex shrink-0 items-center gap-3 border-b bg-secondary px-3 py-1.5 text-small text-secondary-foreground"
  >
    <span class="min-w-0 flex-1 truncate">Version {{ ready }} is ready.</span>
    <span v-if="problem" class="text-destructive" role="alert">{{ problem }}</span>
    <Button size="sm" :disabled="restarting" @click="restart">{{ restarting ? "Restarting…" : "Restart to update" }}</Button>
    <button
      type="button"
      class="grid size-6 place-items-center rounded-md text-muted-foreground hover:bg-accent hover:text-accent-foreground"
      aria-label="Dismiss"
      @click="dismissed = ready"
    >
      <X class="size-4" />
    </button>
  </div>
</template>
