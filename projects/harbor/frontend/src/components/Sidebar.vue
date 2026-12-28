<script setup lang="ts">
import { Anchor, LayoutGrid, MessageSquare, Plug, Plus, Settings } from "lucide-vue-next";
import { useLive } from "@desktop";
import { Views } from "@backend";
import { useServices } from "../services";
import { chat, defaultPanels, open, openChat, openServices, openSettings, place, settings } from "../navigation";
import NavRow from "@ui/components/NavRow.vue";
import SidePanel from "@ui/components/SidePanel.vue";
import Tip from "@ui/components/Tip.vue";

// A dashboard is marked when a service it used last time needs you to sign in.
const dashboards = useLive<{ id: number; name: string; needs: number }[]>(() => Views.Dashboards(), []);

// The newest first. A chat is named after its first message.
const chats = useLive<{ id: string; title: string }[]>(() => Views.Chats(), []);
const { needYou } = useServices();

const isOpen = (kind: string, id?: number) =>
  place.value?.kind === kind && (id === undefined || ("id" in place.value && place.value.id === id));

const heading = "flex items-center justify-between px-2 py-1 text-small font-medium text-muted-foreground";
const add = "grid size-5 place-items-center rounded hover:bg-sidebar-accent";
</script>

<template>
  <SidePanel
    side="left"
    name="sidebar"
    other="agent"
    :initial="defaultPanels.sidebar"
    element="nav"
    landmark="Harbor"
    label="the sidebar"
    :icon="Anchor"
    :minimum="180"
    shortcut="b"
    :alert="needYou.length ? 'A service needs you to sign in' : undefined"
  >
    <template #title>Harbor</template>
    <div class="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-2 py-3">
      <section aria-label="Dashboards">
        <header :class="heading">
          <h2>Dashboards</h2>
          <Tip label="New dashboard">
            <button type="button" :class="add" aria-label="New dashboard" @click="open('dashboard', 0)">
              <Plus class="size-3.5" />
            </button>
          </Tip>
        </header>
        <ul>
          <li v-for="d in dashboards" :key="d.id">
            <NavRow :selected="isOpen('dashboard', d.id)" @click="open('dashboard', d.id)">
              <LayoutGrid class="size-4 shrink-0 text-muted-foreground" />
              <span class="min-w-0 flex-1 truncate">{{ d.name }}</span>
              <template v-if="d.needs">
                <span class="size-1.5 shrink-0 rounded-full bg-warning" title="A service it uses needs you to sign in"></span>
                <span class="sr-only">(a service it uses needs you to sign in)</span>
              </template>
            </NavRow>
          </li>
        </ul>
        <p v-if="dashboards.length === 0" class="px-2 py-1 text-muted-foreground">No dashboards yet.</p>
      </section>

      <section aria-label="Chats">
        <header :class="heading">
          <h2>Chats</h2>
          <Tip label="New chat">
            <button type="button" :class="add" aria-label="New chat" @click="openChat()">
              <Plus class="size-3.5" />
            </button>
          </Tip>
        </header>
        <ul>
          <li v-for="c in chats" :key="c.id">
            <NavRow :selected="chat === c.id"
              @click="openChat(c.id)"
            >
              <MessageSquare class="size-4 shrink-0 text-muted-foreground" />
              <span class="min-w-0 flex-1 truncate">{{ c.title || "New chat" }}</span>
            </NavRow>
          </li>
        </ul>
        <p v-if="chats.length === 0" class="px-2 py-1 text-muted-foreground">No chats yet</p>
      </section>
    </div>

    <footer class="grid gap-0.5 border-t p-2">
      <NavRow :selected="isOpen('services')"
        :aria-description="needYou.length ? 'A service needs you to sign in' : undefined"
        @click="openServices()"
      >
        <Plug class="size-4 text-muted-foreground" /><span class="flex-1">Services</span>
        <span v-if="needYou.length" class="size-1.5 shrink-0 rounded-full bg-warning" aria-hidden="true"></span>
      </NavRow>
      <NavRow :selected="!!settings" @click="openSettings()">
        <Settings class="size-4 text-muted-foreground" />Settings
      </NavRow>
    </footer>
  </SidePanel>
</template>
