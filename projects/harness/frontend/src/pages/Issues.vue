<script setup lang="ts">
// Issues on the built-in platform: the list, searched in GitHub's words,
// and the issue you open, beside it. You can open an issue yourself; the
// harness opens one for each piece of work, and hears what you say on it.
import { computed, ref, watch } from "vue";
import { CircleCheck, CircleDot, MessageSquare, Plus } from "lucide-vue-next";
import { Harness } from "@backend";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";
import { Textarea } from "@ui/components/textarea";
import Conversation from "@/components/Conversation.vue";
import type { Detail } from "@/types";
import { when } from "@/assets";
import { go, href } from "@/router";
import { usePoll } from "@/poll";

const props = defineProps<{ parts: string[] }>();
const number = computed(() => (props.parts[0] && props.parts[0] !== "new" ? Number(props.parts[0]) : 0));
const creating = computed(() => props.parts[0] === "new");

const filter = ref<"open" | "closed">("open");
const words = ref("");
const query = computed(() => `is:issue is:${filter.value} ${words.value}`);
const list = usePoll(() => Harness.Issues(query.value), [], 2000);
watch(query, () => list.reload());

const detail = usePoll(() => (number.value ? Harness.Issue(number.value) : Promise.resolve(null as Detail | null)), null as Detail | null, 2000);
watch(number, () => detail.reload());

const title = ref("");
const body = ref("");
const error = ref("");
async function create() {
  error.value = "";
  try {
    const n = await Harness.NewIssue(title.value, body.value);
    title.value = "";
    body.value = "";
    await list.reload();
    go("issues", n);
  } catch (e) {
    error.value = String(e instanceof Error ? e.message : e);
  }
}
const user = (u: string) => (u === "harness" ? "harness[bot]" : u);
</script>

<template>
  <div class="issues">
    <section class="col">
      <div class="bar">
        <div class="seg" role="radiogroup" aria-label="State">
          <button :class="{ on: filter === 'open' }" @click="filter = 'open'"><CircleDot :size="13" /> Open</button>
          <button :class="{ on: filter === 'closed' }" @click="filter = 'closed'"><CircleCheck :size="13" /> Closed</button>
        </div>
        <Input v-model="words" aria-label="Search" placeholder="Search" />
        <Button as="a" :href="href('issues', 'new')" size="sm"><Plus :size="13" /> New issue</Button>
      </div>
      <ul class="list">
        <li v-for="i in list.value.value ?? []" :key="i.number" :class="{ on: i.number === number }">
          <a :href="href('issues', i.number)">
            <component :is="i.state === 'open' ? CircleDot : CircleCheck" :size="14" :class="['ic', i.state]" />
            <span class="t">{{ i.title }}</span>
            <span v-if="i.comments" class="cm"><MessageSquare :size="12" /> {{ i.comments }}</span>
            <span class="meta">#{{ i.number }} by {{ user(i.user) }} · {{ when(i.updated) }}</span>
            <span v-if="(i.labels ?? []).length" class="lb"><span v-for="l in i.labels ?? []" :key="l" class="chip">{{ l }}</span></span>
          </a>
        </li>
        <li v-if="!(list.value.value ?? []).length" class="empty">No {{ filter }} issues.</li>
      </ul>
    </section>

    <section class="col view">
      <form v-if="creating" class="new" @submit.prevent="create">
        <h2>New issue</h2>
        <Input v-model="title" aria-label="Title" placeholder="Title" />
        <Textarea v-model="body" rows="8" aria-label="Description" placeholder="What should change, and why" />
        <Button type="submit" :disabled="!title.trim()">Open issue</Button>
        <p v-if="error" class="err">{{ error }}</p>
      </form>
      <Conversation v-else-if="detail.value.value" :detail="detail.value.value" @changed="detail.reload(); list.reload()" />
      <p v-else-if="detail.error.value" class="err">{{ detail.error.value }}</p>
      <p v-else class="empty">Pick an issue to see it here.</p>
    </section>
  </div>
</template>

<style scoped>
.issues {
  height: 100%;
  display: grid;
  grid-template-columns: minmax(360px, 1fr) minmax(420px, 1.3fr);
  gap: calc(var(--spacing) * 3);
  padding: calc(var(--spacing) * 3);
}
.col {
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: calc(var(--spacing) * 2);
}
.view {
  overflow: auto;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: calc(var(--spacing) * 4);
}
.bar {
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 2);
}
.bar :deep(input) {
  flex: 1;
}
.seg {
  display: flex;
  border: 1px solid var(--border);
  border-radius: 8px;
  overflow: hidden;
}
.seg button {
  font: inherit;
  font-size: var(--text-small);
  display: inline-flex;
  align-items: center;
  gap: calc(var(--spacing) * 1);
  background: var(--card);
  color: var(--muted-foreground);
  border: 0;
  padding: calc(var(--spacing) * 1.5) calc(var(--spacing) * 2.5);
  cursor: pointer;
}
.seg button.on {
  color: var(--foreground);
  background: var(--secondary);
  font-weight: 600;
}
.list {
  flex: 1;
  min-height: 0;
  overflow: auto;
  list-style: none;
  margin: 0;
  padding: 0;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 12px;
}
.list li {
  border-bottom: 1px solid var(--border);
}
.list li.on {
  background: var(--secondary);
}
.list a {
  display: grid;
  grid-template-columns: 18px 1fr auto;
  gap: calc(var(--spacing) * 0.5) calc(var(--spacing) * 2);
  padding: calc(var(--spacing) * 2.5) calc(var(--spacing) * 3);
  color: inherit;
  text-decoration: none;
  font-size: var(--text-small);
}
.ic.open {
  color: var(--ci);
}
.ic.closed {
  color: var(--muted-foreground);
}
.t {
  font-weight: 600;
}
.cm {
  display: inline-flex;
  align-items: center;
  gap: calc(var(--spacing) * 1);
  color: var(--muted-foreground);
}
.meta,
.lb {
  grid-column: 2 / -1;
  color: var(--muted-foreground);
  font-size: var(--text-caption);
}
.lb {
  display: flex;
  gap: calc(var(--spacing) * 1);
}
.new {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: calc(var(--spacing) * 2);
}
.new :deep(input),
.new :deep(textarea) {
  width: 100%;
}
.new h2 {
  margin: 0;
  font-size: var(--text-title);
}
.empty {
  color: var(--muted-foreground);
  font-size: var(--text-small);
  font-style: italic;
  padding: calc(var(--spacing) * 3);
}
.err {
  color: var(--destructive);
  font-size: var(--text-small);
}
</style>
