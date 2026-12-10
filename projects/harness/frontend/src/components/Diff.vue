<script setup lang="ts">
// What a commit or pull request changes, file by file: each file's added
// and removed lines, and its diff, shown when you open the file.
import { ref } from "vue";

defineProps<{ files: { Path: string; Status: string; Additions: number; Deletions: number; Patch: string }[] }>();
const open = ref(new Set<string>());
const toggle = (p: string) => {
  const s = new Set(open.value);
  s.has(p) ? s.delete(p) : s.add(p);
  open.value = s;
};
const kind = (line: string) => (line.startsWith("+") ? "add" : line.startsWith("-") ? "del" : line.startsWith("@@") ? "hunk" : "");
</script>

<template>
  <ul class="diff">
    <li v-for="f in files" :key="f.Path">
      <button class="fh" :aria-expanded="open.has(f.Path)" @click="toggle(f.Path)">
        <span class="path">{{ f.Path }}</span>
        <span class="mut">{{ f.Status }}</span>
        <span class="adds">+{{ f.Additions }}</span> <span class="dels">−{{ f.Deletions }}</span>
      </button>
      <pre v-if="open.has(f.Path)" class="patch"><span v-for="(l, i) in f.Patch.split('\n')" :key="i" :class="kind(l)">{{ l }}
</span></pre>
    </li>
    <li v-if="!files.length" class="mut">No changes.</li>
  </ul>
</template>

<style scoped>
.diff {
  list-style: none;
  margin: 0;
  padding: 0;
  font-size: var(--text-small);
}
.diff li {
  border-bottom: 1px solid var(--border);
}
.fh {
  font: inherit;
  width: 100%;
  display: flex;
  align-items: baseline;
  gap: calc(var(--spacing) * 2);
  background: none;
  border: 0;
  color: inherit;
  padding: calc(var(--spacing) * 1.5) 0;
  cursor: pointer;
  text-align: left;
}
.path {
  flex: 1;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}
.adds {
  color: var(--ci);
}
.dels {
  color: var(--destructive);
}
.mut {
  color: var(--muted-foreground);
}
.patch {
  margin: 0 0 calc(var(--spacing) * 2);
  overflow: auto;
  background: var(--secondary);
  border-radius: 8px;
  padding: calc(var(--spacing) * 2);
  font: var(--text-caption) / 1.5 ui-monospace, SFMono-Regular, Menlo, monospace;
}
.add {
  color: var(--ci);
}
.del {
  color: var(--destructive);
}
.hunk {
  color: var(--muted-foreground);
}
</style>
