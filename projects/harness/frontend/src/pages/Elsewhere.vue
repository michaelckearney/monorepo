<script setup lang="ts">
// A part the harness uses a third party's platform for: its page is a link
// there.
import { ExternalLink } from "lucide-vue-next";
import { Button } from "@ui/components/button";

const props = defineProps<{ page: string; platform: { name: string; url?: string } }>();
const names: Record<string, string> = { github: "GitHub", discord: "Discord", slack: "Slack" };
const name = names[props.platform.name] ?? props.platform.name;
</script>

<template>
  <section class="elsewhere">
    <h2>{{ page }} is on {{ name }}</h2>
    <p>This harness uses {{ name }} for {{ page.toLowerCase() }}, as the server's harness.yaml says.</p>
    <Button v-if="platform.url" as="a" :href="platform.url"><ExternalLink :size="14" /> Open {{ name }}</Button>
  </section>
</template>

<style scoped>
.elsewhere {
  max-width: 480px;
  margin: calc(var(--spacing) * 16) auto;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: calc(var(--spacing) * 3);
}
h2 {
  margin: 0;
  font-size: var(--text-title);
  font-weight: 650;
}
p {
  margin: 0;
  color: var(--muted-foreground);
}
</style>
