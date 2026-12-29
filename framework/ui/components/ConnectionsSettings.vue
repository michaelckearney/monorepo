<script setup lang="ts">
import { onMounted, ref } from "vue";
import { Server as ServerIcon } from "lucide-vue-next";
import { bridge, hasCapability } from "@wailsio/runtime";
import { Button } from "./button";
import { Input } from "./input";
import SettingsPane from "./SettingsPane.vue";

// Settings' Connections, in every app: this server's address, and the servers
// the desktop app connects to, which you switch between, add and remove
// here. The desktop app asks you before it changes them, since this page
// may be another server's. A plain browser has only this server.
interface Server {
  id: string;
  name: string;
  url?: string;
}

const address = location.origin;
const desktop = ref(false);
const servers = ref<Server[]>([]);
const shown = ref("");
const newAddress = ref("");
const newName = ref("");
const busy = ref(false);
const problem = ref("");

async function ask(args: Record<string, unknown>) {
  busy.value = true;
  problem.value = "";
  try {
    const list = await bridge<{ servers: Server[]; shown: string }>("servers", args);
    servers.value = list.servers;
    shown.value = list.shown;
    return true;
  } catch (e) {
    problem.value = e instanceof Error ? e.message : String(e);
    return false;
  } finally {
    busy.value = false;
  }
}

onMounted(async () => {
  desktop.value = await hasCapability("servers");
  if (desktop.value) {
    await ask({ op: "list" });
  }
});

async function add() {
  if (await ask({ op: "add", url: newAddress.value, name: newName.value })) {
    newAddress.value = "";
    newName.value = "";
  }
}
</script>

<template>
  <SettingsPane title="Connections">
    <div class="grid gap-1.5">
      <span class="font-medium">This server</span>
      <code class="address min-w-0 truncate rounded-md border bg-muted px-3 py-1.5 font-mono text-small">{{ address }}</code>
    </div>

    <section v-if="desktop" aria-label="Servers" class="grid gap-2">
      <div class="flex items-center justify-between">
        <h3 class="font-medium">Servers</h3>
        <Button variant="outline" size="sm" :disabled="busy" @click="ask({ op: 'manage' })">Manage servers</Button>
      </div>
      <ul class="flex flex-col">
        <li v-for="s in servers" :key="s.id" class="flex h-row items-center gap-3">
          <ServerIcon class="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          <span class="min-w-0 flex-1 truncate">
            <span class="font-medium">{{ s.name }}</span>
            <span v-if="s.url" class="ml-2 text-small text-muted-foreground">{{ s.url }}</span>
          </span>
          <span v-if="s.id === shown" class="text-small text-muted-foreground">Connected</span>
          <Button v-else variant="outline" size="xs" :disabled="busy" :aria-label="`Switch to ${s.name}`" @click="ask({ op: 'select', id: s.id })">Switch</Button>
          <Button v-if="s.id !== 'local'" variant="outline" size="xs" :disabled="busy" :aria-label="`Edit ${s.name}`" @click="ask({ op: 'edit', id: s.id })">Edit</Button>
          <Button v-if="s.id !== 'local'" variant="ghost" size="xs" :disabled="busy" :aria-label="`Remove ${s.name}`" @click="ask({ op: 'remove', id: s.id })">Remove</Button>
        </li>
      </ul>
    </section>

    <form v-if="desktop" aria-label="Add a server" class="grid max-w-md gap-2" @submit.prevent="add">
      <h3 class="font-medium">Add a server</h3>
      <Input v-model="newAddress" aria-label="Address" placeholder="https://my-host.example" autocomplete="off" spellcheck="false" />
      <Input v-model="newName" aria-label="Name" placeholder="Name (optional)" autocomplete="off" />
      <Button type="submit" class="justify-self-start" :disabled="busy || !newAddress.trim()">Connect</Button>
    </form>
    <p v-if="problem" class="text-small text-destructive" role="alert">{{ problem }}</p>
  </SettingsPane>
</template>
