<script setup lang="ts">
import { computed, ref, watch, nextTick } from "vue";
import { Box, Plus, Settings2, ChevronDown, Radio, X, Server } from "lucide-vue-next";
import { Control, type Download, type Model, type Snapshot, type State, type Directory } from "@backend";
import { library } from "./node";
import NodeList from "./NodeList.vue";
import ModelRows from "./ModelRows.vue";
import Transfer from "./Transfer.vue";
import { overview, pending, status, type ModelRow } from "./overview";
import CopyButton from "@ui/components/CopyButton.vue";
import { Popover, PopoverContent, PopoverTrigger } from "@ui/components/popover";
import TrackingDialog from "./TrackingDialog.vue";
import NodeDialog from "./NodeDialog.vue";
import APISettings from "./APISettings.vue";
import Activity from "./Activity.vue";
import SearchInput from "@ui/components/SearchInput.vue";
import Select from "@ui/components/Select.vue";
import PageHeader from "@ui/components/PageHeader.vue";
import { useLive } from "@desktop";
import Frame from "@ui/components/Frame.vue";
import SidePanel from "@ui/components/SidePanel.vue";
import IconButton from "@ui/components/IconButton.vue";
import { Button } from "@ui/components/button";
import { Dialog, DialogContent, DialogTitle, DialogFooter } from "@ui/components/dialog";
import { openSettings } from "@ui/settings";
import DownloadDialog from "./DownloadDialog.vue";
import ModelEditor from "./ModelEditor.vue";
import Runtime from "./Runtime.vue";
import { bytes, percent } from "./format";

const error = ref("");
const connectionError = ref("");
const directory = useLive<Directory | null>(() => Control.Directory(), null, connectionError);
const nodes = computed(() => directory.value?.nodes ?? []);
const nodeID = ref("");
const managing = ref(false);
const maintenance = ref(false);
const tracking = ref(false);
const node = computed(() => nodes.value.find(n => n.id === nodeID.value) ?? nodes.value[0]);
const snapshot = useLive<State | null>(() => node.value ? Control.Snapshot(node.value.id) : null, null, connectionError);
const state = computed(() => snapshot.value?.nodeID === node.value?.id ? snapshot.value : null);
const Library = library(() => node.value.id);
const adding = ref(false);
const panel = ref<InstanceType<typeof SidePanel>>();
const sections = [{ value: "api", label: "Inference API", icon: Radio }];
const query = ref("");
const selected = ref("");
const selectedCommit = ref("");
const selectedKey = ref("");
const downloading = ref<string>();
const editor = ref<{ revision: Snapshot; initial?: Model; copy: boolean }>();
const confirm = ref<{ title: string; message: string; execute: () => PromiseLike<void> }>();
const busy = ref(false);
const disabled = computed(() => busy.value || state.value?.draining || !!node.value?.problem);
const models = computed(() => state.value?.models ?? []);
const rows = computed(() => state.value ? overview(state.value) : []);
const filtered = computed(() => rows.value.filter(row => row.id.toLowerCase().includes(query.value.trim().toLowerCase())));
const row = computed(() => rows.value.find(r => r.id === selected.value));
const transfer = computed(() => row.value?.download);
const locked = computed(() => disabled.value || !!transfer.value && !transfer.value.problem);
const revision = computed(() => row.value?.revisions.find(s => s.commit === selectedCommit.value) ?? row.value?.revision);
const current = computed(() => row.value?.configs.filter(m => m.commit === revision.value?.commit) ?? []);
const model = computed(() => current.value.find(m => m.key === selectedKey.value) ??
  current.value.find(m => m.status === "Running") ?? current.value.find(m => m.enabled) ?? current.value[0]);
const copies = computed(() => row.value?.configs.filter(m => m.commit !== revision.value?.commit) ?? []);
const selection = computed(() => directory.value?.routes?.find(r => r.id === selected.value));
const servingNode = computed(() => nodes.value.find(n => n.id === selection.value?.node));
const allocation = computed(() => state.value?.workloads?.find(w => w.key === model.value?.key)?.gpuBytes);
const updates = computed(() => state.value?.updates?.filter(u => u.problem || u.current !== u.latest && u.latest !== u.dismissed) ?? []);
function conflicts(v: Model) {
  let total = v.memory;
  return models.value.filter(m => m.status === "Running" && m.devices.split(",").some(id => v.devices.split(",").includes(id)))
    .sort((a,b) => a.key.localeCompare(b.key)).filter(m => {
      if (v.policy !== "Shared" || m.policy !== "Shared" || total + m.memory > 100) return true;
      total += m.memory;
      return false;
    });
}
watch(() => node.value?.id, () => {
  managing.value = maintenance.value = tracking.value = false;
  query.value = "";
  selected.value = selectedCommit.value = "";
  selectedKey.value = "";
  editor.value = undefined;
  downloading.value = undefined;
  confirm.value = undefined;
});
async function run(action: () => PromiseLike<void>) {
  maintenance.value = false;
  busy.value = true;
  error.value = "";
  confirm.value = undefined;
  try { await action(); }
  catch (e) { error.value = String(e); }
  finally { busy.value = false; }
}
function select(id: string, commit = "", key = "") {
  selected.value = id;
  selectedCommit.value = commit;
  selectedKey.value = key;
  error.value = "";
  void nextTick(() => panel.value?.reveal());
}
function selectNode(id: string, model = "") {
  nodeID.value = id;
  query.value = "";
  void nextTick(() => select(model));
}
function inspect(m: Model) {
  query.value = "";
  select(m.id, m.commit, m.key);
}
function configure(row: ModelRow) {
  if (!row.revision) return;
  select(row.id, row.revision.commit);
  editor.value = { revision: row.revision, copy: false };
}
function launch(m: Model) {
  inspect(m);
  request(m, m.status === "Running" ? "Unload" : "Start");
}
function request(m: Model, action: string) {
  const execute = () => Library.Run(m.key, action);
  const affected = action === "Start" ? conflicts(m) : [];
  if (action === "Clear generated files") {
    confirm.value = { title: "Clear generated files?", message: "The next launch will rebuild these files. The downloaded revision stays on disk.", execute };
  } else if (affected.length) {
    confirm.value = { title: "Unload running configurations?", message: affected.map(c => c.id + " · " + c.name).join(", "), execute };
  } else run(execute);
}
function enable(m: Model) {
  const execute = () => Library.Enable(m.key, !m.enabled);
  if (!m.enabled && selection.value) {
    confirm.value = { title: "Switch API configuration?", message: servingNode.value?.name + " → " + node.value.name + " · " + m.name + " · " + m.commit.slice(0, 8), execute };
  } else run(execute);
}
function retry(d: Download) {
  run(() => d.needsRepair || d.repair ? Library.Repair(d.id, d.revision) : Library.Download(d.id, d.revision));
}
function remove(s: Snapshot) {
  confirm.value = {
    title: "Delete revision?",
    message: s.id + " · " + s.commit.slice(0, 8) + " · " + bytes(s.reclaim) + " reclaimable. Saved configurations will need this revision to run again.",
    execute: () => Library.RemoveRevision(s.id, s.commit),
  };
}
</script>

<template>
  <Frame :sections="sections">
    <template #api><APISettings /></template>
    <div v-if="connectionError || error || directory?.problem || directory?.draining" role="alert" class="border-b px-page py-2 text-destructive">
      {{ connectionError || error || directory?.problem || "Waiting for active work before updating…" }}
    </div>
    <main v-if="directory" class="flex min-h-0 flex-1 overflow-hidden">
      <NodeList v-if="nodes.length" :nodes="nodes" :current="node.id" @select="selectNode" @add="adding = true" />
      <div class="flex min-w-0 flex-1 flex-col">
        <PageHeader :title="node?.name ?? 'Models'" :note="node?.host">
          <Button v-if="node" size="sm" variant="outline" @click="managing = true">Manage node</Button>
          <IconButton label="Settings" @click="openSettings()"><Settings2 /></IconButton>
        </PageHeader>
        <div v-if="!node" class="m-auto grid justify-items-center gap-3 p-page text-center">
          <Server class="size-8 text-muted-foreground" />
          <h1 class="text-heading font-semibold">Add a node</h1>
          <p class="text-muted-foreground">Choose a Linux machine with Docker to download and run models.</p>
          <Button @click="adding = true">Add node</Button>
          <Button variant="ghost" @click="openSettings('connections')">Connections</Button>
        </div>
        <section v-else-if="state" class="@container min-w-0 flex-1 overflow-auto p-page" aria-label="Node details">
          <template v-if="node.problem">
            <p class="mb-4 text-destructive" role="alert">{{ node.problem }}</p>
            <p class="text-small text-muted-foreground">{{ node.lastSeen ? "Last refreshed " + new Date(node.lastSeen).toLocaleString() : "Waiting for the first successful refresh" }}</p>
            <p class="mt-3">Models, hardware and storage unavailable.</p>
          </template>
          <template v-else>
            <Runtime :key="node.id" :state="state" :disabled="!!disabled" @inspect="inspect">
              <div class="my-4 flex flex-wrap items-center gap-2">
                <h2 class="text-title font-semibold">Models</h2>
                <SearchInput v-model="query" :label="'Search ' + node.name" class="min-w-40 flex-1" />
                <Popover v-model:open="maintenance">
                  <PopoverTrigger as-child>
                    <Button size="sm" variant="outline" :disabled="disabled">Maintenance<ChevronDown /></Button>
                  </PopoverTrigger>
                  <PopoverContent align="end" class="grid w-48 gap-1 p-2">
                    <Button variant="ghost" class="justify-start" @click="run(Library.Refresh)">Rescan cache</Button>
                    <Button variant="ghost" class="justify-start" @click="run(Library.CheckUpdates)">Check for updates</Button>
                    <Button variant="ghost" class="justify-start" @click="maintenance = false; tracking = true">Tracking</Button>
                  </PopoverContent>
                </Popover>
                <Button size="sm" :disabled="disabled" @click="downloading = ''"><Plus />Download model</Button>
              </div>
              <div v-for="u in updates" :key="u.id+u.branch" class="mb-4 grid gap-2 border-b pb-3">
                <p v-if="u.problem" class="text-destructive">{{ u.id }} · {{ u.problem }}</p>
                <template v-else>
                  <div class="flex items-center gap-2">
                    <span class="flex-1">{{ u.id }} · {{ u.branch }} · {{ u.current.slice(0,8) }} → {{ u.latest.slice(0,8) }}</span>
                    <Button size="sm" variant="ghost" :disabled="disabled" @click="run(() => Library.Track('dismiss',u.id,u.branch,u.latest,true))">Dismiss</Button>
                    <Button size="sm" :disabled="disabled" @click="run(() => Library.Download(u.id,u.latest))">Download update</Button>
                  </div>
                  <details v-if="u.changes"><summary class="cursor-pointer text-small">Changed files</summary><p class="break-words text-small">{{ u.changes }}</p></details>
                </template>
              </div>
              <ModelRows :rows="filtered" :selected="selected" :disabled="!!disabled"
                @select="r => select(r.id, r.revision?.commit, r.model?.key)" @configure="configure"
                @run="launch" @cancel="id => run(() => Library.Cancel(id))" />
              <p v-if="!filtered.length" class="text-muted-foreground">{{ query.trim() ? "No matching models." : "No downloaded models." }}</p>
              <template #activity>
                <details class="border-b">
                  <summary class="cursor-pointer py-3 font-medium">Activity log</summary>
                  <Activity :node="node.id" :model="row?.id" />
                </details>
              </template>
            </Runtime>
          </template>
        </section>
      </div>
      <SidePanel v-if="!node?.problem && row" ref="panel" side="right" name="model" other="nodes" :initial="{width: 380, collapsed: false}" element="aside"
        landmark="Model details" label="details" :icon="Box" :minimum="300" shortcut="i">
        <template #title>Model details</template>
        <template #actions><IconButton label="Close panel" @click="selected = ''"><X /></IconButton></template>
        <div v-if="row" class="grid gap-4 overflow-auto p-4">
          <h2 class="break-words text-title font-semibold">{{ row.id }}</h2>
          <div v-if="transfer" class="grid gap-2">
            <p class="break-words text-small">Revision · {{ transfer.revision }}</p>
            <Transfer :download="transfer" />
            <p v-if="transfer.problem" role="alert" class="break-words text-destructive">{{ transfer.problem }}</p>
            <div class="flex flex-wrap gap-2">
              <Button variant="outline" size="sm" :disabled="disabled" @click="run(() => Library.Cancel(row!.id))">{{ transfer.problem ? "Dismiss" : transfer.repair ? "Cancel repair" : "Cancel download" }}</Button>
              <Button v-if="transfer.problem" size="sm" :disabled="disabled" @click="retry(transfer)">{{ transfer.needsRepair ? "Repair" : "Retry" }}</Button>
            </div>
            <p v-if="!transfer.problem && !revision?.complete" class="text-small text-muted-foreground">Create a configuration once the download finishes.</p>
          </div>
          <template v-if="revision">
            <div v-if="model" class="grid gap-2">
              <div class="flex items-center gap-2">
                <span class="flex-1 font-medium" :class="model.status === 'Running' && 'text-success'">{{ model.status === "Unloaded" && revision.complete ? "Ready" : model.status }}</span>
                <span>{{ model.enabled ? "API enabled" : "API disabled" }}</span>
              </div>
              <p v-if="!model.enabled && servingNode" class="text-small text-muted-foreground">The API currently serves this model from {{ servingNode.name }}.</p>
              <p v-if="model.problem" class="break-words whitespace-pre-wrap text-small text-destructive">{{ model.problem }}</p>
              <div v-if="model.enabled && selection?.available && state?.endpoint" class="flex items-center gap-2">
                <div class="min-w-0 flex-1">
                  <p class="text-small text-muted-foreground">API endpoint</p>
                  <code class="break-all">{{ state.endpoint }}</code>
                </div>
                <CopyButton :text="state.endpoint" label="Copy endpoint" />
              </div>
              <p v-if="model.status === 'Running'" class="text-small">
                {{ model.requests }} active · {{ model.tokens < 0 ? "—" : model.tokens.toFixed(1) }} tokens/s · KV cache {{ percent(model.kv * 100) }}
                <span class="block">Last request {{ model.latency ? model.latency + " ms" : "—" }}<template v-if="allocation !== undefined"> · {{ bytes(allocation) }} GPU</template></span>
                <span v-if="model.client" class="block break-words">{{ model.client }}</span>
              </p>
              <div class="flex flex-wrap gap-2">
                <Button v-if="pending(model)" size="sm" variant="outline" @click="Library.Cancel(model!.key)">Cancel</Button>
                <template v-else>
                  <Button size="sm" :disabled="locked || (!revision.complete && model.status !== 'Running')" @click="request(model!,model!.status === 'Running' ? 'Unload' : 'Start')">{{ model.status === "Running" ? "Stop" : "Start" }}</Button>
                  <Button size="sm" variant="outline" :disabled="locked || (!revision.complete && !model.enabled)" @click="enable(model!)">{{ model.enabled ? "Remove from API" : selection ? "Switch API configuration" : "Serve via API" }}</Button>
                </template>
              </div>
            </div>
            <div class="grid gap-2" :class="model && 'border-t pt-4'">
              <div class="flex flex-wrap items-center gap-2">
                <h3 class="flex-1 font-semibold">Configurations</h3>
                <Button size="sm" :disabled="locked || !revision.complete" @click="editor = { revision, copy: false }">New configuration</Button>
              </div>
              <Select v-if="model" :model-value="model.key" aria-label="Configuration" class="w-full" @update:model-value="value => selectedKey = String(value)">
                <option v-for="m in current" :key="m.key" :value="m.key">{{ m.name }} · {{ m.engine }} · {{ m.status === "Unloaded" && revision.complete ? "Ready" : m.status }}</option>
              </Select>
              <details v-if="revision.complete && copies.length" class="text-small">
                <summary class="cursor-pointer">Copy from another revision</summary>
                <button v-for="m in copies" :key="m.key" class="block w-full py-2 text-left hover:bg-accent" @click="editor = { revision, initial: m, copy: true }">{{ m.name }} · {{ m.commit.slice(0,8) }}</button>
              </details>
              <template v-if="model">
                <dl class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-2 text-small">
                  <dt>Engine</dt><dd>{{ model.engine }}</dd>
                  <dt>Image</dt><dd class="break-all">{{ model.image }}</dd>
                  <dt>Storage</dt><dd>{{ model.imageLocal ? bytes(model.imageBytes) + " image" : "Image missing" }} · {{ bytes(model.generated) }} generated</dd>
                  <dt>Devices</dt><dd>{{ model.devices.split(",").map(id => state?.devices?.find(d => d.id === id)?.name ?? id).join(", ") }} · {{ percent(model.memory) }} target</dd>
                  <dt>Context</dt><dd>{{ model.context ? model.context.toLocaleString() : "Automatic" }} · {{ model.quantization || "Automatic" }} quantization</dd>
                  <dt>Policy</dt><dd>{{ model.policy }}</dd>
                  <dt>Offline</dt><dd>{{ revision.verified && model.imageLocal && model.tested ? "Launch tested" : "Check weights, image and launch" }}</dd>
                </dl>
                <div v-if="!pending(model)" class="flex flex-wrap gap-2">
                  <Button size="sm" variant="outline" :disabled="locked || !revision.complete || model.enabled || model.status === 'Running'" @click="editor = { revision, initial: model, copy: false }">Edit configuration</Button>
                  <Button size="sm" variant="ghost" :disabled="locked || !revision.complete" @click="editor = { revision, initial: model, copy: true }">Duplicate</Button>
                  <Button size="sm" variant="ghost" :disabled="locked || model.enabled || model.status === 'Running' || !model.generated" @click="request(model!, 'Clear generated files')">Clear generated files</Button>
                  <Button size="sm" variant="ghost" :disabled="locked || model.enabled || model.status === 'Running'" @click="confirm = { title: 'Delete configuration?', message: model!.name + ' and its generated files', execute: () => Library.Delete(model!.key) }">Delete configuration</Button>
                </div>
              </template>
            </div>
            <div class="grid gap-2 border-t pt-4">
              <h3 class="font-semibold">Revision</h3>
              <Select v-if="row.revisions.length > 1" aria-label="Revision"
                :model-value="revision.commit" @update:model-value="value => { selectedCommit = String(value); selectedKey = '' }">
                  <option v-for="s in row.revisions" :key="s.commit" :value="s.commit">{{ s.commit.slice(0, 12) || "Pending" }} · {{ status(s) }}</option>
                </Select>
              <code v-else class="break-all text-small">{{ revision.commit || "Pending" }}</code>
              <p class="text-small">{{ status(revision) }} · {{ bytes(revision.bytes) }} · {{ bytes(revision.reclaim) }} reclaimable</p>
              <div v-if="!transfer || transfer.problem" class="flex flex-wrap gap-2">
                <Button v-if="!transfer && !revision.verified" size="sm" variant="outline" :disabled="disabled" @click="run(() => Library.Download(revision!.id,revision!.commit || model?.revision || 'main'))">{{ revision.complete ? "Verify" : "Download" }}</Button>
                <Button size="sm" variant="outline" :disabled="disabled" @click="downloading = revision.id">Download revision</Button>
                <Button v-if="!transfer && (revision.bytes || revision.complete)" size="sm" variant="outline" :disabled="disabled" @click="run(() => Library.Repair(revision!.id,revision!.commit))">Repair</Button>
                <Button v-if="revision.complete" size="sm" variant="outline" :disabled="disabled" @click="run(() => Library.KeepOffline(revision!.id,revision!.commit,!revision!.offline))">{{ revision.offline ? "Allow removal" : "Keep offline" }}</Button>
                <Button v-if="revision.bytes || revision.complete" size="sm" variant="ghost" :disabled="disabled || revision.offline || current.some(m => m.enabled || m.status !== 'Unloaded')" @click="remove(revision)">Delete revision</Button>
              </div>
            </div>
          </template>
        </div>
      </SidePanel>
    </main>
    <TrackingDialog v-if="tracking && node && state" :node="node.id" :updates="state.updates ?? []" :revisions="state.revisions ?? []" @close="tracking = false" />
    <NodeDialog v-if="managing && node" :node="node" :local="!node.host" @close="managing = false" @added="managing = false" @removed="managing = false; nodeID = ''" />
    <NodeDialog v-if="adding" :local="!!directory?.local" @close="adding = false" @added="id => { nodeID = id; adding = false }" />
    <DownloadDialog v-if="downloading !== undefined" :node="node.id" :initial="downloading" @close="downloading = undefined" @started="id => { query = ''; select(id) }" />
    <ModelEditor v-if="editor" :node="node.id" v-bind="editor" :devices="state?.devices ?? []" @close="editor = undefined" @saved="key => { selectedKey = key; editor = undefined }" />
    <Dialog :open="!!confirm" @update:open="open => !open && (confirm = undefined)">
      <DialogContent v-if="confirm" :aria-describedby="undefined">
        <DialogTitle>{{ confirm.title }}</DialogTitle>
        <p class="break-words">{{ confirm.message }}</p>
        <DialogFooter>
          <Button variant="outline" @click="confirm = undefined">Cancel</Button>
          <Button @click="run(confirm.execute)">Confirm</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </Frame>
</template>
