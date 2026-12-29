<script setup lang="ts">
import { computed, ref, watch, nextTick } from "vue";
import { Box, Plus, Settings2, ChevronDown, Radio, X, Server } from "lucide-vue-next";
import { Control, type Download, type Model, type Snapshot, type State, type Directory, type SavedRecipe } from "@backend";
import { library } from "./node";
import NodeList from "./NodeList.vue";
import Installations from "./Installations.vue";
import InstallDialog from "./InstallDialog.vue";
import Transfer from "./Transfer.vue";
import { overview, status } from "./overview";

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
import RecipeDialog from "./RecipeDialog.vue";
import Runtime from "./Runtime.vue";
import { bytes } from "./format";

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

const downloading = ref<string>();
const editor = ref<{initial?: SavedRecipe; cached?: Snapshot}>();
const install = ref<{nodeID: string; recipeID: string}>();
const recipeID = ref("");
const recipes = computed(() => directory.value?.recipes ?? []);
const recipe = computed(() => recipes.value.find(r => r.id === recipeID.value));
const config = computed(() => recipe.value?.settings);
function selectRecipe(id: string) {
  recipeID.value = id;
  selected.value = "";
  error.value = "";
}
async function exportRecipe(r: SavedRecipe) {
  try {
    const text = await Control.ExportRecipe(r.id);
    const link = document.createElement("a");
    link.href = URL.createObjectURL(new Blob([text], {type:"application/yaml"}));
    link.download = r.settings.name.replace(/[^a-zA-Z0-9.-]/g, "-") + ".yaml";
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
  } catch (e) { error.value = String(e); }
}
const confirm = ref<{ title: string; message: string; execute: () => PromiseLike<void> }>();
const busy = ref(false);
const disabled = computed(() => busy.value || state.value?.draining || !!node.value?.problem);
const rows = computed(() => state.value ? overview(state.value) : []);
const filtered = computed(() => rows.value.filter(row => row.id.toLowerCase().includes(query.value.trim().toLowerCase())));
const row = computed(() => rows.value.find(r => r.id === selected.value));
const transfer = computed(() => row.value?.download);
const revision = computed(() => row.value?.revisions.find(s => s.commit === selectedCommit.value) ?? row.value?.revision);
const current = computed(() => row.value?.configs.filter(m => m.commit === revision.value?.commit) ?? []);
const updates = computed(() => state.value?.updates?.filter(u => u.problem || u.current !== u.latest && u.latest !== u.dismissed) ?? []);
watch(() => node.value?.id, () => {
  managing.value = maintenance.value = tracking.value = false;
  query.value = "";
  selected.value = selectedCommit.value = "";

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
function select(id: string, commit = "") {
  selected.value = id;
  selectedCommit.value = commit;

  error.value = "";
  void nextTick(() => panel.value?.reveal());
}
function selectNode(id: string, model = "") {
  recipeID.value = "";
  nodeID.value = id;
  query.value = "";
  void nextTick(() => select(model));
}
function inspect(m: Model) {
  query.value = "";
  selectRecipe(m.recipeID);
}
function retry(d: Download) {
  run(() => d.needsRepair || d.repair ? Library.Repair(d.id, d.revision) : Library.Download(d.id, d.revision));
}
function remove(s: Snapshot) {
  confirm.value = {
    title: "Delete revision?",
    message: s.id + " · " + s.commit.slice(0, 8) + " · " + bytes(s.reclaim) + " reclaimable. Installed recipes will need this revision to run again.",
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
      <NodeList :nodes="nodes" :recipes="recipes" :recipe="recipeID" :current="node?.id ?? ''"
        @select="selectNode" @recipe="selectRecipe" @add="adding = true" @create="editor = {}" />
      <div class="flex min-w-0 flex-1 flex-col">
        <PageHeader :title="config?.name ?? node?.name ?? 'Models'" :note="config ? config.engine : node?.host">
          <template v-if="recipe">
            <Button size="sm" variant="outline" @click="editor = {initial:recipe}">Edit</Button>
            <Button size="sm" variant="outline" @click="exportRecipe(recipe)">Export YAML</Button>
            <Button size="sm" @click="install = {nodeID:'',recipeID}">Install on node</Button>
          </template>
          <template v-else-if="node">
            <Button size="sm" variant="outline" @click="managing = true">Manage node</Button>
            <Button size="sm" :disabled="disabled" @click="install = {nodeID:node.id,recipeID:''}"><Plus />Install recipe</Button>
          </template>
          <IconButton label="Settings" @click="openSettings()"><Settings2 /></IconButton>
        </PageHeader>
        <section v-if="recipe && config" class="min-h-0 flex-1 overflow-auto p-page" aria-label="Recipe details">
          <h2 class="mb-3 text-title font-semibold">Installations</h2>
          <Installations :nodes="nodes" :recipes="recipes" :recipeID="recipeID" :disabled="busy || !!directory.draining"
            @select="selectNode" @update="(nodeID,recipeID) => install = {nodeID,recipeID}" />
          <div class="mt-6 flex items-center justify-between">
            <h2 class="text-title font-semibold">Settings</h2>
            <Button variant="outline" size="sm" @click="editor = {initial:{id:'', version:0, settings:{...config,name:config.name + ' copy'}}}">Duplicate</Button>
          </div>
          <dl class="mt-3 grid grid-cols-2 gap-4 rounded-lg border p-card">
            <div><dt class="text-muted-foreground">Model</dt><dd class="break-all font-medium">{{ config.id }}</dd></div>
            <div><dt class="text-muted-foreground">Hardware</dt><dd>{{ config.count }} × {{ config.hardware || "device" }} · Single node</dd></div>
            <div><dt class="text-muted-foreground">Context length</dt><dd>{{ config.context || "Default" }}</dd></div>
            <div><dt class="text-muted-foreground">Memory target</dt><dd>{{ config.memory }}%</dd></div>
            <div><dt class="text-muted-foreground">Quantization</dt><dd>{{ config.quantization || "Automatic" }}</dd></div>
            <div><dt class="text-muted-foreground">Version</dt><dd>{{ recipe.version }}</dd></div>
            <div><dt class="text-muted-foreground">Revision</dt><dd class="break-all font-mono text-small">{{ config.revision }}</dd></div>
            <div><dt class="text-muted-foreground">Engine image</dt><dd class="break-all font-mono text-small">{{ config.image }}</dd></div>
            <div v-if="config.source" class="col-span-2"><dt class="text-muted-foreground">Template</dt><dd class="break-all">{{ config.source }}</dd></div>
          </dl>
        </section>
        <div v-else-if="!node" class="m-auto grid justify-items-center gap-3 p-page text-center">
          <Server class="size-8 text-muted-foreground" />
          <h1 class="text-heading font-semibold">Create a recipe or add a node</h1>
          <p class="text-muted-foreground">Install recipes on a Linux machine with Docker.</p>
          <Button @click="editor = {}">New recipe</Button>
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
              <div class="my-4 flex items-center justify-between">
                <h2 class="text-title font-semibold">Installed recipes</h2>
                <span class="text-small text-muted-foreground">{{ state.queue }} queued</span>
              </div>
              <Installations :nodes="[node]" :recipes="recipes" recipeID="" :disabled="!!disabled"
                @select="selectRecipe" @update="(nodeID,recipeID) => install = {nodeID,recipeID}" />
              <details class="mt-6" :open="!!selected || !!state.downloads?.length">
                <summary class="cursor-pointer text-title font-semibold">Model cache · {{ bytes(state.cacheBytes) }}</summary>
              <div class="my-4 flex flex-wrap items-center gap-2">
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
              <div v-for="entry in filtered" :key="entry.id" class="flex items-center gap-3 border-b py-3">
                <button class="min-w-0 flex-1 break-all text-left font-medium hover:underline" @click="select(entry.id,entry.revision?.commit)">
                  {{ entry.id }} <span class="block text-small text-muted-foreground">{{ entry.revisions.length }} revisions</span>
                </button>
                <Transfer v-if="entry.download" :download="entry.download" />
                <Button v-if="entry.download && !entry.download.problem" variant="outline" size="sm" @click="run(() => Library.Cancel(entry.id))">Cancel</Button>
              </div>
              <p v-if="!filtered.length" class="text-muted-foreground">{{ query.trim() ? "No matching models." : "No downloaded models." }}</p>
              </details>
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
      <SidePanel v-if="!recipe && !node?.problem && row" ref="panel" side="right" name="model" other="nodes" :initial="{width: 380, collapsed: false}" element="aside"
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
            <p v-if="!transfer.problem && !revision?.complete" class="text-small text-muted-foreground">Create a recipe once the download finishes.</p>
          </div>
          <template v-if="revision">
            <Button v-if="revision.complete" @click="editor = {cached:revision}">Create recipe</Button>
            <div class="grid gap-2 border-t pt-4">
              <h3 class="font-semibold">Revision</h3>
              <Select v-if="row.revisions.length > 1" aria-label="Revision"
                :model-value="revision.commit" @update:model-value="value => { selectedCommit = String(value);  }">
                  <option v-for="s in row.revisions" :key="s.commit" :value="s.commit">{{ s.commit.slice(0, 12) || "Pending" }} · {{ status(s) }}</option>
                </Select>
              <code v-else class="break-all text-small">{{ revision.commit || "Pending" }}</code>
              <p class="text-small">{{ status(revision) }} · {{ bytes(revision.bytes) }} · {{ bytes(revision.reclaim) }} reclaimable</p>
              <div v-if="!transfer || transfer.problem" class="flex flex-wrap gap-2">
                <Button v-if="!transfer && !revision.verified" size="sm" variant="outline" :disabled="disabled" @click="run(() => Library.Download(revision!.id,revision!.commit || 'main'))">{{ revision.complete ? "Verify" : "Download" }}</Button>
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
    <NodeDialog v-if="adding" :local="!!directory?.local" @close="adding = false" @added="id => { selectNode(id); adding = false }" />
    <DownloadDialog v-if="downloading !== undefined" :node="node.id" :initial="downloading" @close="downloading = undefined" @started="id => { query = ''; select(id) }" />
    <RecipeDialog v-if="editor" :initial="editor.initial" :cached="editor.cached" @close="editor = undefined" @saved="id => { editor = undefined; selectRecipe(id) }" />
    <InstallDialog v-if="install" v-bind="install" :nodes="nodes" :recipes="recipes" @close="install = undefined"
      @installed="id => { install = undefined; selectNode(id) }" />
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
