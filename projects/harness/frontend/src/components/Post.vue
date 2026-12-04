<script setup lang="ts">
import Markdown from "@ui/components/Markdown.vue";
import { image, when } from "@/assets";

// One post in a conversation, as GitHub shows it: who wrote it, when, and
// what they wrote, in markdown. A bot's login ends in [bot].
const props = defineProps<{ user: string; time?: string; body: string; verb?: string }>();
const bot = props.user.endsWith("[bot]");
</script>

<template>
  <article class="post">
    <span :class="['av', bot ? 'a-cp' : 'a-you']" aria-hidden="true">{{ user.replace("[bot]", "").slice(0, 1).toUpperCase() }}</span>
    <div class="pb">
      <div class="ph">
        <b>{{ user.replace("[bot]", "") }}</b>
        <span v-if="bot" class="tag">bot</span>
        <span class="mut">{{ verb ?? "commented" }} {{ when(time) }}</span>
      </div>
      <Markdown class="md" :text="body.trim() || '_No description._'" :image="image" />
    </div>
  </article>
</template>

<style scoped>
.post {
  display: grid;
  grid-template-columns: 28px 1fr;
  gap: calc(var(--spacing) * 2.5);
}
.av {
  width: 28px;
  height: 28px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  font-size: var(--text-small);
  font-weight: 700;
  color: var(--card);
  background: var(--a);
}
.pb {
  min-width: 0;
}
.ph {
  display: flex;
  align-items: baseline;
  gap: calc(var(--spacing) * 1.5);
  font-size: var(--text-small);
  margin: calc(var(--spacing) * 1) 0 calc(var(--spacing) * 1.5);
}
.tag {
  font-size: var(--text-caption);
  border: 1px solid var(--border);
  border-radius: 6px;
  padding: 0 calc(var(--spacing) * 1);
  color: var(--muted-foreground);
}
.mut {
  color: var(--muted-foreground);
}
.md {
  font-size: var(--text-small);
}
</style>
