<script setup lang="ts">
import type { Component } from "vue";
import DevBar, { type DevItem } from "./DevBar.vue";
import Settings from "./Settings.vue";
import UpdateBanner from "./UpdateBanner.vue";

// What is around every app's pages, the same in each: the banner for a new
// version, the developer bar in dev mode, and Settings. The default slot is
// the app's page; a slot named after each of the app's Settings sections
// is that section.
defineProps<{
  /** The app's own sections of Settings, before Appearance and Connections. */
  sections?: { value: string; label: string; icon: Component; alert?: string }[];
  /** Keeps Settings closed while something else must be on top. */
  settingsHidden?: boolean;
  /** The developer bar's views and links, in dev mode. */
  dev?: DevItem[];
}>();
const devView = defineModel<string>("devView");
// Not every app has a dev mode, so DESKTOP_MODE may never be "dev".
const isDev = (DESKTOP_MODE as string) === "dev";
</script>

<template>
  <div class="flex h-full flex-col overflow-hidden">
    <UpdateBanner />
    <DevBar v-if="isDev && dev?.length" v-model="devView" :items="dev" />
    <div class="flex min-h-0 flex-1 flex-col overflow-hidden"><slot /></div>
    <Settings :sections="sections" :hidden="settingsHidden">
      <template v-for="s in sections ?? []" :key="s.value" #[s.value]><slot :name="s.value" /></template>
    </Settings>
  </div>
</template>
