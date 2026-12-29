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
  <button
    type="button"
    :class="selected ? 'bg-sidebar-accent' : 'hover:bg-muted'"
    :aria-pressed="selected"
    class="flex w-full items-center gap-3 rounded-md px-2 py-1.5 text-left focus-visible:outline-2 focus-visible:outline-ring"
  >
    <component :is="icon" class="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
    <span class="min-w-0 flex-1">
      <span class="flex items-baseline gap-2">
        <span class="truncate font-medium">{{ label }}</span>
        <span v-if="task.kind === 'item'" class="shrink-0 text-caption text-muted-foreground">{{ task.origin === "you" ? "your ask" : "discovery" }}</span>
      </span>
      <span class="flex items-center gap-1.5 text-small" :class="task.failed ? 'text-destructive' : task.needsYou ? 'text-foreground' : 'text-muted-foreground'">
        <span v-if="task.needsYou" class="size-1.5 shrink-0 rounded-full bg-warning" aria-hidden="true" />
        <span class="truncate">{{ task.now }}</span>
      </span>
    </span>
    <span v-if="task.band === 'running'" class="flex gap-1.5">
      <span class="chip">{{ ACTORS[actor] }}</span><span class="chip">{{ task.agent }}</span>
    </span>
  </button>
</template>
