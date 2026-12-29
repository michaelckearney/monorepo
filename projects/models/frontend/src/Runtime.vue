<script setup lang="ts">
import { computed, ref } from "vue";
import type { Model, State, Usage, Workload } from "@backend";
import Sparkline from "@ui/components/Sparkline.vue";
import UsageMeter from "@ui/components/UsageMeter.vue";
import Images from "./Images.vue";
import { bytes, percent } from "./format";

const props = defineProps<{ state: State; disabled: boolean }>();
const emit = defineEmits<{ inspect: [model: Model] }>();
const showImages = ref(false);
const largest = computed(() => props.state.workloads?.reduce<Workload | undefined>(
  (top, w) => w.gpuBytes > (top?.gpuBytes ?? 0) ? w : top, undefined));
const history = computed(() => props.state.history ?? []);
const latest = computed(() => history.value.at(-1));
const devices = computed(() => props.state.devices?.filter(d => d.vendor !== "CPU") ?? []);
const images = computed(() => [...new Map((props.state.models ?? []).map(m => [m.image, m])).values()]);
const configs = computed(() => JSON.stringify(props.state.models?.map(m => [m.key, m.name, m.image]).sort()));
const imageTotal = computed(() => images.value.reduce((sum, m) => sum + Math.max(0, m.imageBytes), 0));
const generated = computed(() => props.state.models?.reduce((sum, m) => sum + m.generated, 0) ?? 0);

const byKey = (key: string) => props.state.models?.find(m => m.key === key);
const charts = [
  { label: "CPU", value: (u: Usage) => u.cpu },
  { label: "Peak GPU", value: (u: Usage) => u.gpu },
  { label: "RAM", value: (u: Usage) => u.memoryTotal ? 100 * u.memory / u.memoryTotal : -1 },
  { label: "Disk", value: (u: Usage) => u.diskTotal ? 100 * u.disk / u.diskTotal : -1 },
];

</script>

<template>
  <section v-if="latest" class="border-b pb-4" aria-label="Resource usage">
    <div class="grid grid-cols-2 gap-4 @md:grid-cols-4">
      <div v-for="c in charts" :key="c.label" class="grid gap-1">
        <div class="flex items-baseline justify-between gap-2">
          <h2 class="text-small text-muted-foreground">{{ c.label }}</h2>
          <span class="font-semibold tabular-nums">{{ percent(c.value(latest)) }}</span>
        </div>
        <UsageMeter v-if="c.value(latest) >= 0" :value="c.value(latest)" :label="c.label" />
      </div>
    </div>
  </section>
  <slot />
  <section class="mt-6 min-w-0" aria-label="Node activity">
    <div class="mb-2 flex items-center justify-between">
      <h2 class="text-title font-semibold">Node activity</h2>
      <span v-if="state.queue" class="text-small">{{ state.queue }} queued</span>
    </div>
    <details class="border-b">
      <summary class="cursor-pointer py-3 font-medium">Workloads
        <span v-if="largest" class="float-right max-w-2/3 truncate text-small font-normal text-muted-foreground">
          {{ byKey(largest.key)?.id ?? largest.name }} · {{ bytes(largest.gpuBytes) }} GPU
        </span>
        <span v-else class="float-right text-small font-normal text-muted-foreground">{{ state.workloads?.length ?? 0 }} processes and containers</span>
      </summary>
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
      <p class="my-2 text-small text-muted-foreground">CPU is a share of the host. Process memory can overlap. Block totals cover each container’s lifetime. A dash means unavailable.</p>
    </details>
    <details class="border-b">
      <summary class="cursor-pointer py-3 font-medium">Devices and storage
        <span class="float-right max-w-1/2 truncate text-small font-normal text-muted-foreground">{{ devices.map(d => d.name).join(", ") || "CPU only" }}</span>
      </summary>
      <div v-for="d in devices" :key="d.id" class="flex flex-wrap items-center gap-4 border-b py-2 text-small">
        <span class="flex-1 font-medium">{{ d.index }} · {{ d.name }}</span>
        <span>{{ percent(d.load) }} load</span>
        <span v-if="d.unified">Unified memory shared with RAM</span>
        <span v-else>{{ bytes(d.used) }} / {{ bytes(d.memory) }}</span>
        <span v-if="d.power >= 0">{{ d.power.toFixed(0) }} W</span>
        <span v-if="d.temperature >= 0">{{ d.temperature.toFixed(0) }} °C</span>
      </div>
      <template v-if="latest">
        <div class="my-4 grid grid-cols-2 gap-4 @md:grid-cols-4">
          <div v-for="c in charts" :key="c.label" class="grid gap-1 text-small">
            {{ c.label }} · 10 min
            <Sparkline :label="c.label + ' over the last ten minutes'" :values="history.map(u => c.value(u) < 0 ? null : c.value(u))" :samples="120" />
          </div>
        </div>
        <div class="flex flex-wrap gap-x-6 gap-y-1 text-small">
          <span>RAM {{ bytes(latest.memory) }} / {{ bytes(latest.memoryTotal) }}</span>
          <span>Swap {{ bytes(latest.swap) }} / {{ bytes(latest.swapTotal) }}</span>
          <span>Cache volume {{ bytes(latest.disk) }} / {{ bytes(latest.diskTotal) }}</span>
          <span>Read {{ bytes(latest.read) }}/s · Write {{ bytes(latest.write) }}/s</span>
        </div>
      </template>
      <h3 class="mt-4 mb-2 font-semibold">Storage</h3>
      <p class="break-all text-small text-muted-foreground">{{ state.cache }}</p>
      <p class="mt-2">{{ bytes(state.cacheBytes) }} across revisions · {{ bytes(generated) }} generated · {{ bytes(imageTotal) }} in configured images</p>
      <p class="my-2 text-small text-muted-foreground">Revisions share blobs and images share layers. Select a revision for its reclaimable size.</p>
    </details>
    <details class="border-b" @toggle="showImages = ($event.target as HTMLDetailsElement).open">
      <summary class="cursor-pointer py-3 font-medium">Engine images
        <span class="float-right text-small font-normal text-muted-foreground">{{ images.length }} configured</span>
      </summary>
      <Images v-if="showImages" :node="state.nodeID" :disabled="disabled" :configs="configs" />
    </details>
    <slot name="activity" />
  </section>
</template>
