<script setup lang="ts">
import Appearance from "./Appearance.vue";
import SettingsPane from "./SettingsPane.vue";
import { current, kept, mode, removeTheme, saveTheme, setMode, themes, useTheme } from "../appearance";

// Settings' Appearance, in every app: the themes and the mode, which the
// desktop app keeps, so they follow you from server to server. In a plain
// browser they last until the page reloads.
</script>

<template>
  <SettingsPane title="Appearance">
    <p v-if="!kept" class="text-small text-muted-foreground">Your themes are kept in the desktop app. Here, they last until you reload.</p>
    <Appearance
      :themes="themes"
      :current="current"
      :mode="mode"
      :save="saveTheme"
      @mode="setMode"
      @use="useTheme"
      @remove="removeTheme"
    />
  </SettingsPane>
</template>
