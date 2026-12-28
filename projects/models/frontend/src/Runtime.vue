<script setup lang="ts">
import { computed } from "vue";
import type { Model, State, Usage } from "@backend";
import { Button } from "@ui/components/button";
import { bytes, percent } from "./format";

const props = defineProps<{ state: State; disabled: boolean }>();
const emit = defineEmits<{ inspect: [model: Model]; unload: [model: Model] }>();
const running = computed(() => props.state.models?.filter(m => m.status === "Running") ?? []);
const history = computed(() => props.state.history ?? []);
const latest = computed(() => history.value.at(-1));
const devices = computed(() => props.state.devices?.filter(d => d.vendor !== "CPU") ?? []);
const images = computed(() => [...new Map((props.state.models ?? []).map(m => [m.image, m])).values()]);
const imageTotal = computed(() => images.value.reduce((sum, m) => sum + Math.max(0, m.imageBytes), 0));
const generated = computed(() => props.state.models?.reduce((sum, m) => sum + m.generated, 0) ?? 0);

const byKey = (key: string) => props.state.models?.find(m => m.key === key);
const charts = [
  { label: "CPU", value: (u: Usage) => u.cpu },
  { label: "Peak GPU", value: (u: Usage) => u.gpu },
  { label: "RAM", value: (u: Usage) => u.memoryTotal ? 100 * u.memory / u.memoryTotal : -1 },
  { label: "Disk", value: (u: Usage) => u.diskTotal ? 100 * u.disk / u.diskTotal : -1 },
];
function line(value: (u: Usage) => number) {
  return history.value.map((sample, i) => {
    const v = value(sample);
    return v < 0 ? "" : i + "," + (100 - Math.min(100, v));
  }).join(" ");
}
</script>

<template>
  <section class="min-w-0 flex-1 overflow-auto p-page">
    <div class="flex flex-wrap items-center gap-3">
      <h1 class="flex-1 text-title font-semibold">Runtime</h1>
      <span class="font-mono text-small">{{ state.endpoint }}</span>
      <span>{{ state.queue }} queued</span>
    </div>
    <template v-if="latest">
      <div class="my-4 grid grid-cols-2 gap-5 sm:grid-cols-4">
        <div v-for="c in charts" :key="c.label" class="grid gap-1">
          <div class="flex items-baseline justify-between gap-2">
            <h2 class="text-small text-muted-foreground">{{ c.label }}</h2>
            <span class="font-semibold tabular-nums">{{ percent(c.value(latest)) }}</span>
          </div>
          <svg v-if="history.length > 1 && c.value(latest) >= 0" class="h-10 w-full text-primary" role="img" :aria-label="c.label + ' over the last ten minutes'" viewBox="0 0 120 100" preserveAspectRatio="none">
            <polyline :points="line(c.value)" fill="none" stroke="currentColor" stroke-width="1.5" vector-effect="non-scaling-stroke" />
          </svg>
          <progress v-else-if="c.value(latest) >= 0" class="w-full accent-primary" :value="c.value(latest)" max="100" :aria-label="c.label" />
        </div>
      </div>
      <div class="flex flex-wrap gap-x-6 gap-y-1 text-small">
        <span>RAM {{ bytes(latest.memory) }} / {{ bytes(latest.memoryTotal) }}</span>
        <span>Swap {{ bytes(latest.swap) }} / {{ bytes(latest.swapTotal) }}</span>
        <span>Cache volume {{ bytes(latest.disk) }} / {{ bytes(latest.diskTotal) }}</span>
        <span>Read {{ bytes(latest.read) }}/s · Write {{ bytes(latest.write) }}/s</span>
      </div>
    </template>
    <h2 class="mt-6 mb-2 font-semibold">Devices</h2>
    <div v-for="d in devices" :key="d.id" class="flex flex-wrap items-center gap-4 border-b py-2 text-small">
      <span class="flex-1 font-medium">{{ d.index }} · {{ d.name }}</span>
      <span>{{ percent(d.load) }} load</span>
      <span v-if="d.unified">Unified memory shared with RAM</span>
      <span v-else>{{ bytes(d.used) }} / {{ bytes(d.memory) }}</span>
      <span v-if="d.power >= 0">{{ d.power.toFixed(0) }} W</span>
      <span v-if="d.temperature >= 0">{{ d.temperature.toFixed(0) }} °C</span>
    </div>
    <p v-if="!devices.length" class="text-muted-foreground">CPU only</p>
    <h2 class="mt-6 mb-2 font-semibold">Running models</h2>
    <p v-if="!running.length" class="text-muted-foreground">No models running.</p>
    <div v-for="m in running" :key="m.key" class="flex flex-wrap items-center gap-4 border-b py-3">
      <button class="flex-1 text-left font-medium break-all" @click="emit('inspect',m)">
        {{ m.id }} · {{ m.name }}<span class="block text-small text-muted-foreground">{{ m.engine }} · {{ m.devices }}{{ m.client ? " · " + m.client : "" }}</span>
      </button>
      <span>{{ m.requests }} active</span>
      <span>{{ m.tokens < 0 ? "—" : m.tokens.toFixed(1) }} tokens/s</span>
      <span>KV {{ percent(m.kv * 100) }}</span>
      <span>Last request {{ m.latency ? m.latency + " ms" : "—" }}</span>
      <Button variant="outline" size="sm" :disabled="disabled" @click="emit('unload',m)">Unload</Button>
    </div>
    <h2 class="mt-6 mb-2 font-semibold">Workloads</h2>
    <div class="overflow-x-auto">
      <table class="w-full text-left text-small tabular-nums">
        <thead class="border-b text-muted-foreground">
          <tr><th class="py-2 font-medium">Process or container</th><th>CPU</th><th>RAM</th><th>GPU allocation</th><th>Block read</th><th>Block write</th></tr>
        </thead>
        <tbody>
          <tr v-for="(w,i) in state.workloads" :key="i" class="border-b">
            <td class="py-2">
              <button v-if="byKey(w.key)" class="text-left font-medium" @click="emit('inspect',byKey(w.key)!)">{{ byKey(w.key)?.id }} · {{ byKey(w.key)?.name }}</button>
              <span v-else>{{ w.name }}</span>
            </td>
            <td>{{ percent(w.cpu) }}</td><td>{{ bytes(w.memory) }}</td><td>{{ bytes(w.gpuBytes) }}</td><td>{{ bytes(w.read) }}</td><td>{{ bytes(w.write) }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <p class="mt-2 text-small text-muted-foreground">CPU is a share of the host. Process memory can overlap. Block totals cover each container’s lifetime. A dash means unavailable.</p>
    <h2 class="mt-6 mb-2 font-semibold">Storage</h2>
    <p class="break-all text-small text-muted-foreground">{{ state.cache }}</p>
    <p class="mt-2">{{ bytes(state.cacheBytes) }} across revisions · {{ bytes(generated) }} generated · {{ bytes(imageTotal) }} in configured images</p>
    <p class="mt-1 text-small text-muted-foreground">Revisions share blobs and images share layers. Select a revision in Library for its reclaimable size.</p>
  </section>
</template>
