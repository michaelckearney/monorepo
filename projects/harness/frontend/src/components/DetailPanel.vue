<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from "vue";
import { Play, Square, X } from "lucide-vue-next";
import { Harness } from "@backend";
import { feature, hasFeature } from "@desktop";
import type { Item, Project, Task } from "@/types";
import IconButton from "@ui/components/IconButton.vue";
import IssueTab from "@/components/IssueTab.vue";
import PrTab from "@/components/PrTab.vue";
import { Button } from "@ui/components/button";
import { ACTORS } from "@/actors";

const props = defineProps<{ task: Task; projects: Project[] }>();
defineEmits<{ close: [] }>();

// The tab you last picked, kept as you move between items. Anything but a
// work item has only its history.
const tab = defineModel<"issue" | "pr" | "prompt" | "history">("tab", { required: true });
const isItem = computed(() => props.task.kind === "item");
const shown = computed(() => (isItem.value ? tab.value : "history"));

// The item's issue and pull request, as the platforms have them now, read
// through the harness while the item is open.
const item = ref<Item | null>(null);
const itemError = ref("");
let itemTimer: ReturnType<typeof setInterval> | undefined;
async function loadItem(n: number) {
  try {
    const it = await Harness.Item(n);
    if (props.task.num === n) {
      item.value = it;
      itemError.value = "";
    }
  } catch (e) {
    if (props.task.num === n) itemError.value = String(e instanceof Error ? e.message : e);
  }
}
watch(
  () => (isItem.value ? props.task.num : 0),
  (n) => {
    clearInterval(itemTimer);
    item.value = null;
    itemError.value = "";
    if (!n) return;
    void loadItem(n);
    // Each load reads the issue and PR from GitHub, so not too often.
    itemTimer = setInterval(() => loadItem(n), 30_000);
  },
  { immediate: true },
);
const pr = computed(() => item.value?.pr ?? null);

// The prompt the implementer would get on the item's next turn, with
// repo.yaml from main or from a branch you name, such as the item's own.
const promptBranch = ref("main");
const promptText = ref("");
const promptError = ref("");
async function loadPrompt() {
  if (!isItem.value || shown.value !== "prompt") return;
  promptError.value = "";
  try {
    promptText.value = await Harness.Preview(props.task.num ?? 0, promptBranch.value.trim());
  } catch (e) {
    promptText.value = "";
    promptError.value = String(e instanceof Error ? e.message : e);
  }
}
watch(() => `${props.task.num}|${shown.value}`, loadPrompt, { immediate: true });
const roleName = (r: string) => ({ user: "Told", agent: "Said", tool: "Tool answered" })[r] ?? r;

// Running the item's branch on your computer: a project of the item's, or
// any project when it names none, in one of its run modes. The harness
// makes the plan, and the desktop app showing this page runs it, here, on
// the computer in front of you (runBranch, in backend/runs.go). A browser,
// or a desktop app too old to have it, can't.
interface Run {
  id: string;
  now: string;
  output: string;
  done: boolean;
  result: string;
}
const canRun = ref(false);
hasFeature("runBranch").then((ok) => (canRun.value = ok));
const runnable = computed(() => {
  const mine = props.task.projects ?? [];
  return props.projects.filter((p) => (mine.length === 0 || mine.includes(p.name)) && (p.modes ?? []).length > 0);
});
const project = ref("");
const mode = ref("");
const modes = computed(() => runnable.value.find((p) => p.name === project.value)?.modes ?? []);
// What you picked stays as the harness's state refreshes; it goes back to
// the first project and mode for another item, or when it is gone. The
// watches compare strings, so a refresh that changes nothing changes
// nothing here.
const keepPicks = () => {
  if (!runnable.value.some((p) => p.name === project.value)) project.value = runnable.value[0]?.name ?? "";
  if (!modes.value.includes(mode.value)) mode.value = modes.value[0] ?? "";
};
watch(
  () => props.task.id,
  () => {
    project.value = "";
    mode.value = "";
    keepPicks();
  },
  { immediate: true },
);
watch(() => `${runnable.value.map((p) => p.name).join()}|${project.value}|${modes.value.join()}`, keepPicks);
const run = ref<Run | null>(null);
const runError = ref("");
const starting = ref(false);
let timer: ReturnType<typeof setInterval> | undefined;
async function start() {
  runError.value = "";
  starting.value = true;
  try {
    const plan = await Harness.RunPlan(props.task.branch ?? "", project.value, mode.value);
    run.value = await feature<Run>("runBranch", { plan });
    clearInterval(timer);
    timer = setInterval(async () => {
      if (!run.value) return;
      run.value = await feature<Run>("runState", { id: run.value.id });
      if (run.value.done) clearInterval(timer);
    }, 700);
  } catch (e) {
    const msg = String(e instanceof Error ? e.message : e);
    if (msg !== "cancelled") runError.value = msg;
  } finally {
    starting.value = false;
  }
}
const stop = () => run.value && feature("stopRun", { id: run.value.id });
watch(
  () => props.task.id,
  () => {
    clearInterval(timer);
    run.value = null;
    runError.value = "";
  },
);
onUnmounted(() => {
  clearInterval(timer);
  clearInterval(itemTimer);
});

// Which history entries are open, by index: a session's record, its prompt
// and the harness commands it called.
const open = ref(new Set<number>());
const toggle = (i: number) => {
  const s = new Set(open.value);
  s.has(i) ? s.delete(i) : s.add(i);
  open.value = s;
};
</script>

<template>
  <div class="dbox">
    <div class="dh">
      <h2>{{ isItem ? `#${task.num} ${task.title}` : task.title }}</h2>
      <IconButton label="Close" @click="$emit('close')"><X :size="15" /></IconButton>
    </div>
    <div class="dmeta">
      <span v-if="isItem" class="chip">{{ task.origin === "you" ? "from your ask" : "from discovery" }}</span>
      <span class="chip">{{ task.band }}</span>
      <span v-if="task.agent" class="chip">on {{ task.agent }}</span>
    </div>
    <div :class="['dnow', { failed: task.failed }]">Now: {{ task.now }}</div>

    <div class="tabs" role="tablist">
      <template v-if="isItem">
        <button role="tab" :aria-selected="shown === 'issue'" :class="{ on: shown === 'issue' }" @click="tab = 'issue'">Issue</button>
        <button role="tab" :aria-selected="shown === 'pr'" :class="{ on: shown === 'pr' }" @click="tab = 'pr'">PR</button>
        <button role="tab" :aria-selected="shown === 'prompt'" :class="{ on: shown === 'prompt' }" @click="tab = 'prompt'">Prompt</button>
      </template>
      <button role="tab" :aria-selected="shown === 'history'" :class="['end', { on: shown === 'history' }]" @click="tab = 'history'">History</button>
    </div>

    <div :key="shown" class="tabbody">
      <template v-if="shown === 'prompt'">
        <form class="runbar" @submit.prevent="loadPrompt">
          <label class="rs" for="pbranch">repo.yaml from</label>
          <input id="pbranch" v-model="promptBranch" class="sel" :placeholder="task.branch ?? 'main'" spellcheck="false" />
          <Button size="sm" variant="outline" type="submit">Show</Button>
          <Button v-if="task.branch && promptBranch !== task.branch" size="sm" variant="ghost" type="button" @click="promptBranch = task.branch!; loadPrompt()">The item's branch</Button>
        </form>
        <div v-if="promptError" class="rerr">{{ promptError }}</div>
        <pre v-else class="rout prompt">{{ promptText || "Loading…" }}</pre>
      </template>
      <div v-else-if="shown !== 'history' && itemError" class="rerr">{{ itemError }}</div>
      <div v-else-if="shown !== 'history' && !item" class="quiet">Loading…</div>

      <IssueTab v-else-if="shown === 'issue' && item" :item="item" />

      <template v-else-if="shown === 'pr' && item">
        <div v-if="!pr" class="quiet">No pull request yet.</div>
        <template v-else>
          <PrTab :pr="pr" />
          <section v-if="task.band !== 'done' && task.branch && runnable.length" class="run">
            <h3>Run the branch on your computer</h3>
            <p v-if="!canRun" class="quiet">Open this in the Harness desktop app, at its latest version, to run the branch here.</p>
            <div v-else class="runbar">
              <select v-model="project" class="sel">
                <option v-for="p in runnable" :key="p.name" :value="p.name">{{ p.name }}</option>
              </select>
              <select v-model="mode" class="sel">
                <option v-for="m in modes" :key="m" :value="m">{{ m }}</option>
              </select>
              <Button size="sm" :disabled="starting || (!!run && !run.done)" @click="start"><Play :size="13" /> Run</Button>
              <Button v-if="run && !run.done" size="sm" variant="outline" @click="stop"><Square :size="13" /> Stop</Button>
              <span v-if="starting" class="rs">getting the branch ready…</span>
              <span v-else-if="run" class="rs">{{ run.done ? run.result : run.now || "running…" }}</span>
            </div>
            <div v-if="runError" class="rerr">{{ runError }}</div>
            <pre v-if="run" class="rout">{{ run.output }}</pre>
          </section>
        </template>
      </template>

      <ul v-else-if="shown === 'history'" class="hist">
          <li v-for="(h, i) in task.hist ?? []" :key="i">
            <div :class="['he', 'a-' + h.actor, { x: h.detail }]" @click="h.detail && toggle(i)">
              <span class="tm">{{ h.time }}</span><i class="dot" />
              <span><span class="who">{{ ACTORS[h.actor] ?? h.actor }}</span> {{ h.text }}</span>
              <span class="tg">{{ h.detail ? (open.has(i) ? "▾" : "▸") : "" }}</span>
            </div>
            <div v-if="h.detail && open.has(i)" class="hx">
              <div class="lab">Session {{ h.detail.session }} on {{ h.detail.agent }}</div>
              <div :class="['res', { bad: h.detail.result !== 'ok' && h.detail.result !== 'running' }]">
                {{ h.detail.result }} · {{ h.detail.provider }} request{{ h.detail.provider === 1 ? "" : "s" }} through the provider proxy
              </div>
              <template v-if="h.detail.prompt">
                <div class="lab">Prompt</div>
                <pre>{{ h.detail.prompt }}</pre>
              </template>
              <template v-if="h.detail.calls?.length">
                <div class="lab">Harness commands</div>
                <ul class="calls">
                  <li v-for="(c, j) in h.detail.calls" :key="j"><b>{{ c[0] }}</b> {{ c[1] }}</li>
                </ul>
              </template>
              <template v-if="h.detail.turns?.length">
                <div class="lab">Conversation · {{ h.detail.turns.length }} turns</div>
                <ol class="turns">
                  <li v-for="(u, j) in h.detail.turns" :key="j" :class="'r-' + u.role">
                    <span class="rl">{{ u.tool ? `Called ${u.tool}` : roleName(u.role) }}</span>
                    <pre>{{ u.tool ? u.input : u.role === "tool" ? u.output : u.text }}</pre>
                  </li>
                </ol>
              </template>
              <template v-if="h.detail.output">
                <div class="lab">Output</div>
                <pre>{{ h.detail.output }}</pre>
              </template>
            </div>
          </li>
      </ul>
    </div>
  </div>
</template>

<style scoped>
.dbox {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: calc(var(--spacing) * 3) calc(var(--spacing) * 4);
}
.dh {
  display: flex;
  align-items: flex-start;
  gap: calc(var(--spacing) * 2);
}
.dh h2 {
  margin: 0;
  font-size: var(--text-title);
  font-weight: 650;
  flex: 1;
}
.dmeta {
  display: flex;
  flex-wrap: wrap;
  gap: calc(var(--spacing) * 1.5);
  margin: calc(var(--spacing) * 2) 0 calc(var(--spacing) * 1);
}
.dnow {
  font-size: var(--text-small);
  color: var(--muted-foreground);
  margin: calc(var(--spacing) * 1) 0 calc(var(--spacing) * 3);
}
.dnow.failed {
  color: var(--destructive);
}
.runbar {
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 2);
  margin: calc(var(--spacing) * 1) 0 calc(var(--spacing) * 2);
}
.sel {
  font: inherit;
  font-size: var(--text-small);
  border: 1px solid var(--border);
  border-radius: 8px;
  padding: calc(var(--spacing) * 1) calc(var(--spacing) * 2);
  background: var(--card);
  color: var(--foreground);
}
.rs {
  font-size: var(--text-caption);
  color: var(--muted-foreground);
}
.rerr {
  color: var(--destructive);
  font-size: var(--text-small);
  margin-bottom: calc(var(--spacing) * 2);
}
.rout {
  margin: 0 0 calc(var(--spacing) * 3);
  white-space: pre-wrap;
  background: var(--secondary);
  border-radius: 8px;
  padding: calc(var(--spacing) * 2) calc(var(--spacing) * 3);
  font: var(--text-small) / 1.45 ui-monospace, SFMono-Regular, Menlo, monospace;
  max-height: 220px;
  overflow: auto;
}
.res {
  font-size: var(--text-small);
  color: var(--muted-foreground);
}
.res.bad {
  color: var(--destructive);
}
.hist {
  list-style: none;
  margin: 0;
  padding: 0;
  border-top: 1px solid var(--border);
}
.hist > li {
  border-bottom: 1px solid var(--border);
  padding: calc(var(--spacing) * 2) 0;
}
.he {
  display: grid;
  grid-template-columns: 40px 10px 1fr 14px;
  gap: calc(var(--spacing) * 2);
  align-items: baseline;
  font-size: var(--text-small);
}
.he.x {
  cursor: pointer;
}
.tm {
  color: var(--muted-foreground);
  font-variant-numeric: tabular-nums;
}
.who {
  font-weight: 650;
}
.tg {
  color: var(--muted-foreground);
}
.hx {
  margin: calc(var(--spacing) * 1.5) 0 calc(var(--spacing) * 0.5) 56px;
  font-size: var(--text-small);
}
.hx pre {
  margin: 0 0 calc(var(--spacing) * 1.5);
  white-space: pre-wrap;
  background: var(--secondary);
  border-radius: 8px;
  padding: calc(var(--spacing) * 2) calc(var(--spacing) * 3);
  font: var(--text-small) / 1.45 ui-monospace, SFMono-Regular, Menlo, monospace;
}
.lab {
  font-size: var(--text-caption);
  font-weight: 700;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--muted-foreground);
  margin: calc(var(--spacing) * 1.5) 0 calc(var(--spacing) * 1);
}
.prompt {
  max-height: none;
}
.turns {
  list-style: none;
  margin: 0;
  padding: 0;
}
.turns .rl {
  font-size: var(--text-caption);
  font-weight: 650;
  color: var(--muted-foreground);
}
.turns .r-agent .rl {
  color: var(--impl);
}
.turns pre {
  max-height: 240px;
  overflow: auto;
}
.calls {
  list-style: none;
  margin: 0;
  padding: 0;
}
.calls li {
  font: var(--text-small) / 1.5 ui-monospace, SFMono-Regular, Menlo, monospace;
}
.calls b {
  color: var(--impl);
}
.tabs {
  display: flex;
  gap: calc(var(--spacing) * 1);
  border-bottom: 1px solid var(--border);
}
.tabs button {
  font: inherit;
  font-size: var(--text-small);
  font-weight: 600;
  color: var(--muted-foreground);
  background: none;
  border: 0;
  border-bottom: 2px solid transparent;
  padding: calc(var(--spacing) * 1.5) calc(var(--spacing) * 2);
  margin-bottom: -1px;
  cursor: pointer;
}
.tabs button.on {
  color: var(--foreground);
  border-bottom-color: var(--foreground);
}
.tabs .end {
  margin-left: auto;
}
.tabbody {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding-top: calc(var(--spacing) * 3);
}
.run {
  margin-top: calc(var(--spacing) * 5);
}
.run h3 {
  margin: 0 0 calc(var(--spacing) * 1);
  font-size: var(--text-small);
  font-weight: 650;
}
.tabbody > .hist {
  border-top: 0;
}
.quiet {
  color: var(--muted-foreground);
  font-size: var(--text-small);
  font-style: italic;
}
</style>
