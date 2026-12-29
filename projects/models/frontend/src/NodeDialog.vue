<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { Control, type NodeSummary } from "@backend";
import { library } from "./node";
import { Checkbox } from "@ui/components/checkbox";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";
import SSHFields from "@ui/components/SSHFields.vue";
import { Dialog, DialogContent, DialogTitle, DialogFooter } from "@ui/components/dialog";

const props = defineProps<{ local: boolean; node?: NodeSummary }>();
const emit = defineEmits<{ close: []; added: [id: string]; removed: [] }>();
const here = ref(!!props.node && !props.node.host);
const name = ref("");
const ssh = ref({ Host: "", User: "", Port: 22, Key: "" });
const cache = ref("~/.cache/huggingface/hub");
const token = ref("");
const busy = ref(false);
const problem = ref("");
const platform = ref("");
const original = ref("");
const clearToken = ref(false);
const move = ref(false);
const preview = ref("");
const removing = ref(false);
const uninstall = ref(false);
const deleteData = ref(false);
const adopt = computed(() => platform.value.startsWith("Existing agent ·"));
const changed = computed(() => !!props.node && cache.value.trim() !== original.value);
watch(cache, () => { preview.value = ""; move.value = false; });
async function load() {
  if (!props.node) return;
  busy.value = true;
  try {
    const s = await Control.NodeSettings(props.node.id);
    name.value = s.name;
    ssh.value = { Host: s.host, User: s.user, Port: s.port, Key: s.key };
    cache.value = original.value = s.cache;
  } catch (e) { problem.value = String(e); }
  finally { busy.value = false; }
}
load();
watch(ssh, () => { platform.value = ""; problem.value = ""; }, { deep: true });
const settings = computed(() => ({
  name: name.value.trim() || (here.value ? "This machine" : ssh.value.Host),
  host: here.value ? "" : ssh.value.Host.trim(), user: ssh.value.User.trim(), key: ssh.value.Key.trim(),
  port: Number(ssh.value.Port), cache: cache.value.trim(), token: token.value.trim(), adopt: adopt.value, move: move.value, clearToken: clearToken.value,
}));
async function submit() {
  busy.value = true;
  problem.value = "";
  try {
    if (props.node) {
      if (removing.value) {
        await Control.RemoveNode(props.node.id, uninstall.value, uninstall.value && deleteData.value);
        emit("removed");
      } else if (changed.value && !move.value && !preview.value) {
        preview.value = await library(props.node.id).CachePreview(cache.value.trim());
      } else {
        await Control.EditNode(props.node.id, settings.value);
        emit("added", props.node.id);
      }
    } else if (!here.value && !platform.value) platform.value = await Control.Probe(settings.value);
    else emit("added", await Control.AddNode(settings.value));
  } catch (e) { problem.value = String(e); }
  finally { busy.value = false; }
}
</script>

<template>
  <Dialog :open="true" @update:open="o => !o && !busy && emit('close')">
    <DialogContent :aria-describedby="undefined" class="max-h-[90vh] overflow-y-auto">
      <DialogTitle>{{ removing ? "Remove node" : node ? "Edit node" : "Add node" }}</DialogTitle>
      <form class="grid gap-4" @submit.prevent="submit">
        <fieldset :disabled="busy" class="grid gap-3">
          <template v-if="removing && node">
            <p class="break-words">{{ node.name }} · {{ node.enabled }} API routes · {{ node.running }} running · {{ node.downloads }} downloading</p>
            <p v-if="node.problem">The node is unavailable. Its last reported activity may be out of date.</p>
            <p>Removing the node withdraws its API routes. Downloaded models stay on disk.</p>
            <template v-if="node.host">
              <label class="flex items-center gap-2"><Checkbox v-model="uninstall" :disabled="!!node.problem" />Uninstall node agent</label>
              <p v-if="!uninstall" class="text-small text-muted-foreground">The agent and any running workloads stay on the machine. You can reconnect later.</p>
              <template v-else>
                <p class="text-small">Unload models, remove them from the API and finish downloads first.</p>
                <label class="flex items-center gap-2 text-destructive"><Checkbox v-model="deleteData" />Delete configurations, activity and generated files</label>
                <p v-if="!deleteData" class="text-small">The launcher archives node data and removes credentials.</p>
              </template>
            </template>
            <p v-else>Unload models and remove them from the API first. Local configurations are retained.</p>
          </template>
          <template v-else>
          <div v-if="props.local && !node" class="flex gap-2">
            <Button type="button" :variant="here ? 'secondary' : 'outline'" @click="here = true">This machine</Button>
            <Button type="button" :variant="!here ? 'secondary' : 'outline'" @click="here = false">Remote machine</Button>
          </div>
          <label class="grid gap-1">Node name<Input v-model="name" :placeholder="here ? 'This machine' : 'SSH host name'" /></label>
          <template v-if="!here">
            <p class="text-small text-muted-foreground">The Models server connects over SSH. Its user needs a trusted host key and access to Docker on the node.</p>
            <SSHFields v-model="ssh" key-hint="Path on the Models server, or use its SSH agent" />
            <p v-if="platform" class="text-small">{{ platform }}. {{ adopt ? "Connect to this agent and keep its configurations. The active Models server controls API access." : "Models will install a node agent as a user service." }}</p>
          </template>
          <template v-if="here || platform || node">
            <label v-if="!adopt" class="grid gap-1">Hugging Face cache<Input v-model="cache" required /></label>
            <template v-if="changed">
              <label class="flex items-center gap-2"><Checkbox v-model="move" />Move the entire cache to this location</label>
              <p class="text-small text-muted-foreground">{{ move ? "Choose a new directory on the same filesystem." : "The current cache stays on disk. Missing revisions need to be downloaded again." }}</p>
              <p v-if="preview && !move" class="break-words text-small">{{ preview }}</p>
            </template>
            <label class="grid gap-1">Hugging Face read token<Input v-model="token" type="password"  :disabled="clearToken" :placeholder="node || adopt ? 'Leave blank to keep saved token' : 'Optional'" /></label>
            <label v-if="node" class="flex items-center gap-2"><Checkbox v-model="clearToken" :disabled="!!token" />Clear saved token</label>
          </template>
          </template>
        </fieldset>
        <p v-if="problem" role="alert" class="whitespace-pre-wrap break-words text-destructive">{{ problem }}</p>
        <DialogFooter>
          <Button v-if="node && !removing" type="button" :disabled="busy" variant="ghost" class="mr-auto text-destructive" @click="removing = true; problem = ''">Remove node</Button>
          <Button type="button" :disabled="busy" variant="outline" @click="removing ? removing = false : emit('close')">{{ removing ? "Back" : "Cancel" }}</Button>
          <Button type="submit" :variant="removing ? 'destructive' : 'default'" :disabled="busy">{{ busy ? "Working…" : removing ? "Remove node" : node ? changed && !move && !preview ? "Check cache" : "Test and save" : here ? "Add this machine" : adopt ? "Connect to agent" : platform ? "Install agent" : "Check connection" }}</Button>
        </DialogFooter>
      </form>
    </DialogContent>
  </Dialog>
</template>
