<script setup lang="ts">
import { ref } from "vue";
import type { Image } from "@backend";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";
import { Dialog, DialogContent, DialogTitle, DialogFooter } from "@ui/components/dialog";
import { library } from "./node";
import { bytes } from "./format";

const props = defineProps<{ node: string }>();
const emit = defineEmits<{ close: [] }>();
const Library = library(props.node);
const list = ref<Image[]>([]);
const tags = ref<Record<string, string>>({});
const results = ref<Record<string, string>>({});
const removing = ref("");
const busy = ref(false);
const error = ref("");
async function run(action: () => Promise<void>) {
  error.value = "";
  busy.value = true;
  try { await action(); }
  catch (e) { error.value = String(e); }
  finally { busy.value = false; }
}
async function refresh() {
  list.value = await Library.Images();
  for (const item of list.value) tags.value[item.digest] = item.tag || item.digest.split("@")[0] + ":latest";
}
function check(item: Image) {
  run(async () => {
    const digest = await Library.CheckImage(tags.value[item.digest].trim());
    results.value[item.digest] = digest === item.digest ? "Current" : "Available · " + digest;
  });
}
run(refresh);
</script>

<template>
  <Dialog :open="true" @update:open="open => !open && !busy && emit('close')">
    <DialogContent class="max-h-[90vh] overflow-y-auto sm:max-w-2xl" :aria-describedby="undefined">
      <DialogTitle>Engine images</DialogTitle>
      <p v-if="!list.length && !busy" class="text-muted-foreground">No saved engine images.</p>
      <section v-for="item in list" :key="item.digest" class="grid gap-2 border-b pb-4">
        <p class="break-all text-small">{{ item.digest }} · {{ item.size ? bytes(item.size) : "Size unavailable" }}</p>
        <p v-for="name in item.usedBy" :key="name" class="break-words">{{ name }}</p>
        <p v-if="!item.usedBy?.length">Unused</p>
        <div class="flex flex-wrap gap-2">
          <Input v-model="tags[item.digest]" class="min-w-0 flex-1" aria-label="Image tag" :disabled="busy" @input="delete results[item.digest]" />
          <Button variant="outline" :disabled="busy" @click="check(item)">Check registry</Button>
          <Button v-if="!item.usedBy?.length" variant="ghost" class="text-destructive" :disabled="busy" @click="removing = item.digest">Remove</Button>
        </div>
        <p v-if="results[item.digest]" class="break-all text-small">{{ results[item.digest] }}</p>
        <div v-if="removing === item.digest" class="flex items-center gap-2">
          <span class="flex-1">Remove this image from Docker?</span>
          <Button variant="outline" @click="removing = ''">Cancel</Button>
          <Button variant="destructive" :disabled="busy" @click="run(async () => { await Library.RemoveImage(item.digest); removing = ''; await refresh() })">Remove image</Button>
        </div>
      </section>
      <p v-if="busy" role="status">Working…</p>
      <p v-if="error" role="alert" class="break-words text-destructive">{{ error }}</p>
      <DialogFooter><Button variant="outline" :disabled="busy" @click="emit('close')">Done</Button></DialogFooter>
    </DialogContent>
  </Dialog>
</template>
