<script setup lang="ts">
import { computed, ref } from "vue";
import { Control, type Recipe, type SavedRecipe, type Template, type Config, type Snapshot } from "@backend";
import { Search, Pencil, Upload } from "lucide-vue-next";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";
import SearchInput from "@ui/components/SearchInput.vue";
import Select from "@ui/components/Select.vue";
import { Dialog, DialogContent, DialogTitle, DialogFooter } from "@ui/components/dialog";
import ModelEditor from "./ModelEditor.vue";

const props = defineProps<{ initial?: SavedRecipe; cached?: Snapshot }>();
const emit = defineEmits<{ close: []; saved: [id: string] }>();
const stage = ref(props.initial || props.cached ? "editor" : "choose");
const draft = ref<Partial<Config>>(props.initial?.settings ?? (props.cached ? { id:props.cached.id, revision:props.cached.commit, name:props.cached.id } : {}));
const query = ref("");
const templates = ref<Template[]>([]);
const variants = ref<Recipe[]>([]);
const hardware = ref("");
const busy = ref(false);
const error = ref("");
const matches = computed(() => templates.value.filter(t =>
  (t.id + " " + t.engine).toLowerCase().includes(query.value.trim().toLowerCase())));
const choices = computed(() => variants.value.filter(v => v.hardware === hardware.value));
const source = (engine: string) => engine === "vLLM" ? "vLLM Recipes" : "SGLang Cookbook";
async function run(work: () => Promise<void>) {
  busy.value = true;
  error.value = "";
  try { await work(); }
  catch (e) { error.value = String(e); }
  finally { busy.value = false; }
}
function browse() {
  stage.value = "browse";
  if (!templates.value.length) void run(async () => {
    const list = await Control.Templates();
    templates.value = list.items ?? [];
    error.value = list.problem;
  });
}
function choose(t: Template) {
  void run(async () => {
    variants.value = await Control.Variants(t) ?? [];
    if (!variants.value.length) {
      error.value = "No supported single-node settings for this template.";
      return;
    }
    hardware.value = variants.value[0].hardware;
    stage.value = "hardware";
  });
}
function edit(config: Partial<Config>) {
  draft.value = config;
  stage.value = "editor";
}
function upload(event: Event) {
  const file = (event.target as HTMLInputElement).files?.[0];
  if (!file) return;
  void run(async () => {
    if (file.size > 256 * 1024) throw new Error("Recipe file is too large.");
    edit(await Control.ImportRecipe(await file.text()));
  });
}
</script>

<template>
  <ModelEditor v-if="stage === 'editor'" :initial="draft" :recipe="initial" @close="emit('close')" @saved="emit('saved', $event)" />
  <Dialog v-else :open="true" @update:open="open => !open && emit('close')">
    <DialogContent :aria-describedby="undefined" class="sm:max-w-xl">
      <DialogTitle>{{ stage === "choose" ? "New recipe" : stage === "browse" ? "Browse templates" : variants[0].settings.id }}</DialogTitle>
      <template v-if="stage === 'choose'">
        <Button variant="outline" class="justify-start" @click="browse"><Search />Browse templates</Button>
        <Button variant="outline" class="justify-start" @click="edit({})"><Pencil />Start from scratch</Button>
        <Button variant="outline" class="justify-start" @click="stage = 'import'"><Upload />Import YAML</Button>
      </template>
      <template v-else-if="stage === 'import'">
        <label class="grid gap-2">Recipe file<Input type="file" accept=".yaml,.yml" @change="upload" /></label>
      </template>
      <template v-else-if="stage === 'browse'">
        <SearchInput v-model="query" label="Search vLLM Recipes and SGLang Cookbook" />
        <div class="max-h-96 overflow-auto">
          <button v-for="t in matches" :key="t.id + t.engine" class="flex w-full items-center justify-between gap-3 border-b p-3 text-left hover:bg-accent"
            :disabled="busy" @click="choose(t)">
            <span class="break-all font-medium">{{ t.id }}</span>
            <span class="shrink-0 text-small text-muted-foreground">{{ source(t.engine) }}</span>
          </button>
          <p v-if="!busy && !matches.length">No templates found.</p>
        </div>
      </template>
      <template v-else>
        <p class="text-small text-muted-foreground">{{ source(variants[0].settings.engine) }} · Single node</p>
        <label class="grid gap-1">Hardware<Select v-model="hardware">
          <option v-for="h in new Set(variants.map(v => v.hardware))" :key="h">{{ h }}</option>
        </Select></label>
        <div class="max-h-96 overflow-auto">
          <button v-for="(v, i) in choices" :key="i" class="w-full border-b p-3 text-left hover:bg-accent" @click="edit(v.settings)">
            <span class="font-medium">{{ v.settings.count }} × {{ v.hardware }} · {{ v.settings.quantization || "Default precision" }}</span>
            <span class="block break-words text-small text-muted-foreground">{{ v.label || "Default settings" }}</span>
          </button>
        </div>
      </template>
      <p v-if="busy" role="status">Loading…</p>
      <p v-if="error" role="alert" class="break-words text-destructive">{{ error }}</p>
      <DialogFooter v-if="stage !== 'choose'">
        <Button variant="ghost" :disabled="busy" @click="error = ''; stage = stage === 'hardware' ? 'browse' : 'choose'">Back</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
