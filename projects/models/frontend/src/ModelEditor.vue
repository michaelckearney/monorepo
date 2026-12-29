<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { Control, type Config, type SavedRecipe } from "@backend";
import Select from "@ui/components/Select.vue";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";
import { Textarea } from "@ui/components/textarea";
import { Checkbox } from "@ui/components/checkbox";
import { Dialog, DialogContent, DialogTitle, DialogFooter } from "@ui/components/dialog";

const props = defineProps<{ initial: Partial<Config>; recipe?: SavedRecipe }>();
const emit = defineEmits<{ close: []; saved: [id: string] }>();
const draft = ref<Config>({
  key: "", alias: "", recipeID: "", version: 0, name: "", id: "", revision: "main",
  engine: "vLLM", image: "vllm/vllm-openai:v0.28.0", memory: 90, context: 0, quantization: "",
  policy: "", devices: "", arguments: "", environment: "", hardware: "", count: 1,
  tensor: 0, pipeline: 0, dtype: "", maxRequests: 0, maxSequences: 0,
  hostIPC: false, unconfined: false, source: "", ...props.initial,
});
const error = ref("");
const saving = ref(false);
const vllm = computed(() => draft.value.engine === "vLLM");
const numeric = () => ({
  ...draft.value, memory: Number(draft.value.memory), context: Number(draft.value.context),
  count: Number(draft.value.count), tensor: Number(draft.value.tensor), pipeline: Number(draft.value.pipeline),
  maxRequests: Number(draft.value.maxRequests), maxSequences: Number(draft.value.maxSequences),
});
watch(() => draft.value.engine, () => {
  draft.value.image = vllm.value ? "vllm/vllm-openai:v0.28.0" : "lmsysorg/sglang:v1.0.1";
  draft.value.maxRequests = draft.value.maxSequences = 0;
  draft.value.source = "";
});
async function save(commit: boolean) {
  saving.value = true;
  error.value = "";
  try {
    const settings = await Control.ParseOptions(numeric());
    if (!commit) {
      draft.value = settings;
      return;
    }
    const id = await Control.SaveRecipe({ id: props.recipe?.id ?? "", version: props.recipe?.version ?? 0, settings });
    emit("saved", id);
  } catch (e) { error.value = String(e); }
  finally { saving.value = false; }
}
</script>

<template>
  <Dialog :open="true" @update:open="open => !open && !saving && emit('close')">
    <DialogContent :aria-describedby="undefined" class="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
      <DialogTitle>{{ recipe?.id ? "Edit recipe" : "New recipe" }}</DialogTitle>
      <form class="grid gap-4" @submit.prevent="save(true)">
        <fieldset :disabled="saving" class="grid min-w-0 gap-4">
          <div class="grid grid-cols-2 gap-3">
            <label class="grid gap-1">Name<Input v-model="draft.name" required maxlength="90" /></label>
            <label class="grid gap-1">Engine<Select v-model="draft.engine"><option>vLLM</option><option>SGLang</option></Select></label>
          </div>
          <div class="grid grid-cols-2 gap-3">
            <label class="grid gap-1">Hugging Face model ID<Input v-model="draft.id" required placeholder="Organization/model" /></label>
            <label class="grid gap-1">Revision<Input v-model="draft.revision" required placeholder="Branch, tag or commit" /></label>
          </div>
          <label class="grid gap-1">Container image<Input v-model="draft.image" required /></label>
          <p class="text-small text-muted-foreground">Saving pins the model commit and image digest. Installation downloads the files.</p>
          <div class="grid grid-cols-2 gap-3">
            <label class="grid gap-1">Hardware<Input v-model="draft.hardware" placeholder="e.g. H100" maxlength="120" /></label>
            <label class="grid gap-1">Devices on one node<Input v-model="draft.count" type="number" min="1" max="1024" required /></label>
            <label class="grid gap-1">Context length<Input v-model="draft.context" type="number" min="0" required /></label>
            <label class="grid gap-1">Memory target (%)<Input v-model="draft.memory" type="number" min="1" max="100" required /></label>
            <label class="grid gap-1">Quantization<Input v-model="draft.quantization" placeholder="Automatic" /></label>
            <label class="grid gap-1">Data type<Input v-model="draft.dtype" placeholder="Automatic" /></label>
            <label class="grid gap-1">Tensor parallelism<Input v-model="draft.tensor" type="number" min="0" /></label>
            <label class="grid gap-1">Pipeline parallelism<Input v-model="draft.pipeline" type="number" min="0" /></label>
            <label v-if="vllm" class="grid gap-1">Max sequences<Input v-model="draft.maxSequences" type="number" min="0" /></label>
            <label v-else class="grid gap-1">Max running requests<Input v-model="draft.maxRequests" type="number" min="0" /></label>
          </div>
          <p class="text-small text-muted-foreground">Zero uses the engine default.</p>
          <details :open="!!draft.arguments || !!draft.environment">
            <summary class="cursor-pointer font-medium">Advanced settings</summary>
            <div class="mt-3 grid gap-3">
              <label class="grid gap-1">Engine arguments
                <Textarea v-model="draft.arguments" rows="5" class="font-mono text-small" placeholder="One --flag or --flag=value per line" />
              </label>
              <Button type="button" variant="outline" class="justify-self-start" @click="save(false)">Apply recognized arguments</Button>
              <label class="grid gap-1">Environment
                <Textarea v-model="draft.environment" rows="3" class="font-mono text-small" placeholder="One NAME=value per line" />
              </label>
              <p class="text-small text-muted-foreground">Environment values are included in YAML exports. Keep credentials out of recipes.</p>
              <label class="flex items-center gap-2"><Checkbox v-model="draft.hostIPC" />Share host IPC</label>
              <label class="flex items-center gap-2"><Checkbox v-model="draft.unconfined" />Disable seccomp and AppArmor confinement</label>
            </div>
          </details>
          <p v-if="draft.source" class="break-all text-small text-muted-foreground">{{ draft.source }}</p>
          <p v-if="draft.arguments.includes('--trust-remote-code') || draft.unconfined" role="alert" class="text-small text-destructive">
            Review the model code and image before using these settings.
          </p>
        </fieldset>
        <p v-if="error" role="alert" class="break-words text-destructive">{{ error }}</p>
        <DialogFooter>
          <Button type="button" variant="outline" :disabled="saving" @click="emit('close')">Cancel</Button>
          <Button type="submit" :disabled="saving">{{ saving ? "Checking settings…" : "Save recipe" }}</Button>
        </DialogFooter>
      </form>
    </DialogContent>
  </Dialog>
</template>
