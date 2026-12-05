<script setup lang="ts">
import { computed, ref } from "vue";
import { Cpu, GitPullRequest, MessagesSquare, SquareKanban } from "lucide-vue-next";
import { Harness } from "@backend";
import type { State, Task } from "./types";
import { Button } from "@ui/components/button";
import TaskRow from "@/components/TaskRow.vue";
import DetailPanel from "@/components/DetailPanel.vue";
import Connect from "@/components/Connect.vue";
import { KIND_ACTOR, rank } from "./actors";
import { usePoll } from "./poll";

const empty: State = { repo: "", feeds: {}, agents: [], tasks: [], projects: [], started: "" };
const state = usePoll(() => Harness.State(), empty, 1000);
const fixture = usePoll(() => Harness.Fixture(), "", 60_000);
// The harness's address, which a dev build has from its fixture.
const address = usePoll(() => Harness.Address(), "", 60_000);
const connecting = ref(false);
function connected(a: string) {
  address.value.value = a;
  connecting.value = false;
  void state.reload();
}

const platforms = [
  { id: "messaging", name: "Messaging", icon: MessagesSquare },
  { id: "issues", name: "Issues", icon: SquareKanban },
  { id: "git", name: "Git", icon: GitPullRequest },
];
const feed = (id: string) => (state.value.value.feeds?.[id] ?? []).slice(-4).reverse();

const bands = [
  { id: "running", name: "Running" },
  { id: "queued", name: "Queued" },
  { id: "waiting", name: "Waiting" },
  { id: "done", name: "Done" },
];
const tasks = computed(() => state.value.value.tasks ?? []);
const inBand = (b: string) => {
  const list = tasks.value.filter((t: Task) => t.band === b);
  return b === "done" ? list.sort((x: Task, y: Task) => y.seq - x.seq) : list.sort((x: Task, y: Task) => rank(x) - rank(y) || x.seq - y.seq);
};

const agents = computed(() => (state.value.value.agents ?? []).map((a) => ({ ...a, running: a.running ?? [] })));

const selected = ref<string | null>(null);
const current = computed(() => tasks.value.find((t: Task) => t.id === selected.value) ?? null);
const tab = ref<"issue" | "pr" | "history">("issue");

// The details sidebar's width: drag its left edge; double-click puts it
// back. This computer remembers it.
const initialWidth = 420;
const minWidth = 320;
const read = () => {
  try {
    return Number(localStorage.getItem("harness.detailWidth")) || initialWidth;
  } catch {
    return initialWidth;
  }
};
const width = ref(read());
const dragging = ref(false);
const setWidth = (w: number) => {
  // The tasks column keeps at least 400px, beside the 290px platforms.
  width.value = Math.round(Math.max(minWidth, Math.min(w, window.innerWidth - 290 - 400 - 60)));
  try {
    localStorage.setItem("harness.detailWidth", String(width.value));
  } catch {
    // Not remembered, then.
  }
};
function drag(down: PointerEvent) {
  down.preventDefault();
  const handle = down.currentTarget as HTMLElement;
  handle.setPointerCapture(down.pointerId);
  const from = width.value;
  dragging.value = true;
  const move = (e: PointerEvent) => setWidth(from - (e.clientX - down.clientX));
  const up = () => {
    dragging.value = false;
    handle.removeEventListener("pointermove", move);
  };
  handle.addEventListener("pointermove", move);
  handle.addEventListener("pointerup", up, { once: true });
  handle.addEventListener("pointercancel", up, { once: true });
}
function key(e: KeyboardEvent) {
  const step = ({ ArrowLeft: 16, ArrowRight: -16 } as Record<string, number>)[e.key];
  if (step) {
    e.preventDefault();
    setWidth(width.value + step);
  }
}
</script>

<template>
  <div class="shell">
    <header class="top">
      <h1>Harness</h1>
      <span class="repo">{{ state.value.value.repo }}</span>
      <span v-if="state.error.value && address.value.value" class="err">{{ state.error.value }}</span>
      <Button v-if="!fixture.value.value && address.value.value && !connecting" variant="ghost" size="sm" class="addr" @click="connecting = true">
        {{ address.value.value }}
      </Button>
      <nav v-if="fixture.value.value" class="sites">
        <span class="lbl">Dev</span>
        <Button as="a" :href="fixture.value.value" variant="outline" size="sm">The fixture's story</Button>
      </nav>
    </header>

    <Connect
      v-if="!fixture.value.value && (connecting || (!address.value.value && !address.error.value && state.error.value))"
      :address="address.value.value"
      @connected="connected"
      @cancel="connecting = false"
    />
    <main v-else :class="{ 'with-detail': current, dragging }" :style="{ '--dw': width + 'px' }">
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
              v-for="t in inBand(b.id)"
              :key="t.id"
              :task="t"
              :selected="t.id === selected"
              @click="selected = selected === t.id ? null : t.id"
            />
            <div v-if="!inBand(b.id).length" class="bempty">none</div>
          </div>
        </div>
      </section>

      <section v-if="current" class="col detail">
        <div
          role="separator"
          aria-orientation="vertical"
          aria-label="Resize the details"
          :aria-valuenow="width"
          tabindex="0"
          :class="['resize', { on: dragging }]"
          @pointerdown="drag"
          @dblclick="setWidth(initialWidth)"
          @keydown="key"
        />
        <div class="colh">Details</div>
        <DetailPanel v-model:tab="tab" :task="current" :projects="state.value.value.projects ?? []" @close="selected = null" />
      </section>
    </main>
  </div>
</template>

<style scoped>
.shell {
  height: 100vh;
  display: flex;
  flex-direction: column;
  background: var(--muted);
  color: var(--foreground);
}
.top {
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 4);
  padding: calc(var(--spacing) * 2) calc(var(--spacing) * 4);
  border-bottom: 1px solid var(--border);
  background: var(--card);
}
.top h1 {
  margin: 0;
  font-size: var(--text-title);
  font-weight: 700;
}
.repo {
  color: var(--muted-foreground);
  font-weight: 600;
}
.err {
  color: var(--destructive);
  font-size: var(--text-small);
}
.addr {
  margin-left: auto;
  color: var(--muted-foreground);
}
.sites {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 2);
}
.sites .lbl {
  font-size: var(--text-caption);
  color: var(--muted-foreground);
  text-transform: uppercase;
  letter-spacing: 0.08em;
  font-weight: 700;
}
main {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: 290px minmax(420px, 1fr);
  gap: calc(var(--spacing) * 3);
  padding: calc(var(--spacing) * 3);
}
main.with-detail {
  grid-template-columns: 290px minmax(400px, 1fr) var(--dw);
}
main.dragging {
  cursor: col-resize;
  user-select: none;
}
.detail {
  position: relative;
}
.resize {
  position: absolute;
  inset: 0 auto 0 calc(var(--spacing) * -3);
  width: calc(var(--spacing) * 3);
  cursor: col-resize;
  display: flex;
  justify-content: center;
  outline: none;
}
.resize::after {
  content: "";
  width: 2px;
  border-radius: 1px;
}
.resize:hover::after,
.resize:focus-visible::after,
.resize.on::after {
  background: var(--ring);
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
