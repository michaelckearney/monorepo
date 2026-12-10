<script setup lang="ts">
// An issue or pull request on the built-in platform, as you see it and act
// on it: its state, labels, the opening post and the conversation, and a
// box to comment in. A pull request's own parts go in the slot, between
// the conversation and the box.
import { computed, ref, watch } from "vue";
import { CircleCheck, CircleDot, GitMerge, GitPullRequest, GitPullRequestClosed, GitPullRequestDraft } from "lucide-vue-next";
import { Harness } from "@backend";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";
import { Textarea } from "@ui/components/textarea";
import Post from "@/components/Post.vue";
import { when } from "@/assets";
import type { Detail } from "@/types";


const props = defineProps<{ detail: Detail }>();
const emit = defineEmits<{ changed: [] }>();

const state = computed(() => {
  const d = props.detail;
  if (d.state === "merged") return { icon: GitMerge, text: "Merged" };
  if (d.pr && d.state === "closed") return { icon: GitPullRequestClosed, text: "Closed" };
  if (d.pr && d.draft) return { icon: GitPullRequestDraft, text: "Draft" };
  if (d.pr) return { icon: GitPullRequest, text: "Open" };
  return d.state === "open" ? { icon: CircleDot, text: "Open" } : { icon: CircleCheck, text: "Closed" };
});
const user = (u: string) => (u === "harness" ? "harness[bot]" : u);

const comment = ref("");
const busy = ref(false);
const error = ref("");
async function act(f: () => Promise<unknown>) {
  busy.value = true;
  error.value = "";
  try {
    await f();
    emit("changed");
    return true;
  } catch (e) {
    error.value = String(e instanceof Error ? e.message : e);
    return false;
  } finally {
    busy.value = false;
  }
}
async function send() {
  if (await act(() => Harness.CommentOn(props.detail.number, comment.value))) comment.value = "";
}

// Labels, as one line, comma between: agent:claude-code picks an item's
// agent.
const labels = ref("");
const editing = ref(false);
watch(
  () => props.detail.labels?.join(", "),
  (l) => {
    if (!editing.value) labels.value = l ?? "";
  },
  { immediate: true },
);
async function saveLabels() {
  const list = labels.value.split(",").map((l) => l.trim()).filter(Boolean);
  if (await act(() => Harness.SetLabels(props.detail.number, list))) editing.value = false;
}
</script>

<template>
  <article class="conv">
    <h2>{{ detail.title }} <span class="num">#{{ detail.number }}</span></h2>
    <div class="state">
      <span :class="['pill', detail.state]"><component :is="state.icon" :size="13" /> {{ state.text }}</span>
      <span class="mut"><b>{{ user(detail.user) }}</b> opened this {{ when(detail.created) }}</span>
    </div>
    <div class="labels">
      <template v-if="!editing">
        <span v-for="l in detail.labels ?? []" :key="l" class="chip">{{ l }}</span>
        <button class="lnk" @click="editing = true">{{ (detail.labels ?? []).length ? "Edit labels" : "Add labels" }}</button>
      </template>
      <form v-else class="lform" @submit.prevent="saveLabels">
        <Input v-model="labels" aria-label="Labels" placeholder="Labels, such as agent:claude-code" />
        <Button size="sm" type="submit" :disabled="busy">Save</Button>
        <Button size="sm" variant="ghost" type="button" @click="editing = false">Cancel</Button>
      </form>
    </div>

    <ol class="tl">
      <li><Post :user="user(detail.user)" :time="detail.created" :body="detail.body" verb="opened this" /></li>
      <li v-for="(p, i) in detail.posts ?? []" :key="i"><Post :user="user(p.user)" :time="p.time" :body="p.body" :verb="p.verb" /></li>
    </ol>

    <slot />

    <form class="box" @submit.prevent="send">
      <Textarea v-model="comment" rows="3" placeholder="Leave a comment" aria-label="Comment" />
      <div class="acts">
        <Button
          v-if="detail.state !== 'merged'"
          type="button"
          variant="outline"
          size="sm"
          :disabled="busy"
          @click="act(() => Harness.SetOpen(detail.number, detail.state !== 'open'))"
        >
          {{ detail.state === "open" ? (detail.pr ? "Close pull request" : "Close issue") : "Reopen" }}
        </Button>
        <Button type="submit" size="sm" :disabled="busy || !comment.trim()">Comment</Button>
      </div>
    </form>
    <p v-if="error" class="err" role="alert">{{ error }}</p>
  </article>
</template>

<style scoped>
.conv {
  display: flex;
  flex-direction: column;
  gap: calc(var(--spacing) * 3);
}
h2 {
  margin: 0;
  font-size: var(--text-title);
  font-weight: 650;
}
.num {
  color: var(--muted-foreground);
  font-weight: 400;
}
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
.labels {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: calc(var(--spacing) * 1.5);
}
.lnk {
  font: inherit;
  font-size: var(--text-caption);
  color: var(--muted-foreground);
  background: none;
  border: 0;
  cursor: pointer;
  text-decoration: underline;
}
.lform {
  display: flex;
  gap: calc(var(--spacing) * 2);
}
.lform :deep(input) {
  width: 320px;
}
.tl {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: calc(var(--spacing) * 4);
}
.box {
  display: flex;
  flex-direction: column;
  gap: calc(var(--spacing) * 2);
}
.acts {
  display: flex;
  justify-content: flex-end;
  gap: calc(var(--spacing) * 2);
}
.err {
  margin: 0;
  color: var(--destructive);
  font-size: var(--text-small);
}
</style>
