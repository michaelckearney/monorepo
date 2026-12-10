<script setup lang="ts">
import { CircleCheck, CircleDot, ExternalLink, MessagesSquare } from "lucide-vue-next";
import type { Item } from "@/types";
import { computed } from "vue";
import { when } from "@/assets";
import Post from "@/components/Post.vue";

// A summary of the issue: its state, labels and opening post, and a link
// to the whole conversation, on the Issues page or on GitHub.
const props = defineProps<{ item: Item }>();
const here = computed(() => props.item.issue.url.startsWith("#/"));
const comments = computed(() => (props.item.timeline ?? []).filter((e) => e.user).length);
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
    <a class="chip" :href="item.issue.url"><ExternalLink v-if="!here" :size="12" /> #{{ item.issue.number }} {{ here ? "in Issues" : "on GitHub" }}</a>
  </div>

  <Post :user="item.issue.user" :time="item.issue.time" :body="item.issue.body" verb="opened this" />
  <a class="more" :href="item.issue.url">{{ comments ? `${comments} comment${comments === 1 ? "" : "s"}: see the conversation` : "See the conversation" }}</a>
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
.more {
  display: inline-block;
  margin-top: calc(var(--spacing) * 3);
  font-size: var(--text-small);
}
</style>
