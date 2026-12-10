<script setup lang="ts">
// A card the harness keeps up to date, such as a pull request's in
// #pull-requests: its title, which links, its text, its images and videos
// under their captions, and its button.
import { ref, watch } from "vue";
import { Harness } from "@backend";
import { Button } from "@ui/components/button";
import Markdown from "@ui/components/Markdown.vue";
import { image } from "@/assets";

interface CardFile {
  id: number;
  name: string;
  type: string;
  caption: string;
}
const props = defineProps<{
  card: { title: string; url: string; text: string; color: number; files: CardFile[] | null; button?: { ID: string; Label: string; Disabled: boolean } | null };
}>();

// Each file once, as a data: URL.
const urls = ref<Record<number, string>>({});
watch(
  () => (props.card.files ?? []).map((f) => f.id).join(),
  async () => {
    for (const f of props.card.files ?? []) {
      if (!urls.value[f.id]) {
        urls.value = { ...urls.value, [f.id]: await Harness.CardFile(f.id).catch(() => "") };
      }
    }
  },
  { immediate: true },
);

const answer = ref("");
const pressing = ref(false);
async function press() {
  if (!props.card.button) return;
  pressing.value = true;
  try {
    answer.value = await Harness.Press(props.card.button.ID);
  } catch (e) {
    answer.value = String(e instanceof Error ? e.message : e);
  } finally {
    pressing.value = false;
  }
}
const color = (c: number) => "#" + c.toString(16).padStart(6, "0");
</script>

<template>
  <article class="card" :style="{ '--edge': card.color ? color(card.color) : 'var(--border)' }">
    <a v-if="card.url" :href="card.url" class="title">{{ card.title }}</a>
    <b v-else class="title">{{ card.title }}</b>
    <Markdown v-if="card.text" class="md" :text="card.text" :image="image" />
    <figure v-for="f in card.files ?? []" :key="f.id">
      <figcaption v-if="f.caption">{{ f.caption }}</figcaption>
      <video v-if="f.type.startsWith('video/') && urls[f.id]" :src="urls[f.id]" controls />
      <img v-else-if="f.type.startsWith('image/') && urls[f.id]" :src="urls[f.id]" :alt="f.caption || f.name" />
    </figure>
    <div v-if="card.button" class="act">
      <Button size="sm" :disabled="card.button.Disabled || pressing" @click="press">{{ card.button.Label }}</Button>
      <span v-if="answer" class="ans">{{ answer }}</span>
    </div>
  </article>
</template>

<style scoped>
.card {
  border-left: 3px solid var(--edge);
  padding-left: calc(var(--spacing) * 3);
  display: flex;
  flex-direction: column;
  gap: calc(var(--spacing) * 1.5);
}
.title {
  font-weight: 650;
  color: inherit;
}
.md {
  font-size: var(--text-small);
}
figure {
  margin: 0;
}
figcaption {
  font-size: var(--text-caption);
  color: var(--muted-foreground);
  margin-bottom: calc(var(--spacing) * 1);
}
img,
video {
  max-width: 100%;
  border-radius: 6px;
  border: 1px solid var(--border);
}
.act {
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 2);
}
.ans {
  font-size: var(--text-small);
  color: var(--muted-foreground);
}
</style>
