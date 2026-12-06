<script setup lang="ts">
// The desktop shell's own page: what it shows when no server's page is in
// the window. It asks the shell for its state through the bridge, and the
// shell sends it again whenever it changes.
import { computed, onMounted, ref } from "vue";
import { ChevronDown, Server as ServerIcon } from "lucide-vue-next";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";
import { bridge, onShell } from "../runtime";

interface Server {
  id: string;
  name: string;
  url?: string;
}
interface State {
  app: string;
  view: { page: "connecting" | "welcome" | "settings" | "unreachable"; server?: Server; error?: string };
  servers: Server[];
  shown: string;
  local: boolean;
  update: string;
}

const state = ref<State | null>(null);
const name = ref("");
const address = ref("");
const busy = ref(false);
const problem = ref("");

onShell("state", (s) => {
  state.value = s as State;
  problem.value = "";
});
onShell("update", (v) => {
  if (state.value) {
    state.value = { ...state.value, update: String(v) };
  }
});
onMounted(async () => {
  state.value = await bridge<State>("state");
});

const page = computed(() => state.value?.view.page ?? "connecting");
const shown = computed(() => state.value?.servers.find((s) => s.id === state.value?.shown));
const hasLocal = computed(() => state.value?.servers.some((s) => s.id === "local") ?? false);

async function ask(cap: string, args: Record<string, unknown> = {}) {
  busy.value = true;
  problem.value = "";
  try {
    await bridge(cap, args);
    return true;
  } catch (err) {
    problem.value = err instanceof Error ? err.message : String(err);
    return false;
  } finally {
    busy.value = false;
  }
}

async function connect() {
  if (await ask("add", { name: name.value, url: address.value })) {
    name.value = "";
    address.value = "";
  }
}

function picker(e: MouseEvent) {
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
  void bridge("picker", { x: Math.round(r.left), y: Math.round(r.bottom) });
}
</script>

<template>
  <div class="flex h-full flex-col bg-background text-foreground">
    <header class="flex h-8 shrink-0 items-center gap-2 border-b bg-muted px-2">
      <Button v-if="state && state.servers.length" variant="ghost" size="xs" aria-label="Server" @click="picker">
        {{ shown?.name ?? "Servers" }}
        <ChevronDown aria-hidden="true" />
      </Button>
      <span class="flex-1" />
      <template v-if="state?.update">
        <span class="text-small text-muted-foreground">Version {{ state.update }} is ready</span>
        <Button size="xs" @click="ask('restart')">Restart</Button>
      </template>
    </header>

    <main class="flex flex-1 items-center justify-center overflow-auto p-6">
      <p v-if="page === 'connecting'" class="text-muted-foreground" role="status">
        {{ state?.view.server ? `Connecting to ${state.view.server.name}…` : "Starting…" }}
      </p>

      <section v-else-if="page === 'welcome'" class="flex w-full max-w-md flex-col gap-6">
        <h1 class="text-heading font-semibold">Welcome to {{ state?.app }}</h1>
        <div v-if="state?.local" class="flex flex-col gap-2">
          <h2 class="text-title font-medium">On this computer</h2>
          <p class="text-small text-muted-foreground">Keep your data here, and use {{ state.app }} without a server.</p>
          <Button class="self-start" :disabled="busy" @click="ask('local')">Run on this computer</Button>
        </div>
        <form class="flex flex-col gap-2" @submit.prevent="connect">
          <h2 class="text-title font-medium">On a server</h2>
          <p class="text-small text-muted-foreground">Use {{ state?.app }} running on another machine, by its address.</p>
          <Input v-model="address" aria-label="Address" placeholder="https://my-host.example" autocomplete="off" spellcheck="false" />
          <Input v-model="name" aria-label="Name" placeholder="Name (optional)" autocomplete="off" />
          <Button type="submit" class="self-start" :disabled="busy || !address.trim()">Connect</Button>
        </form>
        <p v-if="problem" class="text-small text-destructive" role="alert">{{ problem }}</p>
      </section>

      <section v-else-if="page === 'unreachable'" class="flex w-full max-w-md flex-col gap-3">
        <h1 class="text-title font-semibold">Can't reach {{ state?.view.server?.name }}</h1>
        <p v-if="state?.view.server?.url" class="text-small text-muted-foreground">{{ state.view.server.url }}</p>
        <p class="text-small">{{ state?.view.error }}</p>
        <div class="flex gap-2">
          <Button :disabled="busy" @click="ask('retry')">Try again</Button>
          <Button variant="outline" @click="ask('settings')">Servers</Button>
        </div>
      </section>

      <section v-else-if="page === 'settings'" class="flex w-full max-w-lg flex-col gap-6">
        <div class="flex items-center gap-2">
          <h1 class="flex-1 text-title font-semibold">Servers</h1>
          <Button v-if="state?.servers.length" variant="outline" size="sm" @click="ask('back')">Done</Button>
        </div>
        <ul v-if="state?.servers.length" class="flex flex-col">
          <li v-for="s in state.servers" :key="s.id" class="flex h-row items-center gap-3">
            <ServerIcon class="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
            <button class="min-w-0 flex-1 truncate text-left" @click="ask('select', { id: s.id })">
              <span class="font-medium">{{ s.name }}</span>
              <span v-if="s.url" class="ml-2 text-small text-muted-foreground">{{ s.url }}</span>
            </button>
            <span v-if="s.id === state.shown" class="text-small text-muted-foreground">Showing</span>
            <Button variant="ghost" size="xs" :aria-label="`Remove ${s.name}`" @click="ask('remove', { id: s.id })">Remove</Button>
          </li>
        </ul>
        <p v-else class="text-muted-foreground">No servers yet.</p>
        <Button v-if="state?.local && !hasLocal" variant="outline" class="self-start" :disabled="busy" @click="ask('local')">
          Run on this computer
        </Button>
        <form class="flex flex-col gap-2" @submit.prevent="connect">
          <h2 class="text-title font-medium">Add a server</h2>
          <Input v-model="address" aria-label="Address" placeholder="https://my-host.example" autocomplete="off" spellcheck="false" />
          <Input v-model="name" aria-label="Name" placeholder="Name (optional)" autocomplete="off" />
          <Button type="submit" class="self-start" :disabled="busy || !address.trim()">Connect</Button>
        </form>
        <p v-if="problem" class="text-small text-destructive" role="alert">{{ problem }}</p>
      </section>
    </main>
  </div>
</template>
