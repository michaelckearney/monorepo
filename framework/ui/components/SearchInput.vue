<script setup lang="ts">
import { Search } from "lucide-vue-next";
import { Input } from "./input";
defineProps<{ label: string; placeholder?: string }>();
const query = defineModel<string>({ required: true });
</script>

<template>
  <div class="relative min-w-0">
    <Search aria-hidden="true" class="pointer-events-none absolute left-2 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
    <Input v-model="query" type="search" :aria-label="label" :placeholder="placeholder ?? label" class="pl-8" />
  </div>
</template>
