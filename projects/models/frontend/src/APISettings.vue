<script setup lang="ts">
import { ref } from "vue";
import { Control, type API, type Route, type Directory } from "@backend";
import { useLive } from "@desktop";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";
import { Checkbox } from "@ui/components/checkbox";
import SettingsPane from "@ui/components/SettingsPane.vue";
import CopyButton from "@ui/components/CopyButton.vue";

const problem = ref("");
const directory = useLive<Directory | null>(() => Control.Directory(), null, problem);
async function withdraw(route: Route) {
  busy.value = true;
  problem.value = "";
  try { await Control.Withdraw(route); }
  catch (e) { problem.value = String(e); }
  finally { busy.value = false; }
}
const api = useLive<API | null>(() => Control.API(), null, problem);
const port = ref<number | string>();
const network = ref<boolean>();
const shown = ref(false);
const rotate = ref(false);
const busy = ref(false);
async function save() {
  if (!api.value) return;
  busy.value = true;
  problem.value = "";
  try {
    await Control.SetAPI(Number(port.value ?? api.value.port), network.value ?? api.value.network, rotate.value);
    rotate.value = shown.value = false;
    port.value = network.value = undefined;
  } catch (e) { problem.value = String(e); }
  finally { busy.value = false; }
}
</script>

<template>
  <SettingsPane title="Inference API">
    <form v-if="api" class="grid gap-4" @submit.prevent="save">
      <div class="flex items-center gap-2">
        <code class="break-all">{{ api.endpoint || "API unavailable" }}</code>
        <CopyButton v-if="api.endpoint" :text="api.endpoint" label="Copy endpoint" />
      </div>
      <p class="text-small text-muted-foreground">OpenAI-compatible endpoint on the Models server. Publish installations from the node or recipe view.</p>
      <label class="grid gap-1">Port<Input class="w-40" type="number" min="1024" max="65535" required :model-value="port ?? api.port" @update:model-value="port = $event" /></label>
      <label class="flex items-center gap-2">
        <Checkbox :model-value="network ?? api.network" @update:model-value="network = $event === true" />
        Allow network access with an API key
      </label>
      <p v-if="network ?? api.network" class="text-small text-muted-foreground">The API listens on all IPv4 interfaces. Use a trusted network or an encrypted tunnel. The key is sent over HTTP.</p>
      <div v-if="api.network" class="flex flex-wrap items-center gap-2">
        <code class="break-all">{{ shown ? api.token : "••••••••••••••••" }}</code>
        <Button type="button" size="sm" variant="outline" @click="shown = !shown">{{ shown ? "Hide key" : "Show key" }}</Button>
        <CopyButton :text="api.token" label="Copy API key" />
        <label class="flex items-center gap-2"><Checkbox v-model="rotate" />Replace key on save</label>
      </div>
      <Button type="submit" class="justify-self-start" :disabled="busy">Save API settings</Button>
    </form>
    <section v-if="directory?.routes?.length" class="mt-6 grid gap-3 border-t pt-4">
      <h3 class="font-medium">Published models</h3>
      <div v-for="route in directory.routes" :key="route.id" class="flex items-center gap-2">
        <div class="min-w-0 flex-1 break-words">
          <p>{{ route.id }}</p>
          <p class="text-small text-muted-foreground">{{ route.name }} · {{ directory.nodes?.find(n => n.id === route.node)?.installations?.find(m => m.key === route.key)?.name }}{{ route.available ? "" : " · Unavailable" }}</p>
        </div>
        <Button size="sm" variant="outline" :disabled="busy" @click="withdraw(route)">Remove from API</Button>
      </div>
    </section>
    <p v-if="problem" role="alert" class="text-destructive">{{ problem }}</p>
  </SettingsPane>
</template>
