<script setup lang="ts">
import { computed } from "vue";

const props = withDefaults(defineProps<{ label: string; values: (number | null)[]; max?: number; samples?: number }>(), { max: 100 });
const path = computed(() => {
  let next = "M";
  const scale = Math.max(1, (props.samples ?? props.values.length) - 1);
  return props.values.map((value, index) => {
    if (value === null || !Number.isFinite(value)) {
      next = "M";
      return "";
    }
    const point = next + index * 100 / scale + "," + (100 - Math.min(100, Math.max(0, value * 100 / props.max)));
    next = "L";
    return point;
  }).join(" ");
});
</script>

<template>
  <svg class="h-10 w-full text-primary" role="img" :aria-label="label" viewBox="0 0 100 100" preserveAspectRatio="none">
    <path :d="path" fill="none" stroke="currentColor" stroke-width="1.5" vector-effect="non-scaling-stroke" />
  </svg>
</template>
