<script setup lang="ts">
import type { Component } from "vue";

/** A place in the developer bar: a view of the app's, or a link. */
export interface DevItem {
  label: string;
  icon?: Component;
  /** The view it shows, as v-model has it. */
  value?: string;
  /** Where it links to, instead. */
  href?: string;
}

// The developer bar, across the top of the window in dev mode: the app's
// views and links for working on it.
defineProps<{ items: DevItem[] }>();
const view = defineModel<string>();
</script>

<template>
  <nav aria-label="Developer" class="flex shrink-0 items-center gap-1 border-b bg-sidebar px-2 py-1">
    <template v-for="i in items" :key="i.label">
      <a
        v-if="i.href"
        :href="i.href"
        class="flex items-center gap-1.5 rounded-md px-2 py-1 text-small text-sidebar-foreground hover:bg-sidebar-accent"
      >
        <component :is="i.icon" v-if="i.icon" class="size-3.5 text-muted-foreground" />{{ i.label }}
      </a>
      <button
        v-else
        type="button"
        class="flex items-center gap-1.5 rounded-md px-2 py-1 text-small text-sidebar-foreground hover:bg-sidebar-accent"
        :class="view === i.value && 'bg-sidebar-accent font-medium text-sidebar-accent-foreground'"
        :aria-current="view === i.value ? 'page' : undefined"
        @click="view = i.value"
      >
        <component :is="i.icon" v-if="i.icon" class="size-3.5 text-muted-foreground" />{{ i.label }}
      </button>
    </template>
  </nav>
</template>
