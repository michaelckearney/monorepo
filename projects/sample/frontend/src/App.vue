<script setup lang="ts">
// The sample's one screen: a to-do list.
import { computed, onMounted, ref } from "vue";
import { X } from "lucide-vue-next";
import { Todos } from "@backend";
import { Button } from "@ui/components/button";
import { Checkbox } from "@ui/components/checkbox";
import { Input } from "@ui/components/input";
import Settings from "@ui/components/Settings.vue";

type Item = { id: number; text: string; done: boolean };

const items = ref<Item[]>([]);
const text = ref("");
const left = computed(() => items.value.filter((item) => !item.done).length);

onMounted(async () => {
  items.value = (await Todos.List()) ?? [];
});

async function add() {
  items.value = (await Todos.Add(text.value)) ?? [];
  text.value = "";
}
async function toggle(id: number) {
  items.value = (await Todos.Toggle(id)) ?? [];
}
async function remove(id: number) {
  items.value = (await Todos.Remove(id)) ?? [];
}
</script>

<template>
  <main class="page">
    <div class="heading">
      <h1>To-do</h1>
      <p v-if="items.length" class="count">· {{ left }} left</p>
    </div>
    <form class="add" @submit.prevent="add">
      <Input v-model="text" aria-label="New item" placeholder="Something to do" />
      <Button type="submit" :disabled="!text.trim()">Add</Button>
    </form>
    <p v-if="!items.length" class="empty">Nothing to do yet. Add something above.</p>
    <ul v-else aria-label="Items">
      <li v-for="item in items" :key="item.id" :class="{ done: item.done }">
        <label>
          <Checkbox :model-value="item.done" @update:model-value="toggle(item.id)" />
          <span>{{ item.text }}</span>
        </label>
        <Button variant="ghost" size="icon" :aria-label="`Remove ${item.text}`" @click="remove(item.id)">
          <X />
        </Button>
      </li>
    </ul>
  </main>
  <Settings />
</template>

<style scoped>
.page {
  max-width: 32rem;
  margin: 0 auto;
  padding: var(--spacing-page);
  display: flex;
  flex-direction: column;
  gap: calc(var(--spacing) * 4);
}
h1 {
  font-size: var(--text-title, 1.25rem);
  font-weight: 600;
}
.heading {
  display: flex;
  align-items: baseline;
  gap: calc(var(--spacing) * 2);
}
.count {
  color: var(--muted-foreground);
}
.add {
  display: flex;
  gap: calc(var(--spacing) * 2);
}
ul {
  display: flex;
  flex-direction: column;
}
li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: var(--spacing-row);
  border-bottom: 1px solid var(--border);
}
label {
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 2);
}
.done span {
  color: var(--muted-foreground);
  text-decoration: line-through;
}
.empty {
  color: var(--muted-foreground);
}
</style>
