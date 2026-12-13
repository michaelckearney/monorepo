<script setup lang="ts">
import { computed } from "vue";
import { Palette, Server } from "lucide-vue-next";
import { useServers } from "@desktop";
import SettingsDialog from "@ui/components/SettingsDialog.vue";
import SettingsPane from "@ui/components/SettingsPane.vue";
import Appearance from "@ui/components/Appearance.vue";
import Servers from "@ui/components/Servers.vue";
import { useLook } from "../look";

// The app's Settings: Appearance, and in the desktop app, its Servers.
// open is the part shown, or null when Settings is closed.
const open = defineModel<string | null>("open", { required: true });

const look = useLook();
const servers = useServers();
const sections = computed(() => [
  { value: "appearance", label: "Appearance", icon: Palette },
  ...(servers.list.value ? [{ value: "servers", label: "Servers", icon: Server }] : []),
]);
</script>

<template>
  <SettingsDialog :sections="sections" :open="open" @update:open="(s) => (open = s)">
    <template #appearance>
      <SettingsPane title="Appearance">
        <Appearance
          :themes="look.themes.value"
          :current="look.current.value"
          :mode="look.mode.value"
          app-name="Harness"
          :save="look.save"
          @mode="look.setMode"
          @use="look.use"
          @remove="look.remove"
        />
      </SettingsPane>
    </template>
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
