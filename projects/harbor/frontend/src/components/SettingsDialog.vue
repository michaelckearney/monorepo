<script setup lang="ts">
import { Bot, KeyRound, Plug } from "lucide-vue-next";
import Settings from "@ui/components/Settings.vue";
import Logins from "./Logins.vue";
import MCPSettings from "./MCPSettings.vue";
import ProviderSettings from "./ProviderSettings.vue";

// Harbor's Settings: the framework's, with Harbor's own sections before its
// Appearance and Connections. hidden keeps it closed while something else
// must be on top, such as a sign-in's live view, and it comes back as it was
// after.
defineProps<{ hidden?: boolean }>();

const sections = [
  { value: "providers", label: "Providers", icon: Bot },
  { value: "logins", label: "Logins & passkeys", icon: KeyRound },
  { value: "mcp", label: "MCP", icon: Plug },
];
</script>

<template>
  <Settings :sections="sections" :hidden="hidden">
    <template #providers><ProviderSettings /></template>
    <template #logins><Logins /></template>
    <template #mcp><MCPSettings /></template>
  </Settings>
</template>
