<script setup lang="ts">
import { Input } from "./input";
const ssh = defineModel<{ Host: string; User: string; Port: number; Key: string }>({ required: true });
defineProps<{ keyHint?: string }>();
</script>

<template>
  <label class="grid gap-1">Host<Input v-model="ssh.Host" required /></label>
  <label class="grid gap-1">Username<Input v-model="ssh.User" required /></label>
  <label class="grid gap-1">Port<Input v-model.number="ssh.Port" type="number" required min="1" max="65535" /></label>
  <label class="grid gap-1">Identity file<Input v-model="ssh.Key" :placeholder="keyHint ?? 'Use SSH agent'" /></label>
</template>
