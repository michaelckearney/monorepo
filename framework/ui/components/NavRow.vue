<script setup lang="ts">
defineProps<{ selected?: boolean }>();
</script>

<template>
  <button type="button" :aria-current="selected ? 'page' : undefined"
    class="flex w-full min-w-0 items-center gap-2 rounded-md px-2 py-1.5 text-left text-sidebar-foreground hover:bg-sidebar-accent"
    :class="selected && 'bg-sidebar-accent font-medium text-sidebar-accent-foreground'">
    <slot />
  </button>
</template>
