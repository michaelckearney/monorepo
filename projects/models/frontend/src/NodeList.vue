<script setup lang="ts">
import { Server, Plus, BookOpen, Layers } from "lucide-vue-next";
import type { NodeSummary, SavedRecipe } from "@backend";
import SidePanel from "@ui/components/SidePanel.vue";
import NavRow from "@ui/components/NavRow.vue";
import IconButton from "@ui/components/IconButton.vue";
import Tip from "@ui/components/Tip.vue";

defineProps<{ nodes: NodeSummary[]; recipes: SavedRecipe[]; current: string; recipe: string }>();
const emit = defineEmits<{ select: [id: string]; recipe: [id: string]; add: []; create: [] }>();
</script>

<template>
  <SidePanel side="left" name="nodes" other="model" :initial="{width: 224, collapsed: false}"
    element="nav" landmark="Models" label="navigation" :icon="Layers" :minimum="180" shortcut="b"
    :alert="nodes.some(n => n.problem) ? 'A node needs attention' : undefined">
    <template #title>Models</template>
    <template #collapsed>
      <Tip v-for="n in nodes" :key="n.id" :label="n.name" side="right">
        <NavRow :selected="n.id === current && !recipe" :aria-label="n.name" @click="emit('select', n.id)">
          <Server class="size-4" />
        </NavRow>
      </Tip>
      <Tip v-for="r in recipes" :key="r.id" :label="r.settings.name" side="right">
        <NavRow :selected="r.id === recipe" :aria-label="r.settings.name" @click="emit('recipe', r.id)">
          <BookOpen class="size-4" />
        </NavRow>
      </Tip>
      <IconButton label="New recipe" @click="emit('create')"><Plus /></IconButton>
    </template>
    <div class="min-h-0 flex-1 overflow-auto p-2">
      <section aria-label="Nodes">
        <div class="flex items-center justify-between px-2 py-1">
          <h2 class="font-semibold">Nodes</h2>
          <IconButton label="Add node" @click="emit('add')"><Plus /></IconButton>
        </div>
        <NavRow v-for="n in nodes" :key="n.id" :selected="n.id === current && !recipe" @click="emit('select', n.id)">
          <Server class="size-4 shrink-0 text-muted-foreground" />
          <span class="min-w-0 flex-1 truncate">{{ n.name }}</span>
          <span v-if="n.problem" class="text-small text-warning">Offline</span>
          <span v-else-if="n.running" class="size-2 rounded-full bg-success" title="Running"><span class="sr-only">Running</span></span>
        </NavRow>
      </section>
      <section aria-label="Recipes" class="mt-4">
        <div class="flex items-center justify-between px-2 py-1">
          <h2 class="font-semibold">Recipes</h2>
          <IconButton label="New recipe" @click="emit('create')"><Plus /></IconButton>
        </div>
        <NavRow v-for="r in recipes" :key="r.id" :selected="r.id === recipe" @click="emit('recipe', r.id)">
          <BookOpen class="size-4 shrink-0 text-muted-foreground" />
          <span class="min-w-0 flex-1 truncate" :title="r.settings.id">{{ r.settings.name }}</span>
          <span v-if="nodes.some(n => n.installations?.some(m => m.recipeID === r.id && m.status === 'Running'))"
            class="size-2 rounded-full bg-success" title="Running"><span class="sr-only">Running</span></span>
        </NavRow>
      </section>
    </div>
  </SidePanel>
</template>
