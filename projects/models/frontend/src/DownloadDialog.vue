<script setup lang="ts">
import { ref } from "vue";
import { library } from "./node";
import { type Reference } from "@backend";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";
import { Dialog, DialogContent, DialogTitle, DialogFooter } from "@ui/components/dialog";

const props = defineProps<{ node: string; initial: string }>();
const Library = library(props.node);
const emit = defineEmits<{ close: []; started: [id: string] }>();
const id = ref(props.initial);
const revision = ref("main");
const matches = ref<string[]>([]);
const refs = ref<Reference[]>([]);
const error = ref("");
const busy = ref(false);

async function execute(work: () => Promise<void>) {
  error.value = "";
  busy.value = true;
  try { await work(); }
  catch (e) { error.value = String(e); }
  finally { busy.value = false; }
}

function search() {
  execute(async () => {
    matches.value = (await Library.Search(id.value.trim()) ?? []).map(item => item.id);
    if (!matches.value.length) error.value = "No models found.";
  });
}
function references() {
  execute(async () => {
    refs.value = await Library.References(id.value.trim()) ?? [];
    if (!refs.value.length) error.value = "Enter a revision directly.";
  });
}
function choose(value: string) {
  id.value = value;
  matches.value = [];
  references();
}
function download() {
  execute(async () => {
    await Library.Download(id.value.trim(), revision.value.trim());
    emit("started", id.value.trim());
    emit("close");
  });
}
if (props.initial) references();
</script>

<template>
  <Dialog :open="true" @update:open="open => !open && emit('close')">
    <DialogContent :aria-describedby="undefined" class="max-h-[90vh] overflow-y-auto sm:max-w-xl">
      <DialogTitle>Download model</DialogTitle>
      <form class="grid gap-4" @submit.prevent="download">
        <div class="grid gap-1">
          <label for="model-id">Hugging Face model ID</label>
          <div class="flex gap-2">
            <Input id="model-id" v-model="id" placeholder="Organization/model" required :disabled="busy"
              @input="refs = []; matches = []" @keydown.enter.prevent="search" />
            <Button type="button" variant="outline" :disabled="busy || !id.trim()" @click="search">Search</Button>
          </div>
          <div v-if="matches.length" class="grid max-h-48 overflow-auto rounded-md border">
            <button v-for="match in matches" :key="match" type="button" class="px-3 py-2 text-left break-all hover:bg-accent" @click="choose(match)">{{ match }}</button>
          </div>
        </div>
        <div class="grid gap-1">
          <label for="revision">Revision</label>
          <div class="flex gap-2">
            <Input id="revision" v-model="revision" required placeholder="Branch, tag or commit" />
            <Button type="button" variant="outline" :disabled="busy || !id.trim()" @click="references">Browse revisions</Button>
          </div>
          <p class="text-small text-muted-foreground">Branches follow updates. Select a commit to keep a fixed revision.</p>
          <div v-if="refs.length" class="grid max-h-48 overflow-auto rounded-md border">
            <button v-for="(r, i) in refs" :key="i" type="button" class="flex items-center gap-3 px-3 py-2 text-left hover:bg-accent"
              :class="revision === r.name && 'bg-accent'" @click="revision = r.name">
              <span class="font-mono">{{ r.name === r.commit ? r.commit.slice(0, 8) : r.name }}</span>
              <span class="min-w-0 flex-1 truncate text-small text-muted-foreground">{{ r.description }}</span>
            </button>
          </div>
        </div>
        <p v-if="error" role="alert" class="break-words text-destructive">{{ error }}</p>
        <DialogFooter>
          <Button type="button" variant="outline" @click="emit('close')">Cancel</Button>
          <Button type="submit" :disabled="busy || !id.trim() || !revision.trim()">Download</Button>
        </DialogFooter>
      </form>
    </DialogContent>
  </Dialog>
</template>
