<script setup lang="ts">
import type { Download } from "@backend";
import UsageMeter from "@ui/components/UsageMeter.vue";
import { bytes, percent } from "./format";

defineProps<{ download: Download }>();
</script>

<template>
  <div class="grid gap-1 text-small">
    <p v-if="download.problem" class="font-medium text-destructive">{{ download.repair ? "Repair failed" : "Download failed" }}</p>
    <template v-else>
      <span class="font-medium">{{ download.repair ? "Repairing" : "Downloading" }}{{ download.total ? " · " + percent(100 * download.progress / download.total) : "…" }}</span>
      <template v-if="download.total">
        <UsageMeter :label="download.id" :value="download.progress" :max="download.total" />
        <span class="text-muted-foreground tabular-nums">{{ bytes(download.progress) }} of {{ bytes(download.total) }}</span>
      </template>
    </template>
  </div>
</template>
