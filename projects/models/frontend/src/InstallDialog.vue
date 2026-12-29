<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { Control, type NodeSummary, type SavedRecipe } from "@backend";
import { Dialog, DialogContent, DialogTitle, DialogFooter } from "@ui/components/dialog";
import Select from "@ui/components/Select.vue";
import { Button } from "@ui/components/button";
import { Checkbox } from "@ui/components/checkbox";
import { bytes } from "./format";
import { library } from "./node";

const props = defineProps<{ nodes: NodeSummary[]; recipes: SavedRecipe[]; nodeID: string; recipeID: string }>();
const emit = defineEmits<{ close: []; installed: [node: string] }>();
const nodeID = ref(props.nodeID);
const recipeID = ref(props.recipeID);
const node = computed(() => props.nodes.find(n => n.id === nodeID.value));
const recipe = computed(() => props.recipes.find(r => r.id === recipeID.value));
const installed = computed(() => node.value?.installations?.find(m => m.recipeID === recipeID.value));
const devices = ref<string[]>([]);
const busy = ref(false);
const error = ref("");
const preview = ref("");
watch([nodeID, recipeID], () => {
  devices.value = installed.value?.devices.split(",") ?? [];
  preview.value = error.value = "";
}, { immediate: true });
const ready = computed(() => node.value && recipe.value && !node.value.problem &&
  devices.value.length === recipe.value.settings.count && installed.value?.version !== recipe.value.version);
async function apply(launch: boolean) {
  if (!ready.value || !recipe.value) return;
  error.value = "";
  busy.value = true;
  try {
    const selected = devices.value.join(",");
    if (launch) {
      await Control.Install(nodeID.value, recipeID.value, recipe.value.version, selected);
      emit("installed", nodeID.value);
    } else {
      preview.value = await library(nodeID.value).Preview({ ...recipe.value.settings, devices: selected });
    }
  } catch (e) { error.value = String(e); }
  finally { busy.value = false; }
}
</script>

<template>
  <Dialog :open="true" @update:open="open => !open && !busy && emit('close')">
    <DialogContent :aria-describedby="undefined" class="max-h-[90vh] overflow-y-auto sm:max-w-xl">
      <DialogTitle>{{ installed ? "Update installation" : "Install recipe" }}</DialogTitle>
      <label class="grid gap-1">Recipe<Select v-model="recipeID" :disabled="busy">
        <option value="">Choose a recipe</option>
        <option v-for="r in recipes" :key="r.id" :value="r.id">{{ r.settings.name }} · {{ r.settings.id }}</option>
      </Select></label>
      <label class="grid gap-1">Node<Select v-model="nodeID" :disabled="busy">
        <option value="">Choose a node</option>
        <option v-for="n in nodes" :key="n.id" :value="n.id">{{ n.name }}{{ n.problem ? " · Offline" : "" }}</option>
      </Select></label>
      <p v-if="!nodes.length">Add a node before installing.</p>
      <p v-if="!recipes.length">Create a recipe before installing.</p>
      <p v-if="recipe">Requires {{ recipe.settings.count }} × {{ recipe.settings.hardware || "device" }} · {{ recipe.settings.engine }}</p>
      <fieldset v-if="node && recipe" :disabled="busy" class="grid gap-2">
        <legend class="mb-2 font-medium">Available devices</legend>
        <label v-for="d in node.devices" :key="d.id" class="flex items-center gap-2">
          <Checkbox :model-value="devices.includes(d.id)" @update:model-value="checked => {
            devices = checked ? [...devices,d.id] : devices.filter(id => id !== d.id); preview = ''
          }" />
          {{ d.name }} {{ d.index }} · {{ bytes(d.memory) }}
        </label>
      </fieldset>
      <p v-if="installed?.version === recipe?.version && installed">Already installed on this node.</p>
      <p v-else-if="installed">Withdraw and unload this installation before updating.</p>
      <p class="text-small text-muted-foreground">Models reuses cached files and downloads missing weights and images.</p>
      <p v-if="error" role="alert" class="break-words text-destructive">{{ error }}</p>
      <pre v-if="preview" class="max-h-48 overflow-auto whitespace-pre-wrap break-all rounded-md bg-muted p-3 text-small">{{ preview }}</pre>
      <DialogFooter>
        <Button variant="ghost" :disabled="busy || !ready" @click="apply(false)">Preview launch</Button>
        <Button variant="outline" :disabled="busy" @click="emit('close')">Cancel</Button>
        <Button :disabled="busy || !ready" @click="apply(true)">{{ installed ? "Update" : "Install" }}</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
