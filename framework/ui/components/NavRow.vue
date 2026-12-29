<script setup lang="ts">
defineProps<{ selected?: boolean; href?: string }>();
</script>

<template>
  <component :is="href ? 'a' : 'button'" :href="href" :type="href ? undefined : 'button'" :aria-current="selected ? 'page' : undefined"
    class="flex w-full min-w-0 items-center gap-2 rounded-md px-2 py-1.5 text-left text-sidebar-foreground hover:bg-sidebar-accent focus-visible:outline-2 focus-visible:outline-sidebar-ring"
    :class="selected && 'bg-sidebar-accent font-medium text-sidebar-accent-foreground'">
    <slot />
  </component>
</template>
