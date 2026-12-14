<script setup lang="ts">
import { computed, type Component } from "vue";
import { Cable, Palette } from "lucide-vue-next";
import SettingsDialog from "./SettingsDialog.vue";
import AppearanceSettings from "./AppearanceSettings.vue";
import ConnectionsSettings from "./ConnectionsSettings.vue";
import { listenForSettings, settingsOpen } from "../settings";
import { startAppearance } from "../appearance";

// Settings, the framework's, the same in every app: the app's own sections,
// each from the slot named after it, then Appearance and Connections, which
// every app has. It opens from Settings… in the menu and on ⌘, (see
// settings.ts), and an app may open it from its own button with
// openSettings. Mounting it also puts the window in the theme you chose.
// hidden keeps it closed while something else must be on top, and it comes
// back as it was after.
const props = defineProps<{
  sections?: { value: string; label: string; icon: Component; alert?: string }[];
  hidden?: boolean;
}>();

listenForSettings();
void startAppearance();

const all = computed(() => [
  ...(props.sections ?? []),
  { value: "appearance", label: "Appearance", icon: Palette },
  { value: "connections", label: "Connections", icon: Cable },
]);
// "" opens the first section.
const open = computed(() =>
  settingsOpen.value === null ? null : all.value.some((s) => s.value === settingsOpen.value) ? settingsOpen.value : all.value[0].value,
);
</script>

<template>
  <SettingsDialog :sections="all" :open="open" :hidden="hidden" @update:open="(s) => (settingsOpen = s)">
    <template v-for="s in props.sections ?? []" :key="s.value" #[s.value]><slot :name="s.value" /></template>
    <template #appearance><AppearanceSettings /></template>
    <template #connections><ConnectionsSettings /></template>
  </SettingsDialog>
</template>
