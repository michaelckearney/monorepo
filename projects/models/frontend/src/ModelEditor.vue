<script setup lang="ts">
import { ref } from "vue";
import { Library, type Config, type Model } from "@backend";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter } from "@ui/components/dialog";

const props = defineProps<{ model?: Model; ids: string[] }>();
const emit = defineEmits<{ close: []; saved: [id: string] }>();
const standard: Config = {
  id: "", revision: "main", image: "vllm/vllm-openai:v0.28.0", context: 8192,
  quantization: "", memory: 50, policy: "On demand", profile: "",
};
const profiles: Config[] = [
  standard,
  { ...standard, profile: "Spark 35B", id: "nvidia/Qwen3.6-35B-A3B-NVFP4", context: 262144 },
  {
    ...standard, profile: "Spark Flash", id: "nvidia/Qwen3.8-Flash-Next-FP4-Local",
    image: "eugr/spark-vllm-b12x@sha256:03a956544e9f9b4b7ba91690469fbe7848bdbef29a7d2e0f5788368467bb3595",
    revision: "b9ce18a6887e18c089fdea8509a33e63429a3300", context: 262144,
    memory: 75, quantization: "modelopt_mixed",
  },
];
const draft = ref<Config>({ ...props.model ?? standard });
const matches = ref<string[]>([]);
const busy = ref(false);
const error = ref("");
function profile(value: string) {
  const preset = profiles.find(p => p.profile === value);
  if (!preset) return;
  draft.value = { ...preset, id: preset.id || draft.value.id };
  matches.value = [];
}
async function search() {
  busy.value = true;
  error.value = "";
  try {
    matches.value = (await Library.Search(draft.value.id.trim()) ?? []).map(m => m.id);
    if (!matches.value.length) error.value = "No models found.";
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
function choose(id: string) {
  const preset = profiles.find(p => p.id === id);
  if (preset) profile(preset.profile);
  else draft.value.id = id;
  matches.value = [];
}
async function save() {
  busy.value = true;
  error.value = "";
  try {
    const id = draft.value.id.trim();
    if (!props.model && props.ids.includes(id)) throw new Error("This model is already in the library.");
    await Library.Save({ ...draft.value, id });
    emit("saved", id);
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <Dialog :open="true" @update:open="open => !open && emit('close')">
    <DialogContent :aria-describedby="undefined" class="max-h-[90vh] overflow-y-auto sm:max-w-xl">
      <DialogHeader><DialogTitle>{{ model ? "Configure model" : "Add model" }}</DialogTitle></DialogHeader>
      <form class="grid gap-4" @submit.prevent="save">
        <label v-if="!model" class="grid gap-1">Profile
          <select :value="draft.profile" class="h-control rounded-md border bg-background px-3"
            @change="profile(($event.target as HTMLSelectElement).value)">
            <option v-for="p in profiles" :key="p.profile" :value="p.profile">{{ p.profile || "Standard vLLM" }}</option>
          </select>
        </label>
        <div class="grid gap-1">
          <label for="model-id">Hugging Face model ID</label>
          <div class="flex gap-2">
            <Input id="model-id" v-model="draft.id" placeholder="Qwen/Qwen3-0.6B" required
              :disabled="!!model || !!draft.profile" @input="matches = []" />
            <Button v-if="!model && !draft.profile" type="button" variant="outline" :disabled="busy || !draft.id.trim()" @click="search">Search</Button>
          </div>
          <div v-if="matches.length" class="grid max-h-40 overflow-auto rounded-md border">
            <button v-for="id in matches" :key="id" type="button" class="px-3 py-2 text-left hover:bg-accent" @click="choose(id)">{{ id }}</button>
          </div>
        </div>
        <div class="grid grid-cols-2 gap-3">
          <label class="grid gap-1">Revision<Input v-model="draft.revision" :disabled="!!model?.commit" required /></label>
          <label class="grid gap-1">Quantization<Input v-model="draft.quantization" placeholder="Automatic" /></label>
          <label class="col-span-2 grid gap-1">vLLM image<Input v-model="draft.image" required /></label>
          <label class="grid gap-1">Context length<Input v-model.number="draft.context" type="number" min="1" required /></label>
          <label class="grid gap-1">GPU memory (%)<Input v-model.number="draft.memory" type="number" min="1" max="100" required /></label>
          <label class="col-span-2 grid gap-1">Serving policy
            <select v-model="draft.policy" class="h-control rounded-md border bg-background px-3">
              <option>On demand</option><option>Keep loaded</option><option>Shared</option>
            </select>
          </label>
        </div>
        <p v-if="draft.profile" class="text-small text-warning">{{ draft.profile === "Spark Flash" ? "This profile disables seccomp and AppArmor for the container." : "This profile runs code from the model repository." }}</p>
        <p v-if="error" role="alert" class="text-destructive">{{ error }}</p>
        <DialogFooter>
          <Button type="button" variant="outline" @click="emit('close')">Cancel</Button>
          <Button type="submit" :disabled="busy">{{ model ? "Save" : "Add to library" }}</Button>
        </DialogFooter>
      </form>
    </DialogContent>
  </Dialog>
</template>
