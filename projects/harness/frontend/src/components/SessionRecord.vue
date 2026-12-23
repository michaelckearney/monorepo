<script setup lang="ts">
import { computed } from "vue";
import Transcript from "@ui/components/Transcript.vue";
import { turnItems, type Detail } from "@/history";

// A session's record, under its step in History: its prompt, the harness
// commands it called, its conversation as a transcript, and what it printed.
const props = defineProps<{ detail: Detail }>();
const turns = computed(() => turnItems(props.detail.turns ?? []));
</script>

<template>
  <div class="session">
    <div class="res" :class="{ bad: detail.result !== 'ok' && detail.result !== 'running' }">
      Session {{ detail.session }} on {{ detail.agent }} · {{ detail.provider }} request{{ detail.provider === 1 ? "" : "s" }} through the provider proxy
    </div>
    <details v-if="detail.prompt">
      <summary class="lab">Prompt</summary>
      <pre>{{ detail.prompt }}</pre>
    </details>
    <template v-if="detail.calls?.length">
      <div class="lab">Harness commands</div>
      <ul class="calls">
        <li v-for="(c, j) in detail.calls" :key="j"><b>{{ c[0] }}</b> {{ c[1] }}</li>
      </ul>
    </template>
    <template v-if="turns.items.length">
      <div class="lab">Conversation · {{ detail.turns?.length }} turns</div>
      <div class="turns flex flex-col gap-3">
        <Transcript :items="turns.items">
          <template #step="{ step }">
            <template v-for="call in [turns.tools.get(step.key)!]" :key="step.key">
              <pre>{{ call.input }}</pre>
              <pre v-if="call.output">{{ call.output }}</pre>
            </template>
          </template>
        </Transcript>
      </div>
    </template>
    <template v-if="detail.output">
      <div class="lab">Output</div>
      <pre>{{ detail.output }}</pre>
    </template>
  </div>
</template>

<style scoped>
.session {
  font-size: var(--text-small);
}
.res {
  color: var(--muted-foreground);
}
.res.bad {
  color: var(--destructive);
}
pre {
  margin: 0 0 calc(var(--spacing) * 1.5);
  max-height: 240px;
  overflow: auto;
  white-space: pre-wrap;
  background: var(--secondary);
  border-radius: var(--radius-md);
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
summary.lab {
  cursor: pointer;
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
</style>
