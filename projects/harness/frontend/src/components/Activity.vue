<script setup lang="ts">
import { computed } from "vue";
import { Cpu, GitPullRequest, MessagesSquare, SquareKanban } from "lucide-vue-next";
import UsageMeter from "@ui/components/UsageMeter.vue";
import type { State } from "@/types";
import { KIND_ACTOR } from "@/actors";

const props = defineProps<{ state: State }>();

const platforms = [
  { id: "messaging", name: "Messaging", icon: MessagesSquare },
  { id: "issues", name: "Issues", icon: SquareKanban },
  { id: "git", name: "Git", icon: GitPullRequest },
];
const feeds = computed(() => platforms.map(p => ({
  ...p,
  events: (props.state.feeds?.[p.id] ?? []).slice(-4).reverse(),
})));

const agents = computed(() => (props.state.agents ?? []).map((a) => ({ ...a, running: a.running ?? [] })));
</script>

<template>
  <div class="grid min-h-0 grid-cols-1 content-start gap-3 px-2 py-3">
    <h2 class="text-small font-medium text-muted-foreground">Platforms</h2>
    <div v-for="p in feeds" :key="p.id" class="min-w-0">
      <div class="mb-1 flex items-center gap-2 font-medium"><component :is="p.icon" class="size-4 shrink-0 text-muted-foreground" />{{ p.name }}</div>
      <ul class="feed">
        <li v-for="(e, i) in p.events" :key="e.id" :class="['a-' + e.actor, 'age' + i]">
          <i class="dot" /><span class="tx">{{ e.text }}</span><span class="tm">{{ e.time }}</span>
        </li>
        <li v-if="!p.events.length" class="empty">nothing yet</li>
      </ul>
    </div>
    <h2 class="text-small font-medium text-muted-foreground">Providers</h2>
    <div v-for="a in agents" :key="a.name" class="min-w-0">
      <div class="mb-1 flex items-center gap-2 font-medium"><Cpu class="size-4 shrink-0 text-muted-foreground" />{{ a.name }}</div>
      <div class="slots">
        <i
          v-for="n in a.max"
          :key="n"
          :class="['slot', a.running[n - 1] ? 'on a-' + KIND_ACTOR[a.running[n - 1].kind] : '']"
          :title="a.running[n - 1]?.label"
        />
        <span class="n">{{ a.running.length }} of {{ a.max }} running</span>
      </div>
      <div v-if="a.left >= 0" :class="['usage', { low: a.minLeft > 0 && a.left < a.minLeft }]">
        <UsageMeter class="bar" :label="a.name + ' remaining capacity'" :value="a.left" />
        {{ a.left }}% left<template v-if="a.minLeft">, starts work above {{ a.minLeft }}%</template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.feed {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: calc(var(--spacing) * 1);
}
.feed li {
  display: flex;
  gap: calc(var(--spacing) * 2);
  align-items: baseline;
  font-size: var(--text-small);
}
.feed .tx {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  overflow-wrap: anywhere;
}
.feed .tm {
  color: var(--muted-foreground);
  font-variant-numeric: tabular-nums;
  font-size: var(--text-caption);
}
.feed li.age2,
.feed li.age3 {
  color: var(--muted-foreground);
}
.feed .empty {
  color: var(--muted-foreground);
  font-style: italic;
}
.slots {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: calc(var(--spacing) * 1.5);
  font-size: var(--text-caption);
  color: var(--muted-foreground);
}
.slot {
  width: calc(var(--spacing) * 3);
  height: calc(var(--spacing) * 3);
  border-radius: 50%;
  border: 1px solid var(--border);
}
.slot.on {
  background: var(--a);
  border-color: var(--a);
}
.usage {
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 2);
  margin-top: calc(var(--spacing) * 1.5);
  font-size: var(--text-caption);
  color: var(--muted-foreground);
}
.usage .bar {
  width: calc(var(--spacing) * 16);
  flex-shrink: 0;
}
.usage.low {
  color: var(--destructive);
}
</style>
