<script setup lang="ts">
import { computed, ref, watch, nextTick } from "vue";
import { Box, Plus, Settings2, Activity as ActivityIcon, Radio, X, Server } from "lucide-vue-next";
import { Control, type Model, type Snapshot, type State, type Directory } from "@backend";
import { library } from "./node";
import NodeList from "./NodeList.vue";
import ImagesDialog from "./ImagesDialog.vue";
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
const images = ref(false);
const tracking = ref(false);
const node = computed(() => nodes.value.find(n => n.id === nodeID.value) ?? nodes.value[0]);
const snapshot = useLive<State | null>(() => node.value ? Control.Snapshot(node.value.id) : null, null, connectionError);
const state = computed(() => snapshot.value?.nodeID === node.value?.id ? snapshot.value : null);
const Library = library(() => node.value.id);
const adding = ref(false);
const activity = ref(false);
const panel = ref<InstanceType<typeof SidePanel>>();
const sections = [{ value: "api", label: "Inference API", icon: Radio }];
const results = computed(() => nodes.value.flatMap(n => (n.models ?? [])
  .filter(id => id.toLowerCase().includes(query.value.trim().toLowerCase()))
  .map(id => ({ node: n, id }))));

const query = ref("");
const selected = ref("");
const selectedKey = ref("");
const downloading = ref<string>();
const editor = ref<{ revision: Snapshot; initial?: Model; copy: boolean }>();
const confirm = ref<{ title: string; message: string; execute: () => PromiseLike<void> }>();
const busy = ref(false);
const disabled = computed(() => busy.value || state.value?.draining || !!node.value?.problem);
const models = computed(() => state.value?.models ?? []);
const key = (s: Snapshot) => s.id + "@" + s.commit;
const revisions = computed(() => {
  const list = [...state.value?.revisions ?? []];
  for (const m of models.value) {
    if (!list.some(s => s.id === m.id && s.commit === m.commit)) {
      list.push({ id: m.id, commit: m.commit, bytes: 0, reclaim: 0, offline: false, complete: false, verified: false });
    }
  }
  return list;
});
const revision = computed(() => revisions.value.find(s => key(s) === selected.value) ??
  revisions.value.find(s => s.id === selected.value));
const rows = computed(() => [...new Set(revisions.value.map(s => s.id))].map(id => {
  const matches = revisions.value.filter(s => s.id === id);
  return matches.find(s => configs(s).some(m => m.enabled)) ?? matches.find(s => s.verified) ?? matches[0];
}));
const selection = computed(() => directory.value?.routes?.find(r => r.id === revision.value?.id));
const servingNode = computed(() => nodes.value.find(n => n.id === selection.value?.node));
const configs = (s: Snapshot) => models.value.filter(m => m.id === s.id && m.commit === s.commit);
const current = computed(() => revision.value ? configs(revision.value) : []);
const model = computed(() => current.value.find(m => m.key === selectedKey.value) ?? current.value.find(m => m.enabled) ?? current.value[0]);
const copies = computed(() => models.value.filter(m => m.id === revision.value?.id && m.commit !== revision.value.commit));

const updates = computed(() => state.value?.updates?.filter(u => u.problem || u.current !== u.latest && u.latest !== u.dismissed) ?? []);
const pending = (m: Model) => !["Running", "Unloaded"].includes(m.status);
const status = (s: Snapshot) => s.verified ? "Verified" : s.complete ? "External cache" : s.bytes ? "Incomplete" : "Missing";
const conflicts = computed(() => {
  const v = model.value;
  if (!v || v.status === "Running") return [];
  let total = v.memory;
  return models.value.filter(m => m.status === "Running" && m.devices.split(",").some(id => v.devices.split(",").includes(id)))
    .sort((a,b) => a.key.localeCompare(b.key)).filter(m => {
      if (v.policy !== "Shared" || m.policy !== "Shared" || total + m.memory > 100) return true;
      total += m.memory;
      return false;
    });
});
watch(() => node.value?.id, () => {
  managing.value = images.value = tracking.value = false;
  activity.value = false;
  query.value = "";
  selected.value = "";
  selectedKey.value = "";
  editor.value = undefined;
  downloading.value = undefined;
  confirm.value = undefined;
});
async function run(action: () => PromiseLike<void>) {
  busy.value = true;
  error.value = "";
  confirm.value = undefined;
  try { await action(); }
  catch (e) { error.value = String(e); }
  finally { busy.value = false; }
}
function select(s: Snapshot) {
  activity.value = false;
  void nextTick(() => panel.value?.reveal());
  selected.value = key(s);
  selectedKey.value = "";
  error.value = "";
}
function inspect(m: Model) {
  activity.value = false;
  void nextTick(() => panel.value?.reveal());
  query.value = "";
  selected.value = m.id + "@" + m.commit;
  selectedKey.value = m.key;
}
function request(m: Model, action: string) {
  const execute = () => Library.Run(m.key, action);
  if (action === "Clear generated files") {
    confirm.value = { title: "Clear generated files?", message: "The next launch will rebuild these files. The downloaded revision stays on disk.", execute };
  } else if (action === "Start" && conflicts.value.length) {
    confirm.value = { title: "Unload running configurations?", message: conflicts.value.map(c => c.id + " · " + c.name).join(", "), execute };
  } else run(execute);
}
function enable(m: Model) {
  const execute = () => Library.Enable(m.key, !m.enabled);
  if (!m.enabled && selection.value) {
    confirm.value = { title: "Switch API configuration?", message: servingNode.value?.name + " → " + node.value.name + " · " + m.name + " · " + m.commit.slice(0, 8), execute };
  } else run(execute);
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
      <NodeList v-if="nodes.length" :nodes="nodes" :current="node.id" @select="id => { nodeID = id; query = ''; selected = ''; activity = false }" @add="adding = true" />
      <div class="flex min-w-0 flex-1 flex-col">
        <PageHeader :title="node?.name ?? 'Models'" :note="node?.host">
          <Button v-if="node" size="sm" variant="outline" @click="managing = true">Manage node</Button>
          <SearchInput v-if="node" v-model="query" label="Search all nodes" class="w-48" />
          <IconButton v-if="node" label="Activity" :aria-pressed="activity" @click="activity = !activity; panel?.reveal()"><ActivityIcon /></IconButton>
          <IconButton label="Settings" @click="openSettings()"><Settings2 /></IconButton>
        </PageHeader>
        <div v-if="!node" class="m-auto grid justify-items-center gap-3 p-page text-center">
          <Server class="size-8 text-muted-foreground" />
          <h1 class="text-heading font-semibold">Add a node</h1>
          <p class="text-muted-foreground">Choose a Linux machine with Docker to download and run models.</p>
          <Button @click="adding = true">Add node</Button>
          <Button variant="ghost" @click="openSettings('connections')">Connections</Button>
        </div>
        <section v-else-if="query.trim()" class="overflow-auto p-page">
          <p v-if="!results.length">No matching models.</p>
          <button v-for="item in results" :key="item.node.id + item.id" class="flex w-full gap-3 border-b py-3 text-left hover:bg-accent"
            @click="nodeID = item.node.id; query = ''; nextTick(() => { selected = item.id; selectedKey = ''; panel?.reveal() })">
            <span class="flex-1 break-all font-medium">{{ item.id }}</span><span>{{ item.node.name }}</span>
          </button>
        </section>
        <section v-else-if="state" class="min-w-0 flex-1 overflow-auto p-page" aria-label="Node details">
          <template v-if="node.problem">
            <p class="mb-4 text-destructive" role="alert">{{ node.problem }}</p>
            <p class="text-small text-muted-foreground">{{ node.lastSeen ? "Last refreshed " + new Date(node.lastSeen).toLocaleString() : "Waiting for the first successful refresh" }}</p>
            <p class="mt-3">Models, hardware and storage unavailable.</p>
          </template>
          <template v-else>
          <div class="mb-4 flex flex-wrap items-center gap-2">
            <h2 class="flex-1 font-semibold">Models</h2>
            <Button size="sm" variant="ghost" :disabled="disabled" @click="images = true">Engine images</Button>
            <Button size="sm" variant="ghost" :disabled="disabled" @click="tracking = true">Tracking</Button>
            <Button size="sm" variant="ghost" :disabled="disabled" @click="run(Library.Refresh)">Rescan cache</Button>
            <Button size="sm" variant="outline" :disabled="disabled" @click="run(Library.CheckUpdates)">Check for updates</Button>
            <Button size="sm" :disabled="disabled" @click="downloading = ''"><Plus />Download model</Button>
          </div>
          <div v-for="d in state.downloads" :key="d.id" class="mb-4 grid gap-2 border-b pb-3">
            <div class="flex items-center gap-3">
              <strong class="flex-1 break-all">{{ d.id }} · {{ d.revision.slice(0, 12) }}</strong>
              <span v-if="!d.problem">{{ d.total ? bytes(d.progress) + " / " + bytes(d.total) : "Resolving…" }}</span>
              <Button variant="outline" size="sm" @click="Library.Cancel(d.id)">{{ d.problem ? "Dismiss" : "Cancel download" }}</Button>
              <Button v-if="d.needsRepair" size="sm" @click="run(() => Library.Repair(d.id,d.revision))">Repair</Button>
              <Button v-else-if="d.problem" size="sm" @click="run(() => d.repair ? Library.Repair(d.id,d.revision) : Library.Download(d.id,d.revision))">Retry</Button>
            </div>
            <progress v-if="!d.problem && d.total" class="w-full" :value="d.progress" :max="d.total" :aria-label="d.id" />
            <p v-if="d.problem" role="alert" class="break-words text-destructive">{{ d.problem }}</p>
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
          <p v-if="!rows.length" class="text-muted-foreground">No downloaded models.</p>
          <div v-for="s in rows" :key="s.id" class="border-b">
            <button class="flex w-full items-center gap-3 rounded-md px-3 py-3 text-left hover:bg-accent"
              :class="revision?.id === s.id && 'bg-accent'" :aria-pressed="revision?.id === s.id" @click="select(s)">
              <Box class="size-4 shrink-0 text-muted-foreground" />
              <span class="min-w-0 flex-1 break-words font-medium">{{ s.id }}
                <span class="block text-small font-normal text-muted-foreground">{{ revisions.filter(r => r.id === s.id).length }} {{ revisions.filter(r => r.id === s.id).length === 1 ? "revision" : "revisions" }} · {{ bytes(s.bytes) }}</span>
              </span>
              <span class="text-small">{{ models.some(m => m.id === s.id && m.status === 'Running') ? "Running" : status(s) }}</span>
              <span v-if="models.some(m => m.id === s.id && m.enabled)" class="text-small">API enabled</span>
            </button>
          </div>
          <div class="mt-6 border-t pt-4">
            <Runtime :state="state" :disabled="!!disabled" @inspect="inspect" @unload="m => request(m,'Unload')" />
          </div>
          </template>
        </section>
      </div>
      <SidePanel v-if="activity || !node?.problem && revision && !query" ref="panel" side="right" name="model" other="nodes" :initial="{width: 380, collapsed: false}" element="aside"
        :landmark="activity ? 'Activity' : 'Model details'" label="details" :icon="activity ? ActivityIcon : Box" :minimum="300" shortcut="i">
        <template #title>{{ activity ? "Activity" : "Model details" }}</template>
        <template #actions><IconButton label="Close panel" @click="activity ? activity = false : selected = ''"><X /></IconButton></template>
        <Activity v-if="activity" :node="node.id" :model="revision?.id" />
        <template v-else-if="revision">
          <div class="grid gap-4 overflow-auto p-4">
            <div>
              <h2 class="break-all font-semibold">{{ revision.id }}</h2>
              <label class="mt-2 grid gap-1 text-small">Revision
                <Select :model-value="key(revision)" @update:model-value="value => { selected = String(value); selectedKey = '' }">
                  <option v-for="s in revisions.filter(r => r.id === revision!.id)" :key="key(s)" :value="key(s)">{{ s.commit.slice(0, 12) || "Pending" }} · {{ status(s) }}</option>
                </Select>
              </label>
            </div>
            <div class="grid gap-2">
              <p class="text-small">{{ status(revision) }} · {{ bytes(revision.bytes) }} · {{ bytes(revision.reclaim) }} reclaimable</p>
              <div class="flex flex-wrap gap-2">
                <Button size="sm" variant="outline" @click="downloading = revision.id">Download revision</Button>
                <Button v-if="!revision.verified" size="sm" variant="outline" :disabled="disabled" @click="run(() => Library.Download(revision!.id,revision!.commit || model?.revision || 'main'))">{{ revision.complete ? "Verify" : "Download" }}</Button>
                <Button v-if="revision.bytes || revision.complete" size="sm" variant="outline" :disabled="disabled" @click="run(() => Library.Repair(revision!.id,revision!.commit))">Repair</Button>
                <Button v-if="revision.complete" size="sm" variant="outline" :disabled="disabled" @click="run(() => Library.KeepOffline(revision!.id,revision!.commit,!revision!.offline))">{{ revision.offline ? "Allow removal" : "Keep offline" }}</Button>
                <Button v-if="revision.bytes || revision.complete" size="sm" variant="ghost" :disabled="disabled || revision.offline || current.some(m => m.enabled || m.status !== 'Unloaded')" @click="remove(revision)">Delete revision</Button>
              </div>
            </div>
            <div class="grid gap-2 border-t pt-4">
              <div class="flex flex-wrap items-center gap-2">
                <h3 class="flex-1 font-semibold">Configurations</h3>
                <Button size="sm" :disabled="disabled || !revision.complete" @click="editor = { revision, copy: false }">New configuration</Button>
              </div>
              <Select v-if="model" :model-value="model.key" aria-label="Configuration" class="w-full" @update:model-value="value => selectedKey = String(value)">
                <option v-for="m in current" :key="m.key" :value="m.key">{{ m.name }} · {{ m.engine }} · {{ m.status }}</option>
              </Select>
              <details v-if="revision.complete && copies.length" class="text-small">
                <summary class="cursor-pointer">Copy from another revision</summary>
                <button v-for="m in copies" :key="m.key" class="block w-full py-2 text-left hover:bg-accent" @click="editor = { revision, initial: m, copy: true }">{{ m.name }} · {{ m.commit.slice(0,8) }}</button>
              </details>
              <template v-if="model">
                <div class="flex items-center gap-2">
                  <span class="flex-1 font-medium">{{ model.status }}</span>
                  <span>{{ model.enabled ? "API enabled" : "API disabled" }}</span>
                </div>
                <p v-if="!model.enabled && servingNode" class="text-small text-muted-foreground">The API currently serves this model from {{ servingNode.name }}.</p>
                <p v-if="model.problem" class="break-words whitespace-pre-wrap text-small text-destructive">{{ model.problem }}</p>
                <dl class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-2 text-small">
                  <dt>Engine</dt><dd>{{ model.engine }}</dd>
                  <dt>Image</dt><dd class="break-all">{{ model.image }}</dd>
                  <dt>Storage</dt><dd>{{ model.imageLocal ? bytes(model.imageBytes) + " image" : "Image missing" }} · {{ bytes(model.generated) }} generated</dd>
                  <dt>Devices</dt><dd>{{ model.devices.split(",").map(id => state?.devices?.find(d => d.id === id)?.name ?? id).join(", ") }} · {{ percent(model.memory) }} target</dd>
                  <dt>Context</dt><dd>{{ model.context ? model.context.toLocaleString() : "Automatic" }} · {{ model.quantization || "Automatic" }} quantization</dd>
                  <dt>Policy</dt><dd>{{ model.policy }}</dd>
                  <dt>Offline</dt><dd>{{ revision.verified && model.imageLocal && model.tested ? "Launch tested" : "Check weights, image and launch" }}</dd>
                </dl>
                <p v-if="model.status === 'Running'" class="text-small">{{ model.requests }} active · {{ model.tokens < 0 ? "—" : model.tokens.toFixed(1) }} tokens/s · KV cache {{ percent(model.kv * 100) }}</p>
                <div class="flex flex-wrap gap-2">
                  <Button v-if="pending(model)" size="sm" variant="outline" @click="Library.Cancel(model!.key)">Cancel</Button>
                  <template v-else>
                    <Button size="sm" :disabled="disabled || (!revision.complete && model.status !== 'Running')" @click="request(model!,model!.status === 'Running' ? 'Unload' : 'Start')">{{ model.status === "Running" ? "Unload" : "Load model" }}</Button>
                    <Button size="sm" variant="outline" :disabled="disabled || (!revision.complete && !model.enabled)" @click="enable(model!)">{{ model.enabled ? "Remove from API" : selection ? "Switch API configuration" : "Serve via API" }}</Button>
                    <Button size="sm" variant="outline" :disabled="disabled || !revision.complete || model.enabled || model.status === 'Running'" @click="editor = { revision, initial: model, copy: false }">Edit configuration</Button>
                    <Button size="sm" variant="ghost" :disabled="disabled || !revision.complete" @click="editor = { revision, initial: model, copy: true }">Duplicate</Button>
                    <Button size="sm" variant="ghost" :disabled="disabled || model.enabled || model.status === 'Running' || !model.generated" @click="request(model!, 'Clear generated files')">Clear generated files</Button>
                    <Button size="sm" variant="ghost" :disabled="disabled || model.enabled || model.status === 'Running'" @click="confirm = { title: 'Delete configuration?', message: model!.name + ' and its generated files', execute: () => Library.Delete(model!.key) }">Delete configuration</Button>
                  </template>
                </div>
              </template>
            </div>
          </div>
        </template>
      </SidePanel>
    </main>
    <ImagesDialog v-if="images && node" :node="node.id" @close="images = false" />
    <TrackingDialog v-if="tracking && node && state" :node="node.id" :updates="state.updates ?? []" :revisions="state.revisions ?? []" @close="tracking = false" />
    <NodeDialog v-if="managing && node" :node="node" :local="!node.host" @close="managing = false" @added="managing = false" @removed="managing = false; nodeID = ''" />
    <NodeDialog v-if="adding" :local="!!directory?.local" @close="adding = false" @added="id => { nodeID = id; adding = false }" />
    <DownloadDialog v-if="downloading !== undefined" :node="node.id" :initial="downloading" @close="downloading = undefined" />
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
