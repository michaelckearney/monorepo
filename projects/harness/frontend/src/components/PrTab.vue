<script setup lang="ts">
import { computed } from "vue";
import {
  CircleCheck,
  CircleX,
  Clock,
  ExternalLink,
  GitMerge,
  GitPullRequest,
  GitPullRequestClosed,
  GitPullRequestDraft,
} from "lucide-vue-next";
import type { Item } from "@/types";
import { when } from "@/assets";
import Post from "@/components/Post.vue";

// A summary of the pull request: its state, description, checks, each
// reviewer's decision and how much it changes, and a link to the whole of
// it, on the Repository page or on GitHub.
const props = defineProps<{ pr: NonNullable<Item["pr"]> }>();
const here = computed(() => props.pr.url.startsWith("#/"));

const state = computed(() => {
  const p = props.pr;
  if (p.state === "merged") return { icon: GitMerge, text: "Merged" };
  if (p.state === "closed") return { icon: GitPullRequestClosed, text: "Closed" };
  if (p.draft) return { icon: GitPullRequestDraft, text: "Draft" };
  return { icon: GitPullRequest, text: "Open" };
});
const ci = computed(() => {
  switch (props.pr.ci) {
    case "success":
      return { icon: CircleCheck, text: "CI passed", cls: "ok" };
    case "failure":
    case "error":
      return { icon: CircleX, text: "CI failed", cls: "bad" };
    default:
      return { icon: Clock, text: props.pr.ci ? "CI is running" : "CI has not run yet", cls: "" };
  }
});
const files = computed(() => props.pr.files ?? []);
const added = computed(() => files.value.reduce((n, f) => n + Math.max(f.added, 0), 0));
const deleted = computed(() => files.value.reduce((n, f) => n + Math.max(f.deleted, 0), 0));
</script>

<template>
  <div class="state">
    <span :class="['pill', pr.state]"><component :is="state.icon" :size="13" /> {{ state.text }}</span>
    <span class="mut"><b>{{ pr.user }}</b> wants to merge <code>{{ pr.branch }}</code> into <code>main</code></span>
  </div>
  <div class="links">
    <a class="chip" :href="pr.url"><ExternalLink v-if="!here" :size="12" /> #{{ pr.number }} {{ here ? "in Repository" : "on GitHub" }}</a>
  </div>

  <div class="prt">{{ pr.title }}</div>
  <Post :user="pr.user" :time="pr.time" :body="pr.body" verb="opened this" />

  <section class="sec">
    <h3>Checks</h3>
    <div :class="['row', ci.cls]"><component :is="ci.icon" :size="15" /> {{ ci.text }}</div>
    <pre v-if="ci.cls === 'bad' && pr.ciText" class="fail">{{ pr.ciText }}</pre>
  </section>

  <section class="sec">
    <h3>Reviews</h3>
    <div v-for="r in pr.reviews ?? []" :key="r.user" :class="['row', { bad: r.state === 'changes requested' }]">
      <CircleCheck v-if="r.state === 'approved'" :size="15" /><CircleX v-else-if="r.state === 'changes requested'" :size="15" /><Clock v-else :size="15" />
      <b>{{ r.user }}</b> {{ r.state }} <span class="mut">{{ when(r.time) }}</span>
    </div>
    <div v-if="!(pr.reviews ?? []).length" class="row mut">No reviews yet.</div>
  </section>

  <section class="sec">
    <h3>
      Files changed <span class="mut">{{ files.length }}</span>
      <span class="adds">+{{ added }}</span> <span class="dels">−{{ deleted }}</span>
    </h3>
    <a :href="pr.url">See the files and the whole conversation</a>
  </section>
</template>

<style scoped>
.state {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: calc(var(--spacing) * 2);
  font-size: var(--text-small);
}
.pill {
  display: inline-flex;
  align-items: center;
  gap: calc(var(--spacing) * 1);
  font-weight: 600;
  border-radius: 999px;
  padding: calc(var(--spacing) * 0.5) calc(var(--spacing) * 2.5);
  background: var(--secondary);
}
.mut {
  color: var(--muted-foreground);
}
code {
  font: var(--text-caption) / 1.4 ui-monospace, SFMono-Regular, Menlo, monospace;
  background: var(--secondary);
  border-radius: 4px;
  padding: 0 calc(var(--spacing) * 1);
}
.links {
  display: flex;
  gap: calc(var(--spacing) * 1.5);
  margin: calc(var(--spacing) * 2) 0 calc(var(--spacing) * 3);
}
.prt {
  font-weight: 650;
  margin-bottom: calc(var(--spacing) * 2);
}
.sec {
  margin-top: calc(var(--spacing) * 5);
}
h3 {
  display: flex;
  align-items: baseline;
  gap: calc(var(--spacing) * 2);
  margin: 0 0 calc(var(--spacing) * 2);
  font-size: var(--text-small);
  font-weight: 650;
}
.row {
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 2);
  font-size: var(--text-small);
  padding: calc(var(--spacing) * 0.5) 0;
}
.row svg {
  flex: none;
}
.row.ok svg {
  color: var(--ci);
}
.row.bad svg,
.row.bad {
  color: var(--destructive);
}
.fail {
  margin: calc(var(--spacing) * 1.5) 0 0;
  white-space: pre-wrap;
  background: var(--secondary);
  border-radius: 8px;
  padding: calc(var(--spacing) * 2) calc(var(--spacing) * 3);
  font: var(--text-small) / 1.45 ui-monospace, SFMono-Regular, Menlo, monospace;
}
.adds {
  color: var(--ci);
}
.dels {
  color: var(--destructive);
}
</style>
