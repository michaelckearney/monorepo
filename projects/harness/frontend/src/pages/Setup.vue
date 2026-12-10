<script setup lang="ts">
// The first launch on this computer: the harness here needs a repository.
// Start a new one, or bring one in from a folder or an address git clones
// from, such as a GitHub URL.
import { ref } from "vue";
import { Harness } from "@backend";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";

defineProps<{ problem: string }>();
const emit = defineEmits<{ done: [] }>();

const how = ref<"new" | "bring">("new");
const name = ref("");
const source = ref("");
const busy = ref(false);
const error = ref("");

async function create() {
  busy.value = true;
  error.value = "";
  try {
    await Harness.Create(name.value, how.value === "bring" ? source.value : "");
    emit("done");
  } catch (e) {
    error.value = String(e instanceof Error ? e.message : e);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <section class="setup">
    <h2>Set up Harness on this computer</h2>
    <p class="mut">The bots work on one repository, kept here with its issues, messages and CI.</p>
    <div class="how" role="radiogroup" aria-label="Repository">
      <label :class="{ on: how === 'new' }"><input v-model="how" type="radio" value="new" /> Start a new repository</label>
      <label :class="{ on: how === 'bring' }"><input v-model="how" type="radio" value="bring" /> Bring one in</label>
    </div>
    <form @submit.prevent="create">
      <template v-if="how === 'bring'">
        <Input v-model="source" aria-label="From" placeholder="A folder, such as ~/code/app, or a URL, such as https://github.com/you/app" autocomplete="off" spellcheck="false" />
        <p class="mut small">It brings every branch and tag. Issues and pull requests stay where they are.</p>
      </template>
      <Input v-model="name" aria-label="Name" :placeholder="how === 'bring' ? 'Name (optional)' : 'Name, such as my-project'" autocomplete="off" spellcheck="false" />
      <Button type="submit" :disabled="busy || (how === 'new' ? !name.trim() : !source.trim())">{{ busy ? "Setting up…" : "Set up" }}</Button>
    </form>
    <p v-if="error || problem" class="err" role="alert">{{ error || problem }}</p>
  </section>
</template>

<style scoped>
.setup {
  max-width: 520px;
  margin: calc(var(--spacing) * 16) auto;
  display: flex;
  flex-direction: column;
  gap: calc(var(--spacing) * 3);
}
h2 {
  margin: 0;
  font-size: var(--text-title);
  font-weight: 650;
}
.mut {
  margin: 0;
  color: var(--muted-foreground);
}
.small {
  font-size: var(--text-small);
}
.how {
  display: flex;
  gap: calc(var(--spacing) * 2);
}
.how label {
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 2);
  border: 1px solid var(--border);
  border-radius: 8px;
  padding: calc(var(--spacing) * 2) calc(var(--spacing) * 3);
  cursor: pointer;
  background: var(--card);
}
.how label.on {
  border-color: var(--ring);
}
form {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: calc(var(--spacing) * 2);
}
form :deep(input:not([type="radio"])) {
  width: 100%;
}
.err {
  margin: 0;
  color: var(--destructive);
  font-size: var(--text-small);
}
</style>
