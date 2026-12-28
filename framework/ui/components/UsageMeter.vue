<script setup lang="ts">
import { computed } from "vue";
const props = withDefaults(defineProps<{ label: string; value: number; max?: number }>(), { max: 100 });
const percent = computed(() => Math.max(0, Math.min(100, props.value / props.max * 100)));
</script>

<template>
  <div class="h-1.5 overflow-hidden rounded-full bg-muted" role="meter" :aria-label="label"
    :aria-valuenow="value" aria-valuemin="0" :aria-valuemax="max">
    <div class="h-full bg-primary" :style="{ width: percent + '%' }" />
  </div>
</template>
