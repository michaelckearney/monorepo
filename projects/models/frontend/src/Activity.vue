<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { Control, type Event } from "@backend";
import { useLive } from "@desktop";
import Select from "@ui/components/Select.vue";

const props = defineProps<{ node: string; model?: string }>();
const scope = ref("node");
watch(() => props.model, id => {
  if (!id && scope.value === "model") scope.value = "node";
});
const events = useLive<Event[]>(() => Control.Activity(), []);
const shown = computed(() => events.value.filter(e => scope.value === "all" ||
  e.nodeID === props.node && (scope.value === "node" || e.id === props.model)));
</script>

<template>
  <div class="max-h-96 overflow-auto pb-4">
    <Select v-model="scope" aria-label="Activity scope" class="w-full">
      <option value="all">All nodes</option>
      <option v-if="node" value="node">This node</option>
      <option v-if="model" value="model">This model</option>
    </Select>
    <p v-if="!shown.length" class="mt-4 text-muted-foreground">No activity yet.</p>
    <ol>
      <li v-for="(e, i) in shown" :key="i" class="grid gap-1 border-b py-3">
        <span class="break-words text-small text-muted-foreground">{{ e.time }} UTC · {{ e.node }} {{ e.id }}</span>
        <p class="whitespace-pre-wrap break-words">{{ e.message }}</p>
      </li>
    </ol>
  </div>
</template>
