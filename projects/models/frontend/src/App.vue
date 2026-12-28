<script setup lang="ts">
import { computed, ref } from "vue";
import { Box, Plus, Settings2 } from "lucide-vue-next";
import { Library, type Model, type State } from "@backend";
import { useLive } from "@desktop";
import Frame from "@ui/components/Frame.vue";
import SidePanel from "@ui/components/SidePanel.vue";
import IconButton from "@ui/components/IconButton.vue";
import { Button } from "@ui/components/button";
import { Dialog, DialogContent, DialogTitle, DialogFooter } from "@ui/components/dialog";
import { openSettings } from "@ui/settings";
import ModelEditor from "./ModelEditor.vue";

const error = ref("");
const connectionError = ref("");
const state = useLive<State | null>(() => Library.Snapshot(), null, connectionError);
const models = computed(() => state.value?.models ?? []);
const page = ref("Library");
const selected = ref("");
const model = computed(() => models.value.find(m => m.id === selected.value) ?? models.value[0]);
const running = computed(() => models.value.filter(m => m.status === "Running"));
const editing = ref<"add" | "edit">();
const confirm = ref<{ title: string; message: string; execute: () => PromiseLike<void> }>();
const busy = ref(false);
const disabled = computed(() => busy.value || state.value?.draining || !state.value?.endpoint);
const bytes = (n: number) => n < 1e6 ? n + " B" : (n / 1e9).toLocaleString(undefined, { maximumFractionDigits: 2 }) + " GB";
const status = (m: Model) => m.problem && m.status !== "Running" ? "Failed" : m.status;
const pending = (m: Model) => !["Running", "Unloaded"].includes(m.status);
const cache = (m: Model) => m.total ? Math.floor(m.progress / m.total * 100) + "%" : m.commit ? bytes(m.bytes) : "Not cached";
const conflicts = computed(() => {
  const v = model.value;
  if (!v || v.status === "Running") return [];
  const shared = v.policy === "Shared" && running.value.every(m => m.policy === "Shared") &&
    running.value.reduce((total, m) => total + m.memory, v.memory) <= 100;
  if (shared) return [];
  let total = v.memory;
  return running.value.filter(m => {
    if (v.policy !== "Shared" || m.policy !== "Shared" || total + m.memory > 100) return true;
    total += m.memory;
    return false;
  });
});
async function run(action: () => PromiseLike<void>) {
  busy.value = true;
  error.value = "";
  confirm.value = undefined;
  try { await action(); }
  catch (e) { error.value = String(e); }
  finally { busy.value = false; }
}
function request(m: Model, action: string) {
  const execute = () => Library.Run(m.id, action);
  if (action === "Remove cache") {
    confirm.value = { title: "Remove cached weights?", message: m.id + " · " + bytes(m.bytes), execute };
  } else if (["Prepare", "Warm up"].includes(action) && conflicts.value.length) {
    confirm.value = { title: action + " " + m.id + "?", message: "This will unload " + conflicts.value.map(v => v.id).join(", ") + ".", execute };
  } else void run(execute);
}
function saved(id: string) {
  selected.value = id;
  editing.value = undefined;
  error.value = "";
}
function select(id: string) {
  selected.value = id;
  page.value = "Library";
  error.value = "";
}
</script>

<template>
  <Frame>
    <header class="flex h-14 shrink-0 items-center gap-4 border-b px-page">
      <nav v-if="state?.endpoint" class="flex min-w-0 flex-1 items-center gap-1" aria-label="Workspace">
        <Button v-for="name in ['Library', 'Runtime', 'Activity']" :key="name" size="sm"
          :variant="page === name ? 'secondary' : 'ghost'" :aria-current="page === name ? 'page' : undefined"
          @click="page = name">{{ name }}</Button>
      </nav>
      <span v-else class="flex-1 font-semibold">Models</span>
      <Button v-if="page === 'Library' && state?.endpoint" size="sm" :disabled="disabled" @click="editing = 'add'"><Plus />Add model</Button>
      <IconButton label="Settings" @click="openSettings('connections')"><Settings2 /></IconButton>
    </header>
    <div v-if="connectionError || error || state?.draining" role="alert" class="border-b px-page py-2 text-destructive">
      {{ connectionError || error || "Waiting for active work before updating…" }}
    </div>
    <main v-if="state" class="flex min-h-0 flex-1">
      <div v-if="!state.endpoint" class="m-auto grid justify-items-center gap-3 p-page text-center">
        <Box class="size-8 text-muted-foreground" />
        <h1 class="text-title font-semibold">Connect to a server</h1>
        <p class="text-muted-foreground">{{ state.problem }}</p>
        <Button @click="openSettings('connections')">Connections</Button>
      </div>
      <template v-else-if="page === 'Library'">
        <section class="min-w-0 flex-1 overflow-auto p-page" aria-label="Model library">
          <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
            <h1 class="text-title font-semibold">Library</h1>
            <span class="font-mono text-small text-muted-foreground">{{ state.endpoint }}</span>
          </div>
          <p v-if="!models.length" class="text-muted-foreground">No models yet.</p>
          <table v-else class="w-full text-left">
            <thead class="border-b text-small text-muted-foreground">
              <tr><th class="px-3 py-2 font-medium">Model</th><th class="px-2 font-medium">Cache</th><th class="px-2 font-medium">Availability</th><th class="px-2 font-medium">Runtime</th></tr>
            </thead>
            <tbody>
              <tr v-for="m in models" :key="m.id" class="border-b hover:bg-accent"
                :class="model?.id === m.id && 'bg-accent'" @click="select(m.id)">
                <td class="px-3 py-3">
                  <button class="block text-left font-medium break-all" :aria-pressed="model?.id === m.id" @click="select(m.id)">
                    {{ m.id.split('/')[1] }}<span class="block text-small font-normal text-muted-foreground">{{ m.id.split('/')[0] }}</span>
                  </button>
                </td>
                <td class="px-2 tabular-nums">{{ cache(m) }}</td>
                <td class="px-2">{{ m.enabled ? "Enabled" : "Disabled" }}</td>
                <td class="px-2" :class="m.problem && 'text-destructive'">{{ status(m) }}</td>
              </tr>
            </tbody>
          </table>
        </section>
        <SidePanel v-if="model" side="right" name="model" :initial="{width: 360, collapsed: false}" element="aside"
          landmark="Model details" label="model details" :icon="Box" :minimum="280" shortcut="i">
          <template #title>Model details</template>
          <div class="grid gap-5 overflow-auto p-4">
            <h2 class="font-semibold break-all">{{ model.id }}</h2>
            <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-small">
              <dt>Revision</dt><dd>{{ model.revision }} <span v-if="model.commit" class="font-mono">{{ model.commit.slice(0, 8) }}</span></dd>
              <dt>Image</dt><dd class="break-all">{{ model.image }}</dd>
              <dt>Quantization</dt><dd>{{ model.quantization || "Automatic" }}</dd>
              <dt>Context</dt><dd>{{ model.context.toLocaleString() }} tokens</dd>
              <dt>GPU limit</dt><dd>{{ model.memory }}%</dd>
              <dt>Policy</dt><dd>{{ model.policy }}</dd>
              <template v-if="model.client"><dt>Last client</dt><dd class="break-all">{{ model.client }}</dd></template>
              <dt>Preparation</dt><dd>{{ model.prepared ? "Ready" : "Required" }}</dd>
            </dl>
            <div v-if="model.total" class="grid gap-1">
              <progress class="w-full" :value="model.progress" :max="model.total" aria-label="Download progress" />
              <span>{{ bytes(model.progress) }} of {{ bytes(model.total) }}</span>
            </div>
            <p v-if="model.problem" class="whitespace-pre-wrap break-words text-destructive" role="alert">{{ model.problem }}</p>
            <p v-if="conflicts.length && model.commit" class="text-warning">
              {{ conflicts.some(m => m.policy === "Keep loaded" && m.enabled) ? "Unload first" : "Loading will unload" }}
              {{ conflicts.map(m => m.id + (m.client ? " · " + m.client : "")).join(", ") }}
            </p>
            <div class="flex flex-wrap gap-2">
              <Button v-if="pending(model)" variant="outline" @click="Library.Cancel(model.id)">Cancel</Button>
              <template v-else>
                <Button v-if="!model.commit" :disabled="disabled" @click="request(model, 'Download')">Download</Button>
                <Button v-else-if="!model.prepared" :disabled="disabled" @click="request(model, 'Prepare')">Prepare</Button>
                <Button v-else :disabled="disabled || !!model.requests" @click="run(() => Library.Enable(model.id, !model.enabled))">{{ model.enabled ? "Disable" : "Enable" }}</Button>
                <Button v-if="model.prepared" variant="outline" :disabled="disabled" @click="request(model, model.status === 'Running' ? 'Unload' : 'Warm up')">{{ model.status === "Running" ? "Unload" : "Warm up" }}</Button>
                <template v-if="!model.enabled && model.status !== 'Running'">
                  <Button variant="outline" :disabled="disabled" @click="editing = 'edit'">Configure</Button>
                  <Button v-if="model.commit" variant="ghost" :disabled="disabled" @click="request(model, 'Remove cache')">Remove cache</Button>
                  <Button v-else variant="ghost" :disabled="disabled" @click="confirm = {title: 'Remove model?', message: model.id, execute: () => Library.Delete(model.id)}">Remove</Button>
                </template>
              </template>
            </div>
          </div>
        </SidePanel>
      </template>
      <section v-else-if="page === 'Runtime'" class="min-w-0 flex-1 overflow-auto p-page">
        <h1 class="mb-4 text-title font-semibold">Runtime</h1>
        <dl class="grid grid-cols-[auto_1fr] gap-x-6 gap-y-3">
          <dt>Inference endpoint</dt><dd class="font-mono">{{ state.endpoint }}</dd>
          <dt>GPU</dt><dd class="whitespace-pre-line">{{ state.gpu || "Checking…" }}</dd>
          <dt>Cache</dt><dd class="break-all">{{ state.cache }} · {{ bytes(models.reduce((sum, m) => sum + m.bytes, 0)) }}</dd>
          <dt>Queued</dt><dd>{{ state.queue }}</dd>
        </dl>
        <h2 class="mt-6 mb-2 font-semibold">Running models</h2>
        <p v-if="!running.length" class="text-muted-foreground">GPU idle</p>
        <div v-for="m in running" :key="m.id" class="flex items-center gap-4 border-b py-3">
          <button class="flex-1 text-left font-medium" @click="select(m.id)">{{ m.id }}<span v-if="m.client" class="block text-small text-muted-foreground">{{ m.client }}</span></button>
          <span>{{ m.requests }} active</span>
          <Button variant="outline" size="sm" :disabled="disabled" @click="request(m, 'Unload')">Unload</Button>
        </div>
      </section>
      <section v-else class="min-w-0 flex-1 overflow-auto p-page">
        <h1 class="mb-4 text-title font-semibold">Activity</h1>
        <p v-if="!state.activity?.length" class="text-muted-foreground">No activity yet.</p>
        <ol>
          <li v-for="(e, i) in state.activity" :key="i" class="grid gap-1 border-b py-3">
            <div class="flex flex-wrap items-center gap-3 text-small"><time class="text-muted-foreground">{{ e.time }} UTC</time><strong>{{ e.id }}</strong></div>
            <p class="whitespace-pre-wrap break-words">{{ e.message }}</p>
          </li>
        </ol>
      </section>
    </main>
    <ModelEditor v-if="editing" :model="editing === 'edit' ? model : undefined" :ids="models.map(m => m.id)" @close="editing = undefined" @saved="saved" />
    <Dialog :open="!!confirm" @update:open="open => !open && (confirm = undefined)">
      <DialogContent v-if="confirm" :aria-describedby="undefined">
        <DialogTitle>{{ confirm.title }}</DialogTitle>
        <p>{{ confirm.message }}</p>
        <DialogFooter>
          <Button variant="outline" @click="confirm = undefined">Cancel</Button>
          <Button @click="run(confirm.execute)">Confirm</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </Frame>
</template>
