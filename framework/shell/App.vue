<script setup lang="ts">
// The desktop shell's own page: what it shows when no server's page is in
// the window. It asks the shell for its state through the bridge, and the
// shell sends it again whenever it changes.
import SSHFields from "@ui/components/SSHFields.vue";
import ManagedServer from "./ManagedServer.vue";
import { computed, onMounted, ref } from "vue";
import { Server as ServerIcon } from "lucide-vue-next";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";
import { bridge, onShell } from "../runtime";

interface Server {
  id: string;
  name: string;
  url?: string;
  ssh?: { Host: string; User: string; Port: number; Key: string };
}
interface State {
  app: string;
  view: { page: "connecting" | "settings" | "unreachable"; server?: Server; error?: string };
  servers: Server[];
  shown: string;
}

const state = ref<State | null>(null);
const name = ref("");
const address = ref("");
const busy = ref(false);
const managed = ref<Server | null>(null);
const editing = ref<Server | null>(null);
function edit(s: Server) {
  editing.value = { ...s, ssh: s.ssh && { ...s.ssh } };
  problem.value = "";
}
const problem = ref("");

onShell("state", (s) => {
  state.value = s as State;
  const view = state.value.view;
  if (view.page === "settings" && view.server) edit(view.server);
  problem.value = "";
});
onMounted(async () => {
  const initial = await bridge<State>("state");
  state.value = initial;
  if (initial.view.page === "settings" && initial.view.server) edit(initial.view.server);
});

const page = computed(() => state.value?.view.page ?? "connecting");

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

      <form v-else-if="page === 'settings' && editing" class="m-auto grid w-full max-w-lg gap-4"
        @submit.prevent="async () => { if (await ask('editServer', editing!)) editing = null }">
        <h1 class="text-title font-semibold">Edit connection</h1>
        <fieldset :disabled="busy" class="grid gap-3">
          <label class="grid gap-1">Name<Input v-model="editing.name" required /></label>
          <SSHFields v-if="editing.ssh" v-model="editing.ssh" />
          <label v-else class="grid gap-1">Address<Input v-model="editing.url" required /></label>
        </fieldset>
        <p v-if="problem" role="alert" class="text-small text-destructive">{{ problem }}</p>
        <div class="flex justify-end gap-2">
          <Button type="button" variant="outline" :disabled="busy" @click="editing = null; problem = ''">Cancel</Button>
          <Button type="submit" :disabled="busy">{{ busy ? "Checking…" : "Test and save" }}</Button>
        </div>
      </form>
      <ManagedServer v-else-if="page === 'settings' && managed" :server="managed" @close="managed = null" @done="managed = null; ask('back')" />
      <section v-else-if="page === 'settings'" class="flex w-full max-w-lg flex-col gap-6">
        <div class="flex items-center gap-2">
          <h1 class="flex-1 text-title font-semibold">Servers</h1>
          <Button variant="outline" size="sm" @click="ask('back')">Done</Button>
        </div>
        <ul class="flex flex-col">
          <li v-for="s in state?.servers ?? []" :key="s.id" class="flex h-row items-center gap-3">
            <ServerIcon class="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
            <button class="min-w-0 flex-1 truncate text-left" @click="ask('select', { id: s.id })">
              <span class="font-medium">{{ s.name }}</span>
              <span v-if="s.url" class="ml-2 text-small text-muted-foreground">{{ s.url }}</span>
            </button>
            <span v-if="s.id === state?.shown" class="text-small text-muted-foreground">Showing</span>
            <Button v-if="s.id !== 'local'" variant="outline" size="xs" :aria-label="`Edit ${s.name}`" @click="edit(s)">Edit</Button>
            <Button v-if="s.ssh" variant="outline" size="xs" @click="managed = s">Manage</Button>
            <Button v-if="s.id !== 'local'" variant="ghost" size="xs" :aria-label="`Remove ${s.name}`" @click="ask('remove', { id: s.id })">{{ s.ssh ? "Forget" : "Remove" }}</Button>
          </li>
        </ul>
        <Button variant="outline" class="self-start" @click="managed = { id: '', name: '' }">Set up over SSH</Button>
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
