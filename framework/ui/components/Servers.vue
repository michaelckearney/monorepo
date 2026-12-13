<script setup lang="ts">
import { ref } from "vue";
import { Server as ServerIcon } from "lucide-vue-next";
import { Button } from "./button";
import { Input } from "./input";

// The Servers part of Settings, the same in every app and in the desktop
// app's own Settings: the servers the desktop app knows, This computer
// first, the one in the window marked, a Switch for each other, and a form
// to add one by its address.
//
// The list belongs to the desktop app, not to the server whose page this
// is, so the app fills it in from @desktop's useServers and passes on what
// you ask; the desktop app asks you before a server's page adds a server or
// switches. servers is null in a plain browser, which has no desktop app,
// and then this shows nothing. add resolves once the server is added, or
// you said no, so the form clears; it keeps what you typed when it fails.
export interface Server {
  readonly id: string;
  readonly name: string;
  readonly url?: string;
}

const props = defineProps<{
  servers: readonly Server[] | null;
  shown: string;
  add: (address: string, name: string) => PromiseLike<unknown>;
}>();
const emit = defineEmits<{
  switch: [id: string];
  remove: [id: string];
}>();

const address = ref("");
const name = ref("");
const busy = ref(false);
const problem = ref("");

async function submit() {
  busy.value = true;
  problem.value = "";
  try {
    await props.add(address.value.trim(), name.value.trim());
    address.value = "";
    name.value = "";
  } catch (err) {
    problem.value = err instanceof Error ? err.message : String(err);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <div v-if="servers" class="flex max-w-2xl flex-col gap-6">
    <ul class="flex flex-col" aria-label="Servers">
      <li v-for="s in servers" :key="s.id" class="flex h-row min-w-0 items-center gap-3">
        <ServerIcon class="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <div class="min-w-0 flex-1 truncate">
          <span class="font-medium">{{ s.name }}</span>
          <span v-if="s.url" class="ml-2 text-small text-muted-foreground">{{ s.url }}</span>
        </div>
        <span v-if="s.id === shown" class="text-small text-muted-foreground">Showing</span>
        <Button v-else type="button" variant="outline" size="xs" :aria-label="`Switch to ${s.name}`" @click="emit('switch', s.id)">Switch</Button>
        <Button v-if="s.id !== 'local'" type="button" variant="ghost" size="xs" :aria-label="`Remove ${s.name}`" @click="emit('remove', s.id)">Remove</Button>
      </li>
    </ul>
    <form class="flex flex-col gap-2" @submit.prevent="submit">
      <h3 class="font-medium">Add a server</h3>
      <Input v-model="address" aria-label="Address" placeholder="https://my-host.example" autocomplete="off" spellcheck="false" />
      <Input v-model="name" aria-label="Name" placeholder="Name (optional)" autocomplete="off" />
      <Button type="submit" class="self-start" :disabled="busy || !address.trim()">Add server</Button>
      <p v-if="problem" class="text-small text-destructive" role="alert">{{ problem }}</p>
    </form>
  </div>
</template>
