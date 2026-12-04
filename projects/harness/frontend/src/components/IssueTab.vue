<script setup lang="ts">
import { CircleCheck, CircleDot, ExternalLink, MessagesSquare } from "lucide-vue-next";
import type { Item } from "@/types";
import { ACTORS } from "@/actors";
import { when } from "@/assets";
import Post from "@/components/Post.vue";

// The issue as GitHub shows it: its state, the opening post, and the
// conversation, with what happened to the item between the comments.
defineProps<{ item: Item }>();
</script>

<template>
  <div class="state">
    <span :class="['pill', item.issue.state]">
      <CircleDot v-if="item.issue.state === 'open'" :size="13" /><CircleCheck v-else :size="13" />
      {{ item.issue.state === "open" ? "Open" : "Closed" }}
    </span>
    <span class="mut"><b>{{ item.issue.user }}</b> opened this {{ when(item.issue.time) }}</span>
  </div>
  <div class="links">
    <span v-for="l in item.issue.labels ?? []" :key="l" class="chip">{{ l }}</span>
    <a v-if="item.issue.thread" class="chip" :href="item.issue.thread"><MessagesSquare :size="12" /> thread</a>
    <a class="chip" :href="item.issue.url"><ExternalLink :size="12" /> #{{ item.issue.number }} on GitHub</a>
  </div>

  <ol class="tl">
    <li><Post :user="item.issue.user" :time="item.issue.time" :body="item.issue.body" verb="opened this" /></li>
    <li v-for="(e, i) in item.timeline ?? []" :key="i" :class="e.user ? 'c' : 'ev'">
      <Post v-if="e.user" :user="e.user" :time="e.time" :body="e.body ?? ''" :verb="e.onPR ? 'commented on the PR' : undefined" />
      <div v-else :class="['evr', 'a-' + e.actor]">
        <i class="dot" /><span><b>{{ ACTORS[e.actor] ?? e.actor }}</b> {{ e.text }}</span><span class="mut">{{ when(e.time) }}</span>
      </div>
    </li>
  </ol>
</template>

<style scoped>
.state {
  display: flex;
  align-items: center;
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
.links {
  display: flex;
  flex-wrap: wrap;
  gap: calc(var(--spacing) * 1.5);
  margin: calc(var(--spacing) * 2) 0 calc(var(--spacing) * 4);
}
.tl {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: calc(var(--spacing) * 2);
  position: relative;
}
/* The thread line the posts and events hang on, under the avatars. */
.tl::before {
  content: "";
  position: absolute;
  left: 13.5px;
  top: 28px;
  bottom: 0;
  border-left: 1px solid var(--border);
}
.tl > li {
  position: relative;
}
.tl > li.c {
  margin-top: calc(var(--spacing) * 2);
}
.evr {
  display: grid;
  grid-template-columns: 28px 1fr auto;
  gap: calc(var(--spacing) * 2.5);
  align-items: baseline;
  font-size: var(--text-small);
}
.evr .dot {
  justify-self: center;
  box-shadow: 0 0 0 3px var(--card);
}
</style>
