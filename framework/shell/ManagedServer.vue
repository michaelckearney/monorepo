<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from "vue";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";
import { bridge } from "../runtime";

interface SSH { Host: string; User: string; Port: number; Key: string }
interface Field {
  Key: string; Label: string; Group: string; Default: string;
  Options?: string[]; Secret: boolean; Required: boolean; Multiline: boolean;
}
interface Setup {
  Fields: Field[];
  Majors: number[];
  Status: { Major: number; Version: string; State: string; Settings: Record<string,string>; Secrets: string[] };
}
const props = defineProps<{ server: { id: string; name: string; ssh?: SSH } }>();
const emit = defineEmits<{ close: []; done: [] }>();
const ssh = ref<SSH>(props.server.ssh ?? { Host: "", User: "", Port: 22, Key: "" });
const name = ref(props.server.name);
const handoff = ref("");
const setup = ref<Setup>();
const pending = ref("");
const error = ref("");
const settings = ref<Record<string,string>>({});
const secrets = ref<Record<string,string>>({});
const clear = ref<string[]>([]);
const major = ref(0);
const keepData = ref(true);
const groups = computed(() => [...new Set(setup.value?.Fields?.map(f => f.Group) ?? [])]);
const existing = computed(() => !!props.server.id);
const selected = computed(() => setup.value?.Status.Major === major.value);

async function run(op: string) {
  pending.value = op;
  error.value = "";
  try {
    const values = Object.fromEntries(Object.entries(secrets.value).filter(([,v]) => v));
    const result = await bridge<Setup>("manage", {
      op, handoff: handoff.value, id: props.server.id, ssh: ssh.value, name: name.value, major: major.value,
      settings: settings.value, secrets: values, clear: clear.value, keepData: keepData.value,
    });
    if (op === "inspect" || op === "status") {
      setup.value = result;
      major.value = existing.value ? result.Status.Major : result.Majors[0];
      for (const f of result.Fields ?? []) {
        if (!f.Secret) settings.value[f.Key] = result.Status.Settings?.[f.Key] ?? f.Default;
      }
    } else {
      emit("done");
    }
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    pending.value = "";
  }
}
let timer: ReturnType<typeof setInterval> | undefined;
onMounted(() => {
  if (!existing.value) return;
  void run("status");
  timer = setInterval(async () => {
    if (!setup.value || pending.value) return;
    try {
      const { Status } = await bridge<Setup>("manage", { op: "refresh", id: props.server.id });
      if (setup.value) setup.value.Status = Status;
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    }
  }, 15000);
});
onUnmounted(() => clearInterval(timer));
</script>

<template>
  <section class="m-auto grid w-full max-w-lg gap-4">
    <div class="flex items-center justify-between">
      <h1 class="text-title font-semibold">{{ existing ? name : "Set up over SSH" }}</h1>
      <Button variant="outline" :disabled="!!pending" @click="emit('close')">Back</Button>
    </div>
    <p v-if="error" role="alert" class="text-small text-destructive">{{ error }}</p>
    <p v-if="pending" role="status">{{ pending === "install" ? "Installing server…" : "Connecting…" }}</p>
    <form v-if="!setup && !existing" class="grid gap-3" @submit.prevent="run('inspect')">
      <label>Host<Input v-model="ssh.Host" required /></label>
      <label>Username<Input v-model="ssh.User" required /></label>
      <label>Port<Input v-model.number="ssh.Port" type="number" required min="1" max="65535" /></label>
      <label>Identity file<Input v-model="ssh.Key" placeholder="Use SSH agent" /></label>
      <label>Name<Input v-model="name" placeholder="Optional" /></label>
      <Button type="submit" :disabled="!!pending">Check connection</Button>
    </form>
    <Button v-else-if="!setup && !pending" @click="run('status')">Try again</Button>
    <template v-if="setup">
      <p v-if="existing" class="text-small">{{ setup.Status.Version }} {{ setup.Status.State }}</p>
      <label>Server version
        <select v-model="major" class="ml-2 rounded-md border bg-background px-3 py-1">
          <option v-for="v in setup.Majors" :key="v" :value="v">{{ v }}.x</option>
        </select>
      </label>
      <Button v-if="existing && !selected" :disabled="!!pending" @click="run('upgrade')">Change version</Button>
      <label v-if="!existing && setup.Fields?.length">Handoff file<Input v-model="handoff" placeholder="Optional local path" /></label>
      <form class="grid gap-4" @submit.prevent="run(existing ? 'configure' : 'install')">
        <fieldset v-for="group in groups" :key="group" class="grid gap-2 border-t pt-2" :disabled="!!pending">
          <legend class="font-medium">{{ group }}</legend>
          <div v-for="f in setup.Fields.filter(f => f.Group === group)" :key="f.Key" class="grid gap-1">
            <label :for="f.Key">{{ f.Label }}</label>
            <select v-if="f.Options" :id="f.Key" v-model="settings[f.Key]" class="rounded-md border bg-background px-3 py-1">
              <option v-for="v in f.Options" :key="v">{{ v }}</option>
            </select>
            <Input v-else-if="!f.Secret" :id="f.Key" v-model="settings[f.Key]" :required="f.Required" />
            <template v-else>
              <textarea v-if="f.Multiline" :id="f.Key" v-model="secrets[f.Key]" class="rounded-md border bg-background p-2" autocomplete="off" spellcheck="false" />
              <Input v-else :id="f.Key" v-model="secrets[f.Key]" type="password" autocomplete="new-password" />
              <label v-if="setup.Status.Secrets?.includes(f.Key)" class="text-small">
                <input v-model="clear" type="checkbox" :value="f.Key" /> Clear saved value
              </label>
            </template>
          </div>
        </fieldset>
        <Button type="submit" :disabled="!!pending">{{ existing ? "Save settings" : "Install server" }}</Button>
      </form>
      <div v-if="existing" class="grid gap-2 border-t pt-3">
        <label><input v-model="keepData" type="checkbox" /> Keep data on the server</label>
        <Button variant="destructive" :disabled="!!pending" @click="run('uninstall')">Uninstall server</Button>
      </div>
    </template>
  </section>
</template>
