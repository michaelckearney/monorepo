<script setup lang="ts">
// What queued work waits for that this computer lacks: Docker, which
// sessions run in, or a sign-in to an agent. The harness asks for each
// only once a bot needs it.
import { ref } from "vue";
import { Harness } from "@backend";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";

defineProps<{ needs: string[]; local: boolean }>();
const token = ref("");
const busy = ref(false);
const error = ref("");
const saved = ref(false);

async function signIn() {
  busy.value = true;
  error.value = "";
  try {
    await Harness.SignIn("claude-code", token.value);
    token.value = "";
    saved.value = true;
  } catch (e) {
    error.value = String(e instanceof Error ? e.message : e);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <div v-if="needs.length" class="needs" role="status">
    <div v-if="needs.includes('docker') || needs.includes('podman')" class="need">
      <b>The bots need Docker.</b>
      <span>Each session runs in a container. Install Docker Desktop, or start it, and the queued work begins.</span>
    </div>
    <div v-if="needs.includes('claude-code')" class="need">
      <b>Sign in to Claude.</b>
      <template v-if="local">
        <span>Run <code>claude setup-token</code> in a terminal, and paste the token it prints.</span>
        <form class="tok" @submit.prevent="signIn">
          <Input v-model="token" type="password" aria-label="Claude token" placeholder="sk-ant-oat…" autocomplete="off" />
          <Button type="submit" size="sm" :disabled="busy || !token.trim()">Sign in</Button>
        </form>
        <span v-if="saved && !error" class="mut">Saved. The queued work starts in a few seconds.</span>
        <span v-if="error" class="err">{{ error }}</span>
      </template>
      <span v-else>The server's harness.yaml needs claude_code_oauth_token under secrets.</span>
    </div>
    <div v-if="needs.includes('codex')" class="need">
      <b>Sign in to ChatGPT for Codex.</b>
      <span>The server's harness.yaml needs codex_auth under secrets: the auth.json that <code>codex login</code> writes.</span>
    </div>
    <div v-for="n in needs.filter((x) => !['docker', 'podman', 'claude-code', 'codex'].includes(x))" :key="n" class="need">
      <b>{{ n }} needs signing in</b> <span>on the server, in its harness.yaml.</span>
    </div>
  </div>
</template>

<style scoped>
.needs {
  display: flex;
  flex-direction: column;
  gap: calc(var(--spacing) * 2);
  padding: calc(var(--spacing) * 2) calc(var(--spacing) * 4);
  background: var(--card);
  border-bottom: 1px solid var(--border);
  font-size: var(--text-small);
}
.need {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: calc(var(--spacing) * 2);
}
.tok {
  display: flex;
  gap: calc(var(--spacing) * 2);
}
.tok :deep(input) {
  width: 260px;
}
code {
  font: var(--text-caption) / 1.4 ui-monospace, SFMono-Regular, Menlo, monospace;
  background: var(--secondary);
  border-radius: 4px;
  padding: 0 calc(var(--spacing) * 1);
}
.mut {
  color: var(--muted-foreground);
}
.err {
  color: var(--destructive);
}
</style>
