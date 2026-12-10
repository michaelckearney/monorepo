<script setup lang="ts">
// Messaging on the built-in platform: channels on the left, a channel's
// threads in the middle, and the thread you open on the right. Everything
// you write reaches the bots: a new request starts a thread, and the
// harness answers in it.
import { computed, ref, watch } from "vue";
import { Hash, Send } from "lucide-vue-next";
import { Harness } from "@backend";
import { Button } from "@ui/components/button";
import { Textarea } from "@ui/components/textarea";
import Markdown from "@ui/components/Markdown.vue";
import Card from "@/components/Card.vue";
import { image, when } from "@/assets";
import { go, href } from "@/router";
import { usePoll } from "@/poll";

const props = defineProps<{ parts: string[] }>();
const channel = computed(() => props.parts[0] ?? "general");
const thread = computed(() => props.parts[1] ?? "");

const channels = usePoll(() => Harness.Channels(), [] as string[], 3000);
const threads = usePoll(() => Harness.Channel(channel.value), [], 1500);
const messages = usePoll(() => (thread.value ? Harness.Thread(channel.value, thread.value) : Promise.resolve([])), [], 1500);
watch(channel, () => threads.reload());
watch(thread, () => messages.reload());
const list = computed(() => threads.value.value ?? []);
const open = computed(() => messages.value.value ?? []);

const draft = ref("");
const reply = ref("");
const sending = ref(false);
const error = ref("");
async function send(text: string, inThread: string) {
  sending.value = true;
  error.value = "";
  try {
    const t = await Harness.Send(channel.value, inThread, text);
    if (inThread) {
      reply.value = "";
      await messages.reload();
    } else {
      draft.value = "";
      await threads.reload();
      go("messaging", channel.value, t);
    }
  } catch (e) {
    error.value = String(e instanceof Error ? e.message : e);
  } finally {
    sending.value = false;
  }
}
// Enter sends; Shift+Enter is a new line.
function enter(e: KeyboardEvent, text: string, inThread: string) {
  if (e.key === "Enter" && !e.shiftKey && !e.isComposing && text.trim()) {
    e.preventDefault();
    void send(text, inThread);
  }
}
const who = (u: string) => (u === "you" ? "You" : u === "harness" ? "Harness" : u);
</script>

<template>
  <div class="msg">
    <nav class="chans" aria-label="Channels">
      <div class="colh">Channels</div>
      <a v-for="c in channels.value.value" :key="c" :href="href('messaging', c)" :class="{ on: c === channel }"><Hash :size="14" />{{ c }}</a>
    </nav>

    <section class="threads">
      <div class="colh"># {{ channel }}</div>
      <ol class="list">
        <li v-for="m in list" :key="m.id" :class="{ on: m.id === thread }">
          <Card v-if="m.card" :card="m.card" />
          <a v-else :href="href('messaging', channel, m.id)" class="first">
            <span :class="['who', 'u-' + m.user]">{{ who(m.user) }}</span>
            <span class="tm">{{ when(m.time) }}</span>
            <span class="tx">{{ m.text }}</span>
          </a>
          <a :href="href('messaging', channel, m.id)" class="replies">
            {{ m.replies ? `${m.replies} repl${m.replies === 1 ? "y" : "ies"}` : m.card ? "Talk about it" : "Open" }}
          </a>
        </li>
        <li v-if="!list.length" class="empty">Nothing here yet. Ask the harness for something below.</li>
      </ol>
      <form class="compose" @submit.prevent="send(draft, '')">
        <Textarea v-model="draft" :placeholder="`New request in #${channel}`" rows="2" aria-label="New request" @keydown="enter($event, draft, '')" />
        <Button type="submit" size="sm" :disabled="sending || !draft.trim()"><Send :size="13" /> Send</Button>
      </form>
      <p v-if="error && !thread" class="err">{{ error }}</p>
    </section>

    <section v-if="thread" class="thread">
      <div class="colh">Thread</div>
      <ol class="posts">
        <li v-for="m in open" :key="m.id">
          <Card v-if="m.card" :card="m.card" />
          <template v-else>
            <div class="ph">
              <span :class="['who', 'u-' + m.user]">{{ who(m.user) }}</span>
              <span class="tm">{{ when(m.time) }}</span>
            </div>
            <Markdown class="md" :text="m.text" :image="image" />
          </template>
        </li>
      </ol>
      <form class="compose" @submit.prevent="send(reply, thread)">
        <Textarea v-model="reply" placeholder="Reply" rows="2" aria-label="Reply" @keydown="enter($event, reply, thread)" />
        <Button type="submit" size="sm" :disabled="sending || !reply.trim()"><Send :size="13" /> Reply</Button>
      </form>
      <p v-if="error" class="err">{{ error }}</p>
    </section>
  </div>
</template>

<style scoped>
.msg {
  height: 100%;
  display: grid;
  grid-template-columns: 200px minmax(320px, 1fr) minmax(360px, 1fr);
  gap: calc(var(--spacing) * 3);
  padding: calc(var(--spacing) * 3);
}
.chans,
.threads,
.thread {
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: calc(var(--spacing) * 2);
}
.chans a {
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 1.5);
  font-size: var(--text-small);
  color: var(--muted-foreground);
  text-decoration: none;
  border-radius: 8px;
  padding: calc(var(--spacing) * 1.5) calc(var(--spacing) * 2);
}
.chans a.on {
  color: var(--foreground);
  background: var(--card);
  font-weight: 600;
}
.list,
.posts {
  flex: 1;
  min-height: 0;
  overflow: auto;
  list-style: none;
  margin: 0;
  padding: calc(var(--spacing) * 2);
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 12px;
  display: flex;
  flex-direction: column;
  gap: calc(var(--spacing) * 3);
}
.list > li {
  border-radius: 8px;
  padding: calc(var(--spacing) * 1.5);
}
.list > li.on {
  background: var(--secondary);
}
.first {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 0 calc(var(--spacing) * 2);
  color: inherit;
  text-decoration: none;
  font-size: var(--text-small);
}
.first .tx {
  grid-column: 1 / -1;
  white-space: pre-wrap;
  overflow: hidden;
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
}
.who {
  font-weight: 650;
}
.u-harness {
  color: var(--cp);
}
.tm {
  color: var(--muted-foreground);
  font-size: var(--text-caption);
}
.replies {
  display: inline-block;
  margin-top: calc(var(--spacing) * 1);
  font-size: var(--text-caption);
  color: var(--muted-foreground);
}
.ph {
  display: flex;
  gap: calc(var(--spacing) * 2);
  align-items: baseline;
  font-size: var(--text-small);
  margin-bottom: calc(var(--spacing) * 1);
}
.md {
  font-size: var(--text-small);
}
.compose {
  display: flex;
  align-items: flex-end;
  gap: calc(var(--spacing) * 2);
}
.compose :deep(textarea) {
  flex: 1;
  resize: none;
}
.empty {
  color: var(--muted-foreground);
  font-size: var(--text-small);
  font-style: italic;
}
.err {
  margin: 0;
  color: var(--destructive);
  font-size: var(--text-small);
}
</style>
