<script setup lang="ts">
// Home: what the bots are doing and what needs you. The platforms' feeds
// and the providers on the left, the tasks in the middle, and the details
// of the one you pick on the right.
import { computed, ref } from "vue";
import { Cpu, GitPullRequest, ListChecks, MessagesSquare, SquareKanban } from "lucide-vue-next";
import SidePanel from "@ui/components/SidePanel.vue";
import type { State, Task } from "@/types";
import TaskRow from "@/components/TaskRow.vue";
import DetailPanel from "@/components/DetailPanel.vue";
import { KIND_ACTOR, rank } from "@/actors";

const props = defineProps<{ state: State }>();

const platforms = [
  { id: "messaging", name: "Messaging", icon: MessagesSquare },
  { id: "issues", name: "Issues", icon: SquareKanban },
  { id: "git", name: "Git", icon: GitPullRequest },
];
const feed = (id: string) => (props.state.feeds?.[id] ?? []).slice(-4).reverse();

const bands = [
  { id: "running", name: "Running" },
  { id: "queued", name: "Queued" },
  { id: "waiting", name: "Waiting" },
  { id: "done", name: "Done" },
];
const tasks = computed(() => props.state.tasks ?? []);
const inBand = (b: string) => {
  const list = tasks.value.filter((t: Task) => t.band === b);
  return b === "done" ? list.sort((x: Task, y: Task) => y.seq - x.seq) : list.sort((x: Task, y: Task) => rank(x) - rank(y) || x.seq - y.seq);
};
// Done shows its newest few, and counts the rest: it only grows. The one
// you picked stays shown.
const doneShown = 5;
const shown = (b: string) => {
  const list = inBand(b);
  if (b !== "done" || list.length <= doneShown) return list;
  const top = list.slice(0, doneShown);
  const pick = list.find((t: Task) => t.id === selected.value);
  return pick && !top.includes(pick) ? [...top, pick] : top;
};
const more = (b: string) => inBand(b).length - shown(b).length;

const agents = computed(() => (props.state.agents ?? []).map((a) => ({ ...a, running: a.running ?? [] })));

const selected = ref<string | null>(null);
const current = computed(() => tasks.value.find((t: Task) => t.id === selected.value) ?? null);
const tab = ref<"issue" | "pr" | "prompt" | "history" | "logs">("issue");

</script>

<template>
  <div class="home">
    <main>
      <section class="col left">
        <div class="colh">Platforms</div>
        <div v-for="p in platforms" :key="p.id" class="box">
          <div class="boxh"><component :is="p.icon" :size="15" />{{ p.name }}</div>
          <ul class="feed">
            <li v-for="(e, i) in feed(p.id)" :key="e.id" :class="['a-' + e.actor, 'age' + i]">
              <i class="dot" /><span class="tx">{{ e.text }}</span><span class="tm">{{ e.time }}</span>
            </li>
            <li v-if="!feed(p.id).length" class="empty">nothing yet</li>
          </ul>
        </div>
        <div class="colh">Providers</div>
        <div v-for="a in agents" :key="a.name" class="box">
          <div class="boxh"><Cpu :size="15" />{{ a.name }}</div>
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
            <span class="bar"><span :style="{ width: a.left + '%' }" /></span>
            {{ a.left }}% left<template v-if="a.minLeft">, starts work above {{ a.minLeft }}%</template>
          </div>
        </div>
      </section>

      <section class="col">
        <div class="colh">Tasks</div>
        <div class="tasklist">
          <div v-for="b in bands" :key="b.id" class="band">
            <div class="bandh">{{ b.name }}<span class="ct">· {{ inBand(b.id).length }}</span></div>
            <TaskRow
              v-for="t in shown(b.id)"
              :key="t.id"
              :task="t"
              :selected="t.id === selected"
              @click="selected = selected === t.id ? null : t.id"
            />
            <div v-if="more(b.id) > 0" class="bempty">and {{ more(b.id) }} more</div>
            <div v-if="!inBand(b.id).length" class="bempty">none</div>
          </div>
        </div>
      </section>

    </main>
    <!-- The details of the task you pick, on the right. -->
    <SidePanel
      v-if="current"
      side="right"
      name="harness.details"
      :initial="{ width: 420, collapsed: false }"
      element="aside"
      landmark="Details"
      label="the details"
      :icon="ListChecks"
      :minimum="320"
      shortcut="i"
    >
      <template #title>Details</template>
      <div class="detail">
        <DetailPanel v-model:tab="tab" :task="current" :projects="state.projects ?? []" @close="selected = null" />
      </div>
    </SidePanel>
  </div>
</template>

<style scoped>
.home {
  height: 100%;
  min-height: 0;
  display: flex;
}
main {
  flex: 1;
  min-width: 0;
  height: 100%;
  min-height: 0;
  display: grid;
  grid-template-columns: 290px minmax(420px, 1fr);
  gap: calc(var(--spacing) * 3);
  padding: calc(var(--spacing) * 3);
}
.detail {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding: calc(var(--spacing) * 3);
}
.col {
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: calc(var(--spacing) * 2);
}
.left {
  overflow: auto;
}
.feed {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: calc(var(--spacing) * 1);
  min-height: 22px;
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
  text-overflow: ellipsis;
}
.feed .tm {
  color: var(--muted-foreground);
  font-variant-numeric: tabular-nums;
  font-size: var(--text-caption);
}
.feed li.age2 {
  opacity: 0.75;
}
.feed li.age3 {
  opacity: 0.55;
}
.feed .empty {
  color: var(--muted-foreground);
  font-style: italic;
}
.slots {
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 1.5);
  font-size: var(--text-caption);
  color: var(--muted-foreground);
}
.slot {
  width: 12px;
  height: 12px;
  border-radius: 50%;
  border: 1.5px solid var(--border);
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
  width: 70px;
  height: 6px;
  border-radius: 3px;
  background: var(--secondary);
  overflow: hidden;
}
.usage .bar span {
  display: block;
  height: 100%;
  background: var(--ci);
}
.usage.low {
  color: var(--destructive);
}
.usage.low .bar span {
  background: var(--destructive);
}
.tasklist {
  flex: 1;
  min-height: 0;
  overflow: auto;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: calc(var(--spacing) * 1.5) calc(var(--spacing) * 3);
}
.band {
  margin: calc(var(--spacing) * 1.5) 0 calc(var(--spacing) * 3);
}
.bandh {
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 2);
  font-size: var(--text-caption);
  font-weight: 700;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--muted-foreground);
  padding: calc(var(--spacing) * 1) calc(var(--spacing) * 0.5);
  border-bottom: 1px solid var(--border);
  margin-bottom: calc(var(--spacing) * 1);
}
.bempty {
  color: var(--muted-foreground);
  font-size: var(--text-small);
  padding: calc(var(--spacing) * 1) calc(var(--spacing) * 1.5);
  font-style: italic;
}
</style>
