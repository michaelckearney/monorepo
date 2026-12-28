<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { Control } from "@backend";
import { Button } from "@ui/components/button";
import { Input } from "@ui/components/input";
import SSHFields from "@ui/components/SSHFields.vue";
import { Dialog, DialogContent, DialogTitle, DialogFooter } from "@ui/components/dialog";

const props = defineProps<{ local: boolean }>();
const emit = defineEmits<{ close: []; added: [id: string] }>();
const here = ref(false);
const name = ref("");
const ssh = ref({ Host: "", User: "", Port: 22, Key: "" });
const cache = ref("~/.cache/huggingface/hub");
const token = ref("");
const busy = ref(false);
const problem = ref("");
const platform = ref("");
watch(ssh, () => { platform.value = ""; problem.value = ""; }, { deep: true });
const settings = computed(() => ({
  name: name.value.trim() || (here.value ? "This machine" : ssh.value.Host),
  host: here.value ? "" : ssh.value.Host.trim(), user: ssh.value.User.trim(), key: ssh.value.Key.trim(),
  port: Number(ssh.value.Port), cache: cache.value.trim(), token: token.value.trim(),
}));
async function submit() {
  busy.value = true;
  problem.value = "";
  try {
    if (!here.value && !platform.value) platform.value = await Control.Probe(settings.value);
    else emit("added", await Control.AddNode(settings.value));
  } catch (e) { problem.value = String(e); }
  finally { busy.value = false; }
}
</script>

<template>
  <Dialog :open="true" @update:open="o => !o && !busy && emit('close')">
    <DialogContent :aria-describedby="undefined" class="max-h-[90vh] overflow-y-auto">
      <DialogTitle>Add node</DialogTitle>
      <form class="grid gap-4" @submit.prevent="submit">
        <fieldset :disabled="busy" class="grid gap-3">
          <div v-if="props.local" class="flex gap-2">
            <Button type="button" :variant="here ? 'secondary' : 'outline'" @click="here = true">This machine</Button>
            <Button type="button" :variant="!here ? 'secondary' : 'outline'" @click="here = false">Remote machine</Button>
          </div>
          <label class="grid gap-1">Node name<Input v-model="name" :placeholder="here ? 'This machine' : 'SSH host name'" /></label>
          <template v-if="!here">
            <p class="text-small text-muted-foreground">The Models server connects over SSH. Its user needs a trusted host key and access to Docker on the node.</p>
            <SSHFields v-model="ssh" key-hint="Path on the Models server, or use its SSH agent" />
            <p v-if="platform" class="text-small">Connected · {{ platform }}. Models will install a node agent as a user service.</p>
          </template>
          <template v-if="here || platform">
            <label class="grid gap-1">Hugging Face cache<Input v-model="cache" required /></label>
            <label class="grid gap-1">Hugging Face read token<Input v-model="token" type="password" placeholder="Optional" /></label>
          </template>
        </fieldset>
        <p v-if="problem" role="alert" class="whitespace-pre-wrap break-words text-destructive">{{ problem }}</p>
        <DialogFooter>
          <Button type="button" :disabled="busy" variant="outline" @click="emit('close')">Cancel</Button>
          <Button type="submit" :disabled="busy">{{ busy ? "Working…" : here ? "Add this machine" : platform ? "Install agent" : "Check connection" }}</Button>
        </DialogFooter>
      </form>
    </DialogContent>
  </Dialog>
</template>
