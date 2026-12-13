<script setup lang="ts">
// The desktop shell's own page: what it shows when no server's page is in
// the window. It asks the shell for its state through the bridge, and the
// shell sends it again whenever it changes. Its Servers page is the shared
// Servers part of every app's Settings.
import { computed, onMounted, ref } from "vue";
import { Button } from "@ui/components/button";
import Servers from "@ui/components/Servers.vue";
import { bridge, onShell } from "../runtime";

interface Server {
  id: string;
  name: string;
  url?: string;
}
interface State {
  app: string;
  view: { page: "connecting" | "settings" | "unreachable"; server?: Server; error?: string };
  servers: Server[];
  shown: string;
}

const state = ref<State | null>(null);
const busy = ref(false);
const problem = ref("");

onShell("state", (s) => {
  state.value = s as State;
  problem.value = "";
});
onMounted(async () => {
  state.value = await bridge<State>("state");
});

const page = computed(() => state.value?.view.page ?? "connecting");

async function ask(cap: string, args: Record<string, unknown> = {}) {
  busy.value = true;
  problem.value = "";
  try {
    await bridge(cap, args);
  } catch (err) {
    problem.value = err instanceof Error ? err.message : String(err);
  } finally {
    busy.value = false;
  }
}

function add(address: string, name: string) {
  return bridge("addServer", { url: address, name });
}
</script>

<template>
  <div class="flex h-full flex-col bg-background text-foreground">
    <main class="flex flex-1 items-center justify-center overflow-auto p-6">
      <p v-if="page === 'connecting'" class="text-muted-foreground" role="status">
        {{ state?.view.server ? `Connecting to ${state.view.server.name}…` : "Starting…" }}
      </p>

      <section v-else-if="page === 'unreachable'" class="flex w-full max-w-md flex-col gap-3">
        <h1 class="text-title font-semibold">Can't reach {{ state?.view.server?.name }}</h1>
        <p v-if="state?.view.server?.url" class="text-small text-muted-foreground">{{ state.view.server.url }}</p>
        <p class="text-small">{{ state?.view.error }}</p>
        <div class="flex gap-2">
          <Button :disabled="busy" @click="ask('retry')">Try again</Button>
          <Button variant="outline" @click="ask('settings')">Servers</Button>
        </div>
      </section>

      <section v-else-if="page === 'settings'" aria-label="Servers" class="flex w-full max-w-lg flex-col gap-6">
        <div class="flex items-center gap-2">
          <h1 class="flex-1 text-title font-semibold">Servers</h1>
          <Button variant="outline" size="sm" @click="ask('back')">Done</Button>
        </div>
        <Servers
          :servers="state?.servers ?? []"
          :shown="state?.shown ?? ''"
          :add="add"
          @switch="(id) => ask('switchServer', { id })"
          @remove="(id) => ask('removeServer', { id })"
        />
        <p v-if="problem" class="text-small text-destructive" role="alert">{{ problem }}</p>
      </section>
    </main>
  </div>
</template>
