<script setup lang="ts">
import { Download, Play, Radio, Server, Plus } from "lucide-vue-next";
import type { NodeSummary } from "@backend";
import SidePanel from "@ui/components/SidePanel.vue";
import NavRow from "@ui/components/NavRow.vue";
import Tip from "@ui/components/Tip.vue";
import IconButton from "@ui/components/IconButton.vue";
import { percent } from "./format";

defineProps<{ nodes: NodeSummary[]; current: string }>();
const emit = defineEmits<{ select: [id: string]; add: [] }>();
function summary(n: NodeSummary) {
  return n.problem || [n.running + " running", n.downloads + " downloading", n.enabled + " served via API"].join(" · ");
}
</script>

<template>
  <SidePanel side="left" name="nodes" other="model" :initial="{width: 224, collapsed: false}"
    element="nav" landmark="Nodes" label="nodes" :icon="Server" :minimum="180" shortcut="b"
    :alert="nodes.some(n => n.problem) ? 'A node needs attention' : undefined">
    <template #title>Nodes</template>
    <template #actions><IconButton label="Add node" @click="emit('add')"><Plus /></IconButton></template>
    <template #collapsed>
      <Tip v-for="n in nodes" :key="n.id" :label="n.name" side="right">
        <NavRow :selected="n.id === current" :aria-label="n.name" :aria-description="summary(n)" @click="emit('select', n.id)">
          <Server class="size-4" />
        </NavRow>
        <template #content>{{ n.name }} · {{ summary(n) }}</template>
      </Tip>
    </template>
    <div class="grid content-start gap-1 overflow-y-auto p-2">
      <Tip v-for="n in nodes" :key="n.id" :label="n.name" side="right">
        <NavRow :selected="n.id === current" :aria-description="summary(n)" @click="emit('select', n.id)">
          <Server class="size-4 shrink-0 text-muted-foreground" />
          <span class="grid min-w-0 flex-1 gap-1">
            <span class="truncate">{{ n.name }}</span>
            <span class="flex items-center gap-3 text-small text-muted-foreground">
              <span v-if="n.problem" class="text-warning">Unavailable</span>
              <template v-else>
                <span v-if="n.running" class="flex items-center gap-1"><Play class="size-3.5" />{{ n.running }}</span>
                <span v-if="n.downloads" class="flex items-center gap-1"><Download class="size-3.5" />{{ n.downloads }}</span>
                <span v-if="n.enabled" class="flex items-center gap-1"><Radio class="size-3.5" />{{ n.enabled }}</span>
                <span v-if="!n.running && !n.downloads && !n.enabled">Idle</span>
              </template>
            </span>
          </span>
        </NavRow>
        <template #content>
          <div class="grid gap-1">
            <strong>{{ n.name }}</strong>
            <span>{{ summary(n) }}</span>
            <template v-if="!n.problem">
              <span>{{ n.devices?.filter(d => d.vendor !== "CPU").map(d => d.name).join(", ") || "CPU" }}</span>
              <span>CPU {{ percent(n.usage.cpu) }} · GPU {{ percent(n.usage.gpu) }} · RAM {{ percent(n.usage.memoryTotal ? 100*n.usage.memory/n.usage.memoryTotal : -1) }}</span>
              <span>{{ n.models?.length ?? 0 }} models · {{ n.version }}</span>
            </template>
          </div>
        </template>
      </Tip>
    </div>
  </SidePanel>
</template>
