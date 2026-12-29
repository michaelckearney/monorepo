<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { library } from "./node";
import { type Config, type Device, type Recipe, type Snapshot } from "@backend";
import Select from "@ui/components/Select.vue";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";
import { Textarea } from "@ui/components/textarea";
import { Checkbox } from "@ui/components/checkbox";
import { Dialog, DialogContent, DialogTitle, DialogFooter } from "@ui/components/dialog";

const props = defineProps<{ node: string; revision: Snapshot; devices: Device[]; initial?: Config; copy: boolean }>();
const Library = library(props.node);
const emit = defineEmits<{ close: []; saved: [key: string] }>();
const draft = ref<Config>({
  key: "", name: "Default", engine: "vLLM", image: "", memory: 90, context: 0, quantization: "",
  policy: "On demand", devices: props.devices[0]?.id ?? "", arguments: "", environment: "",
  hostIPC: false, unconfined: false, source: "",
  ...props.initial, id: props.revision.id, revision: props.revision.commit,
});
if (props.copy) {
  draft.value.key = "";
  draft.value.name += " copy";
}
const chosen = computed(() => draft.value.devices.split(","));
const vendor = computed(() => props.devices.find(d => d.id === chosen.value[0])?.vendor);
const error = ref("");
const suggestionError = ref("");
const saving = ref(false);
const checking = ref(false);
const resolved = ref("");
async function checkImage() {
  checking.value = true;
  error.value = "";
  try {
    const tag = draft.value.image;
    const digest = await Library.CheckImage(tag);
    if (tag === draft.value.image) resolved.value = digest;
  } catch (e) { error.value = String(e); }
  finally { checking.value = false; }
}
watch(() => draft.value.image, () => { resolved.value = ""; });
const fetching = ref(false);
const suggestions = ref<Recipe[]>([]);
const selected = ref(0);
const preview = ref("");
const engine = computed(() => draft.value.engine);
const publisher = computed(() => engine.value === "vLLM" ? "vLLM Recipes" : "SGLang Cookbook");

function rocmImage() {
  if (vendor.value !== "AMD" || engine.value !== "SGLang") return "";
  const name = props.devices.find(d => d.id === chosen.value[0])?.name.toLowerCase() ?? "";
  const family = /mi3[02]/.test(name) ? "mi30x" : /mi35/.test(name) ? "mi35x" : "";
  return family ? "lmsysorg/sglang-rocm:v1.0.1-rocm724-" + family : "";
}
function defaults() {
  const images: Record<string, string> = engine.value === "vLLM"
    ? { NVIDIA: "vllm/vllm-openai:v0.28.0", AMD: "vllm/vllm-openai-rocm:latest", Intel: "vllm/vllm-openai-xpu:latest" }
    : { NVIDIA: "lmsysorg/sglang:v1.0.1" };
  Object.assign(draft.value, {
    image: images[vendor.value ?? ""] ?? rocmImage(), arguments: "", environment: "",
    source: "", context: 0, quantization: "", hostIPC: false, unconfined: false,
  });
}
if (!props.initial) defaults();
function device(id: string, checked: boolean) {
  const next = props.devices.find(d => d.id === id);
  if (!next) return;
  if (next.vendor !== vendor.value) {
    draft.value.devices = id;
    defaults();
  } else if (checked) {
    draft.value.devices = [...chosen.value, id].join(",");
  } else if (chosen.value.length > 1) {
    draft.value.devices = chosen.value.filter(item => item !== id).join(",");
  }
}

watch([engine, () => draft.value.devices], async (_, __, onCleanup) => {
  let active = true;
  onCleanup(() => { active = false; });
  fetching.value = true;
  suggestionError.value = "";
  suggestions.value = [];
  selected.value = 0;
  try {
    const data = await Library.Recommend(draft.value);
    if (active) suggestions.value = data ?? [];
  } catch (e) {
    if (active) suggestionError.value = String(e);
  } finally {
    if (active) fetching.value = false;
  }
}, { immediate: true });
watch(draft, () => { preview.value = ""; error.value = ""; }, { deep: true });
function apply() {
  const recipe = suggestions.value[selected.value];
  if (recipe) Object.assign(draft.value, recipe.settings, { name: draft.value.name, policy: draft.value.policy, key: draft.value.key });
}
function config() {
  return { ...draft.value, memory: Number(draft.value.memory), context: Number(draft.value.context) };
}
async function showPreview() {
  try { preview.value = await Library.Preview(config()); }
  catch (e) { error.value = String(e); }
}
async function save() {
  saving.value = true;
  error.value = "";
  try { emit("saved", await Library.Save(config())); }
  catch (e) { error.value = String(e); }
  finally { saving.value = false; }
}
</script>

<template>
  <Dialog :open="true" @update:open="open => !open && !saving && emit('close')">
    <DialogContent :aria-describedby="undefined" class="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
      <DialogTitle>{{ draft.key ? "Edit configuration" : "New configuration" }}</DialogTitle>
      <p class="break-all text-small text-muted-foreground">{{ revision.id }} · {{ revision.commit.slice(0, 12) }}</p>
      <form class="grid gap-4" @submit.prevent="save">
        <fieldset :disabled="saving" class="grid min-w-0 gap-4">
          <div class="grid grid-cols-2 gap-3">
            <label class="grid gap-1">Name<Input v-model="draft.name" required maxlength="90" /></label>
            <label class="grid gap-1">Engine
              <Select v-model="draft.engine" @change="defaults">
                <option>vLLM</option><option>SGLang</option>
              </Select>
            </label>
          </div>
          <fieldset class="grid gap-2">
            <legend class="mb-1">Hardware</legend>
            <div class="flex flex-wrap gap-3">
              <label v-for="d in devices" :key="d.id" class="flex items-center gap-2 text-small">
                <Checkbox :model-value="chosen.includes(d.id)" :disabled="chosen.length === 1 && chosen.includes(d.id)"
                  @update:model-value="checked => device(d.id, checked === true)" />
                {{ d.name }} {{ d.index }}
              </label>
            </div>
          </fieldset>
          <div class="grid gap-2 text-small">
            <p v-if="fetching" class="text-muted-foreground">Checking {{ publisher }}…</p>
            <p v-else-if="suggestionError" role="alert">{{ suggestionError }}</p>
            <p v-else-if="!suggestions.length" class="text-muted-foreground">No matching {{ publisher }} settings for this hardware.</p>
            <div v-else class="flex items-center gap-2">
              <Select v-model="selected" aria-label="Recommendation" class="flex-1">
                <option v-for="(s, i) in suggestions" :key="i" :value="i">{{ publisher }} · {{ s.hardware }} · {{ s.label }}</option>
              </Select>
              <Button type="button" variant="outline" @click="apply">Apply</Button>
            </div>
            <p v-if="draft.source" class="break-all text-muted-foreground">{{ draft.source }}</p>
          </div>
          <label class="grid gap-1">Container image
            <Input v-model="draft.image" placeholder="Registry image with tag or digest" required />
            <span class="text-small text-muted-foreground">{{ vendor === "AMD" && engine === "SGLang" ? "Choose a ROCm build matching your GPU and driver." : "Saving resolves the image to a digest and pulls it if needed." }}</span>
          </label>
          <div class="flex flex-wrap items-center gap-2">
            <Button type="button" size="sm" variant="outline" :disabled="checking || !draft.image || draft.image.includes('@')" @click="checkImage">{{ checking ? "Checking…" : "Check registry" }}</Button>
            <span v-if="resolved" class="break-all text-small">{{ resolved }}</span>
          </div>
          <div class="grid grid-cols-2 gap-3">
            <label class="grid gap-1">Context length<Input v-model="draft.context" type="number" min="0" required /></label>
            <label class="grid gap-1">Memory target (%)<Input v-model="draft.memory" type="number" min="1" max="100" required /></label>
            <label class="grid gap-1">Quantization<Input v-model="draft.quantization" placeholder="Automatic" /></label>
            <label class="grid gap-1">Serving policy
              <Select v-model="draft.policy">
                <option>On demand</option><option>Keep loaded</option><option>Shared</option>
              </Select>
            </label>
          </div>
          <p class="text-small text-muted-foreground">A context length of 0 uses the engine default.</p>
          <details :open="!!draft.arguments || !!draft.environment">
            <summary class="cursor-pointer font-medium">Advanced settings</summary>
            <div class="mt-3 grid gap-3">
              <label class="grid gap-1">Engine arguments
                <Textarea v-model="draft.arguments" rows="5" class="font-mono text-small" placeholder="One --flag or --flag=value per line" />
              </label>
              <label class="grid gap-1">Environment
                <Textarea v-model="draft.environment" rows="2" class="font-mono text-small" placeholder="One NAME=value per line" />
              </label>
              <label class="flex items-center gap-2"><Checkbox v-model="draft.hostIPC" />Share host IPC</label>
              <label class="flex items-center gap-2"><Checkbox v-model="draft.unconfined" />Disable seccomp and AppArmor confinement</label>
            </div>
          </details>
          <p v-if="draft.arguments.includes('--trust-remote-code') || draft.unconfined" role="alert" class="text-small text-destructive">
            Review the model code and image before using these settings.
          </p>
        </fieldset>
        <p v-if="error" role="alert" class="break-words text-destructive">{{ error }}</p>
        <pre v-if="preview" class="max-h-48 overflow-auto whitespace-pre-wrap break-all rounded-md bg-muted p-3 text-small">{{ preview }}</pre>
        <DialogFooter>
          <Button type="button" variant="ghost" :disabled="saving" @click="showPreview">Preview launch</Button>
          <Button type="button" variant="outline" :disabled="saving" @click="emit('close')">Cancel</Button>
          <Button type="submit" :disabled="saving">{{ saving ? "Resolving image…" : "Save configuration" }}</Button>
        </DialogFooter>
      </form>
    </DialogContent>
  </Dialog>
</template>
