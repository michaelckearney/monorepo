<script setup lang="ts">
import { computed, ref } from "vue";
import type { Update, Snapshot } from "@backend";
import { Button } from "@ui/components/button";
import { Dialog, DialogContent, DialogTitle, DialogFooter } from "@ui/components/dialog";
import Select from "@ui/components/Select.vue";
import { library } from "./node";

const props = defineProps<{ node: string; updates: Update[]; revisions: Snapshot[] }>();
const emit = defineEmits<{ close: [] }>();
const Library = library(props.node);
const selected = ref("");
const revision = computed(() => props.revisions.find(s => s.id + "@" + s.commit === selected.value));
const branches = ref<string[]>([]);
const branch = ref("");
const busy = ref(false);
const error = ref("");

async function run(action: () => Promise<void>) {
  error.value = "";
  busy.value = true;
  try { await action(); }
  catch (e) { error.value = String(e); }
  finally { busy.value = false; }
}
function choose(value: string) {
  selected.value = value;
  branch.value = "";
  branches.value = [];
  if (!revision.value) return;
  run(async () => {
    const refs = await Library.References(revision.value!.id);
    branches.value = (refs ?? []).filter(r => r.description === "Branch").map(r => r.name);
    branch.value = branches.value[0] ?? "";
    if (!branch.value) error.value = "No branches found.";
  });
}
function follow() {
  const s = revision.value!;
  run(async () => {
    await Library.Track("follow", s.id, branch.value, s.commit);
    selected.value = "";
    await Library.CheckUpdates();
  });
}
</script>

<template>
  <Dialog :open="true" @update:open="open => !open && !busy && emit('close')">
    <DialogContent class="max-h-[90vh] overflow-y-auto" :aria-describedby="undefined">
      <DialogTitle>Tracked revisions</DialogTitle>
      <p v-if="!updates.length" class="text-muted-foreground">No tracked revisions.</p>
      <div v-for="u in updates" :key="u.id + '/' + u.branch" class="grid gap-2 border-b pb-3">
        <p class="break-all">{{ u.id }} · {{ u.branch }} · {{ u.current.slice(0, 12) }}</p>
        <div class="flex flex-wrap gap-2">
          <Button size="sm" variant="outline" :disabled="busy" @click="run(() => Library.Track('unfollow', u.id, u.branch, u.current))">Stop tracking</Button>
          <Button v-if="u.latest && u.dismissed === u.latest" size="sm" variant="outline" :disabled="busy"
            @click="run(() => Library.Track('dismiss', u.id, u.branch, u.latest))">Show dismissed update</Button>
        </div>
      </div>
      <label class="grid gap-1">Downloaded revision
        <Select :model-value="selected" :disabled="busy" @update:model-value="value => choose(String(value))">
          <option value="">Choose a revision</option>
          <option v-for="s in revisions.filter(s => s.complete)" :key="s.id + s.commit" :value="s.id + '@' + s.commit">{{ s.id }} · {{ s.commit.slice(0, 12) }}</option>
        </Select>
      </label>
      <template v-if="revision && branches.length">
        <label class="grid gap-1">Branch
          <Select v-model="branch" :disabled="busy"><option v-for="b in branches" :key="b">{{ b }}</option></Select>
        </label>
        <Button :disabled="busy || !branch" @click="follow">Track branch</Button>
      </template>
      <p v-if="error" role="alert" class="break-words text-destructive">{{ error }}</p>
      <DialogFooter><Button variant="outline" :disabled="busy" @click="emit('close')">Done</Button></DialogFooter>
    </DialogContent>
  </Dialog>
</template>
