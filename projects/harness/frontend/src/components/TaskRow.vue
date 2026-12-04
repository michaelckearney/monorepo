<script setup lang="ts">
import { computed } from "vue";
import { GitPullRequest, MessageSquare, Radar, Telescope } from "lucide-vue-next";
import type { Task } from "@/types";
import { ACTORS, KIND_ACTOR } from "@/actors";

const props = defineProps<{ task: Task; selected: boolean }>();
const icons = { chat: MessageSquare, coord: Radar, disc: Telescope, item: GitPullRequest } as const;
const icon = computed(() => icons[props.task.kind as keyof typeof icons] ?? GitPullRequest);
const actor = computed(() => KIND_ACTOR[props.task.kind] ?? "cp");
const label = computed(() => (props.task.kind === "item" ? `#${props.task.num} ${props.task.title}` : props.task.title));
</script>

<template>
  <div :class="['row', task.band, 'a-' + actor, { sel: selected, failed: task.failed }]">
    <span class="bar" />
    <component :is="icon" :size="16" class="kind" />
    <div>
      <div class="t1">
        {{ label }}<span v-if="task.kind === 'item'" class="org">{{ task.origin === "you" ? "your ask" : "discovery" }}</span>
      </div>
      <div class="t2">{{ task.now }}</div>
    </div>
    <span v-if="task.band === 'running'" class="pills">
      <span class="role">{{ ACTORS[actor] }}</span><span class="tool">{{ task.agent }}</span>
    </span>
    <span v-else />
  </div>
</template>

<style scoped>
.row {
  display: grid;
  grid-template-columns: 4px 20px 1fr auto;
  gap: calc(var(--spacing) * 2);
  align-items: center;
  padding: calc(var(--spacing) * 1.5) calc(var(--spacing) * 2) calc(var(--spacing) * 1.5) 0;
  border-radius: 8px;
  cursor: pointer;
}
.row:hover,
.row.sel {
  background: var(--muted);
}
.row.sel {
  box-shadow: inset 0 0 0 1.5px var(--border);
}
.bar {
  align-self: stretch;
  border-radius: 3px;
  background: var(--a);
}
.kind {
  color: var(--a);
}
.row > div {
  min-width: 0;
}
.t1 {
  display: flex;
  gap: calc(var(--spacing) * 2);
  align-items: baseline;
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.org {
  font-weight: 500;
  font-size: var(--text-caption);
  color: var(--muted-foreground);
}
.t2 {
  color: var(--muted-foreground);
  font-size: var(--text-small);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.row.failed .t2 {
  color: var(--destructive);
}
.row.done {
  opacity: 0.6;
}
.pills {
  display: flex;
  gap: calc(var(--spacing) * 1.5);
}
.role,
.tool {
  font-size: var(--text-caption);
  font-weight: 600;
  padding: calc(var(--spacing) * 0.5) calc(var(--spacing) * 2);
  border-radius: 10px;
  white-space: nowrap;
}
.role {
  color: var(--a);
  background: color-mix(in srgb, var(--a) 15%, transparent);
}
.tool {
  background: var(--secondary);
}
</style>
