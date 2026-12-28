<script setup lang="ts" generic="T extends string | number">
const model = defineModel<T>();
</script>

<template>
  <select v-model="model" class="h-control min-w-0 rounded-md border border-input bg-background px-3 text-body focus-visible:focus-ring">
    <slot />
  </select>
</template>
