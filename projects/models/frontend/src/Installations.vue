<script setup lang="ts">
import { computed, ref } from "vue";
import type { NodeSummary, SavedRecipe, Model } from "@backend";
import { Server, BookOpen, Play, Square, Ellipsis } from "lucide-vue-next";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";
import IconButton from "@ui/components/IconButton.vue";
import { Dialog, DialogContent, DialogTitle, DialogFooter } from "@ui/components/dialog";
import Transfer from "./Transfer.vue";
import { library } from "./node";
import { percent } from "./format";

const props = defineProps<{ nodes: NodeSummary[]; recipes: SavedRecipe[]; recipeID: string; disabled: boolean }>();
const emit = defineEmits<{ select: [id: string]; update: [node: string, recipe: string] }>();
const rows = computed(() => props.nodes.flatMap(node => (node.installations ?? [])
  .filter(m => !props.recipeID || m.recipeID === props.recipeID)
  .map(m => ({ node, m, recipe: props.recipes.find(r => r.id === m.recipeID) }))));
const transfers = computed(() => props.nodes.flatMap(node => (node.transfers ?? [])
  .filter(d => d.recipeID && (!props.recipeID || props.recipeID === d.recipeID))
  .map(d => ({ node, d, recipe: props.recipes.find(r => r.id === d.recipeID) }))));
const detail = ref<{ node: NodeSummary; m: Model }>();
const alias = ref("");
const busy = ref(false);
const error = ref("");
const confirm = ref(false);
function open(node: NodeSummary, m: Model) {
  detail.value = { node, m };
  alias.value = m.alias || m.id;
  confirm.value = false;
  error.value = "";
}
async function run(work: () => Promise<void>) {
  error.value = "";
  busy.value = true;
  try { await work(); detail.value = undefined; }
  catch (e) { error.value = String(e); }
  finally { busy.value = false; }
}
function publish(node: NodeSummary, m: Model, name: string) {
  void run(() => library(node.id).Enable(m.key, !m.enabled, name.trim()));
}
</script>

<template>
  <div class="grid gap-2">
    <div v-for="{node,d,recipe} in transfers" :key="node.id+d.id" class="flex items-center gap-4 border-b py-3">
      <div class="min-w-0 flex-1">
        <p class="font-medium">{{ recipe?.settings.name }} · {{ node.name }}</p>
        <p v-if="d.image && !d.problem">Pulling engine image…</p>
        <Transfer v-else :download="d" />
        <p v-if="d.problem" class="break-words text-destructive">{{ d.problem }}</p>
      </div>
      <Button variant="outline" size="sm" @click="run(() => library(node.id).Cancel(d.id))">{{ d.problem ? "Dismiss" : "Cancel" }}</Button>
    </div>
    <p v-if="!rows.length && !transfers.length" class="py-3 text-muted-foreground">
      {{ recipeID ? "No installations yet." : "No recipes installed." }}
    </p>
    <div v-else-if="rows.length" class="overflow-x-auto rounded-lg border">
      <table class="w-full text-left">
        <thead class="bg-muted text-small text-muted-foreground">
          <tr><th class="px-3 py-2 font-medium">{{ recipeID ? "Node" : "Recipe" }}</th>
            <th class="px-3 py-2 font-medium">API name</th><th class="px-3 py-2 font-medium">Runtime</th>
            <th class="px-3 py-2 text-right font-medium">Controls</th></tr>
        </thead>
        <tbody>
          <tr v-for="{node,m,recipe} in rows" :key="node.id+m.key" class="border-t">
            <td class="px-3 py-3">
              <button class="flex items-center gap-2 text-left font-medium hover:underline" @click="emit('select', recipeID ? node.id : m.recipeID)">
                <component :is="recipeID ? Server : BookOpen" class="size-4 shrink-0 text-muted-foreground" />
                <span class="break-words">{{ recipeID ? node.name : recipe?.settings.name ?? m.name }}</span>
              </button>
              <p class="break-words text-small text-muted-foreground">{{ recipeID ? (m.hardware || "Devices") + " · " + m.devices : m.engine + " · " + m.id }}</p>
              <Button v-if="recipe && recipe.version !== m.version" size="sm" variant="outline" class="mt-1"
                :disabled="disabled || !!node.problem || m.enabled || m.status !== 'Unloaded'"
                @click="emit('update',node.id,m.recipeID)">Update available</Button>
            </td>
            <td class="px-3 py-3">
              <button class="break-all text-left font-medium hover:underline" @click="open(node,m)">{{ m.alias || m.id }}</button>
              <p class="text-small" :class="m.enabled ? 'text-success' : 'text-muted-foreground'">{{ m.enabled ? "Published" : "Private" }}</p>
            </td>
            <td class="px-3 py-3">
              <span :class="m.status === 'Running' && 'text-success'">{{ node.problem ? "Offline" : m.status }}</span>
              <p v-if="m.status === 'Running'" class="text-small text-muted-foreground">{{ m.requests }} active · {{ m.tokens < 0 ? "—" : m.tokens.toFixed(1) }} tokens/s</p>
              <p v-if="m.problem" class="break-words text-small text-destructive">{{ m.problem }}</p>
            </td>
            <td class="px-3 py-3">
              <div class="flex items-center justify-end gap-1">
                <Button size="sm" variant="outline" :disabled="disabled || busy || !!node.problem || !['Running','Unloaded'].includes(m.status)"
                  @click="run(() => library(node.id).Run(m.key, m.status === 'Running' ? 'Unload' : 'Start'))">
                  <Square v-if="m.status === 'Running'" /><Play v-else />{{ m.status === "Running" ? "Unload" : "Start" }}
                </Button>
                <IconButton label="Installation settings" @click="open(node,m)"><Ellipsis /></IconButton>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <p v-if="error && !detail" role="alert" class="break-words text-destructive">{{ error }}</p>
  </div>
  <Dialog :open="!!detail" @update:open="open => !open && (detail = undefined)">
    <DialogContent v-if="detail" :aria-describedby="undefined" class="max-h-[90vh] overflow-y-auto">
      <DialogTitle>{{ detail.m.name }} · {{ detail.node.name }}</DialogTitle>
      <p class="break-all text-small">{{ detail.m.id }} · {{ detail.m.commit }}<br>{{ detail.m.image }}</p>
      <p>{{ detail.m.engine }} · Devices {{ detail.m.devices }} · Version {{ detail.m.version }}</p>
      <p v-if="detail.m.status === 'Running'" class="text-small">{{ detail.m.requests }} active · KV cache {{ percent(detail.m.kv * 100) }} · Last request {{ detail.m.latency || "—" }} ms</p>
      <p v-if="detail.m.client" class="break-words text-small">{{ detail.m.client }}</p>
      <p class="text-small">{{ detail.m.tested && detail.m.imageLocal ? "Launch tested" : "Check weights, image and launch" }}</p>
      <label class="grid gap-1">API name<Input v-model="alias" :disabled="detail.m.enabled || busy" /></label>
      <p class="text-small text-muted-foreground">Published recipes load on the first request. Withdraw to change the API name.</p>
      <Button :disabled="disabled || busy || !alias.trim() || !!detail.node.problem"
        @click="publish(detail.node,detail.m,alias)">{{ detail.m.enabled ? "Withdraw" : "Publish" }}</Button>
      <p v-if="error" role="alert" class="break-words text-destructive">{{ error }}</p>
      <DialogFooter>
        <Button variant="ghost" :disabled="busy || detail.m.enabled || detail.m.status !== 'Unloaded' || !detail.m.generated"
          @click="run(() => library(detail!.node.id).Run(detail!.m.key,'Clear generated files'))">Clear generated files</Button>
        <Button variant="outline" :disabled="busy || detail.m.enabled || detail.m.status !== 'Unloaded'" @click="confirm = true">Uninstall</Button>
      </DialogFooter>
      <div v-if="confirm" class="grid gap-2">
        <p>Remove this installation and its generated files? The recipe and cached weights stay available.</p>
        <Button variant="destructive" :disabled="busy" @click="run(() => library(detail!.node.id).Delete(detail!.m.key))">Confirm uninstall</Button>
      </div>
    </DialogContent>
  </Dialog>
</template>
