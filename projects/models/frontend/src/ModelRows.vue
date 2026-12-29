<script setup lang="ts">
import { computed } from "vue";
import type { Model } from "@backend";
import { Button } from "@ui/components/button";
import { pending, type ModelRow } from "./overview";
import Transfer from "./Transfer.vue";
import { bytes } from "./format";

const props = defineProps<{ rows: ModelRow[]; selected: string; disabled: boolean }>();
const emit = defineEmits<{
  select: [row: ModelRow];
  run: [model: Model];
  cancel: [id: string];
  configure: [row: ModelRow];
}>();

const running = computed(() => props.rows.filter(r => r.running.length).length);
const ready = computed(() => props.rows.filter(r => r.phase === "Ready").length);
const downloading = computed(() => props.rows.filter(r => r.download && !r.download.problem).length);
</script>

<template>
  <div class="mb-3 flex flex-wrap gap-4 text-small font-medium">
    <span :class="running > 0 ? 'text-success' : 'text-muted-foreground'">{{ running }} running</span>
    <span class="text-muted-foreground">{{ ready }} ready</span>
    <span :class="!downloading && 'text-muted-foreground'">{{ downloading }} downloading</span>
  </div>
  <div v-for="row in rows" :key="row.id" class="flex items-center gap-3 border-b px-3 py-3"
    :class="selected === row.id ? 'rounded-md bg-accent' : 'hover:bg-accent'">
    <button class="grid min-w-0 flex-1 grid-cols-1 items-center gap-2 text-left focus-visible:focus-ring @md:grid-cols-[3fr_2fr]"
      :aria-label="row.id" :aria-pressed="selected === row.id" @click="emit('select', row)">
      <span class="min-w-0 break-words font-medium">{{ row.id }}
        <span class="block text-small font-normal text-muted-foreground">
          <template v-if="row.model">{{ row.model.name }} · {{ row.model.engine }}{{ row.model.enabled ? " · API enabled" : "" }}</template>
          <template v-else-if="row.download">{{ row.download.revision }}</template>
          <template v-else-if="row.revision">{{ bytes(row.revision.bytes) }} on disk</template>
        </span>
      </span>
      <span class="min-w-0 text-small">
        <span v-if="!row.download || row.running.length || row.model && pending(row.model)" class="font-medium" :class="row.running.length > 0 && 'text-success'">
          {{ row.phase }}{{ row.running.length > 1 ? " · " + row.running.length : "" }}
        </span>
        <span v-if="row.model?.status === 'Running'" class="block text-muted-foreground">{{ row.model.requests }} active</span>
        <span v-else-if="row.phase === 'Ready' && row.revision" class="block text-muted-foreground">{{ bytes(row.revision.bytes) }} on disk</span>
        <Transfer v-if="row.download" :download="row.download" />
        <span v-if="row.model?.problem" class="block text-destructive">Check configuration</span>
      </span>
    </button>
    <div class="flex w-32 justify-end">
      <Button v-if="row.download && !row.download.problem" size="sm" variant="outline" :disabled="disabled" @click="emit('cancel', row.id)">
        {{ row.download.repair ? "Cancel repair" : "Cancel download" }}
      </Button>
      <Button v-else-if="row.download || row.running.length > 1 || row.phase === 'Ready' && row.ready.length > 1"
        size="sm" variant="outline" @click="emit('select', row)">Details</Button>
      <Button v-else-if="row.model && (row.phase === 'Running' || row.phase === 'Ready')" size="sm"
        :variant="row.running.length ? 'outline' : 'default'" :disabled="disabled" @click="emit('run', row.model)">
        {{ row.running.length ? "Stop" : "Start" }}
      </Button>
      <Button v-else-if="row.phase === 'Needs configuration' && row.revision" size="sm" variant="outline" :disabled="disabled" @click="emit('configure', row)">Configure</Button>
    </div>
  </div>
</template>
