<script setup lang="ts">
import { ref } from "vue";
import { Harness } from "@backend";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";

// Where the app finds the harness: the address of its REST API, which the
// app keeps once the harness answers there.
const props = defineProps<{ address: string }>();
const emit = defineEmits<{ connected: [address: string]; cancel: [] }>();
const address = ref(props.address);
const error = ref("");
const busy = ref(false);
async function connect() {
  error.value = "";
  busy.value = true;
  try {
    await Harness.SetAddress(address.value);
    emit("connected", await Harness.Address());
  } catch (e) {
    error.value = String(e instanceof Error ? e.message : e);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <form class="connect" @submit.prevent="connect">
    <h2>Which harness?</h2>
    <p>The address the harness's REST API answers at, such as https://my-host.example.</p>
    <Input v-model="address" aria-label="The harness's address" placeholder="https://my-host.example" autofocus />
    <div class="row">
      <Button type="submit" :disabled="busy || !address.trim()">{{ busy ? "Connecting…" : "Connect" }}</Button>
      <Button v-if="props.address" type="button" variant="outline" @click="emit('cancel')">Cancel</Button>
    </div>
    <div v-if="error" class="err">{{ error }}</div>
  </form>
</template>

<style scoped>
.connect {
  margin: 15vh auto 0;
  width: min(480px, 90vw);
  display: flex;
  flex-direction: column;
  gap: calc(var(--spacing) * 3);
  padding: calc(var(--spacing) * 6);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--card);
}
.connect h2 {
  margin: 0;
  font-size: var(--text-title);
}
.connect p {
  margin: 0;
  color: var(--muted-foreground);
}
.row {
  display: flex;
  gap: calc(var(--spacing) * 2);
}
.err {
  color: var(--destructive);
  font-size: var(--text-small);
}
</style>
