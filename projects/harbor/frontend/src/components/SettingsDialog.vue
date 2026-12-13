<script setup lang="ts">
import { computed } from "vue";
import { Bot, Cable, KeyRound, Palette, Server } from "lucide-vue-next";
import { useServers } from "@desktop";
import SettingsDialog from "@ui/components/SettingsDialog.vue";
import SettingsPane from "@ui/components/SettingsPane.vue";
import Servers from "@ui/components/Servers.vue";
import { settings, type SettingsSection } from "../navigation";
import Appearance from "./Appearance.vue";
import Connections from "./Connections.vue";
import Logins from "./Logins.vue";
import ProviderSettings from "./ProviderSettings.vue";

// Harbor's Settings. hidden keeps it closed while something else must be on
// top, such as a sign-in's live view, and it comes back as it was after.
// Servers are the desktop app's, so they are here only in it, not in a
// plain browser.
defineProps<{ hidden?: boolean }>();

const servers = useServers();
const sections = computed(() => {
  const list: { value: SettingsSection; label: string; icon: typeof Bot }[] = [
    { value: "providers", label: "Providers", icon: Bot },
    { value: "appearance", label: "Appearance", icon: Palette },
    { value: "logins", label: "Logins & passkeys", icon: KeyRound },
    { value: "connections", label: "Connections", icon: Cable },
  ];
  if (servers.list.value) {
    list.push({ value: "servers", label: "Servers", icon: Server });
  }
  return list;
});
</script>

<template>
  <SettingsDialog :sections="sections" :open="settings" :hidden="hidden" @update:open="(s) => (settings = s as SettingsSection | null)">
    <template #providers><ProviderSettings /></template>
    <template #appearance><Appearance /></template>
    <template #logins><Logins /></template>
    <template #connections><Connections /></template>
    <template #servers>
      <SettingsPane title="Servers">
        <Servers
          :servers="servers.list.value?.servers ?? null"
          :shown="servers.list.value?.shown ?? ''"
          :add="servers.add"
          @switch="servers.switchTo"
          @remove="servers.remove"
        />
      </SettingsPane>
    </template>
  </SettingsDialog>
</template>
