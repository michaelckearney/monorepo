<script setup lang="ts">
import { computed, nextTick, ref } from "vue";
import { ListChecks, X } from "lucide-vue-next";
import IconButton from "@ui/components/IconButton.vue";
import PageHeader from "@ui/components/PageHeader.vue";
import SidePanel from "@ui/components/SidePanel.vue";
import type { State, Task } from "@/types";
import TaskRow from "@/components/TaskRow.vue";
import DetailPanel from "@/components/DetailPanel.vue";
import { rank } from "@/actors";

const props = defineProps<{ state: State }>();

const bands = [
  { id: "running", name: "Running" },
  { id: "queued", name: "Queued" },
  { id: "waiting", name: "Waiting" },
  { id: "done", name: "Done" },
];
const tasks = computed(() => props.state.tasks ?? []);
const selected = ref<string | null>(null);
const current = computed(() => tasks.value.find(t => t.id === selected.value) ?? null);
const tab = ref<"issue" | "pr" | "prompt" | "history" | "logs">("issue");

// Done only grows. Show its newest five, plus the selected task if older.
const groups = computed(() => bands.map(band => {
  const rows = tasks.value.filter(t => t.band === band.id);
  const count = rows.length;
  if (band.id === "done") {
    rows.sort((a, b) => b.seq - a.seq);
    const older = rows.splice(5);
    const pick = older.find(t => t.id === selected.value);
    if (pick) rows.push(pick);
  } else {
    rows.sort((a, b) => rank(a) - rank(b) || a.seq - b.seq);
  }
  return { ...band, rows, count, more: count - rows.length };
}));

const emptyGroups = computed(() => groups.value.filter(group => !group.count));
const details = ref<InstanceType<typeof SidePanel>>();
async function select(task: Task) {
  selected.value = selected.value === task.id ? null : task.id;
  await nextTick();
  details.value?.reveal();
}
</script>

<template>
  <div class="flex min-h-0 flex-1">
    <main class="flex min-w-0 flex-1 flex-col">
      <PageHeader title="Tasks" :note="state.repo" />
      <div class="flex-1 overflow-y-auto px-page py-4">
        <div v-if="emptyGroups.length" class="flex flex-wrap gap-x-5 gap-y-1 px-2 text-small text-muted-foreground">
          <span v-for="group in emptyGroups" :key="group.id">{{ group.name }} · 0</span>
        </div>
        <template v-for="group in groups" :key="group.id">
          <section v-if="group.count" class="mt-4 first:mt-0">
            <h2 class="mb-1 px-2 text-small font-medium text-muted-foreground">{{ group.name }} · {{ group.count }}</h2>
            <TaskRow
              v-for="task in group.rows"
              :key="task.id"
              :task="task"
              :selected="task.id === selected"
              @click="select(task)"
            />
            <p v-if="group.more" class="px-2 py-1 text-small text-muted-foreground">and {{ group.more }} more</p>
          </section>
        </template>
      </div>
    </main>
    <SidePanel
      v-if="current"
      ref="details"
      side="right"
      name="harness.details"
      other="harness.sidebar"
      :initial="{ width: 420, collapsed: false }"
      element="aside"
      landmark="Details"
      label="the details"
      :icon="ListChecks"
      :minimum="320"
      shortcut="i"
    >
      <template #title>{{ current.kind === "item" ? `#${current.num}` : "Details" }}</template>
      <template #actions>
        <IconButton label="Close" @click="selected = null"><X /></IconButton>
      </template>
      <DetailPanel v-model:tab="tab" :task="current" :projects="state.projects ?? []" />
    </SidePanel>
  </div>
</template>
