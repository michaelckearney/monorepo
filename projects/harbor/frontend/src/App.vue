<script setup lang="ts">
import { computed, defineAsyncComponent, watch } from "vue";
import { useLive } from "@desktop";
import { Views } from "@backend";
import { close, devView, open, place } from "./navigation";
import { handOverThemes } from "./themes";
import Sidebar from "./components/Sidebar.vue";
import AgentPanel from "./components/AgentPanel.vue";
import ServicePage from "./components/ServicePage.vue";
import ServicesPage from "./components/ServicesPage.vue";
import DashboardPage from "./components/DashboardPage.vue";
import DocumentEditor from "./components/DocumentEditor.vue";
import SignInBrowser from "./components/SignInBrowser.vue";
import Welcome from "./components/Welcome.vue";
import type { Prompt } from "./prompt";
import { Anchor, Blocks, Bot, FlaskConical, KeyRound, Plug, Wrench } from "lucide-vue-next";
import Frame from "@ui/components/Frame.vue";
import Logins from "./components/Logins.vue";
import MCPSettings from "./components/MCPSettings.vue";
import ProviderSettings from "./components/ProviderSettings.vue";

// Themes kept in Harbor's database before the desktop app kept them go to it.
void handOverThemes();

// What only a dev build has. DESKTOP_MODE is fixed when the app is built, so
// in any other mode this is null and the bundle leaves the components out.
const dev =
  DESKTOP_MODE === "dev"
    ? {
        AgentToolsPage: defineAsyncComponent(() => import("./components/AgentToolsPage.vue")),
        BenchmarksPage: defineAsyncComponent(() => import("./components/BenchmarksPage.vue")),
        ComponentsPage: defineAsyncComponent(() => import("./components/ComponentsPage.vue")),
      }
    : null;

// Harbor's own sections of Settings, before Appearance and Connections.
const sections = [
  { value: "providers", label: "Providers", icon: Bot },
  { value: "logins", label: "Logins & passkeys", icon: KeyRound },
  { value: "mcp", label: "MCP", icon: Plug },
];

// The developer bar: Harbor itself, then each tool for working on Harbor.
const devItems = [
  { value: "harbor", label: "Harbor", icon: Anchor },
  { value: "tools", label: "Tools", icon: Wrench },
  { value: "benchmarks", label: "Benchmarks", icon: FlaskConical },
  { value: "components", label: "Components", icon: Blocks },
];

// A live view of a service's tab, from any page, a tool call, or an agent,
// shows over the page until it ends.
const views = useLive<{ service: string; tab: string; heading: string; browse: number; prompt: string | null }[]>(
  () => Views.LiveView(),
  [],
);
const prompt = computed(() => (views.value[0]?.prompt ? (JSON.parse(views.value[0].prompt) as Prompt) : null));

// With nowhere chosen, as when the window opens or a dashboard is deleted,
// the window shows the dashboard you last opened, or your first.
const dashboards = useLive<{ id: number }[]>(() => Views.Dashboards(), []);
const last = useLive<{ value: string }[]>(() => Views.LastDashboard(), []);
watch(
  [place, dashboards, last],
  () => {
    if (place.value || dashboards.value.length === 0) {
      return;
    }
    const id = Number(last.value[0]?.value);
    open("dashboard", dashboards.value.some((d) => d.id === id) ? id : dashboards.value[0].id);
  },
  { immediate: true },
);
// A dashboard deleted while it shows, here or by the agent, leaves the
// window to show another.
watch(dashboards, (now, before) => {
  const p = place.value;
  if (p?.kind === "dashboard" && before.some((d) => d.id === p.id) && !now.some((d) => d.id === p.id)) {
    close();
  }
});
</script>

<template>
  <!-- Settings belongs to Harbor, not a developer tool, and a sign-in's live view needs you first, so it steps aside for both. -->
  <Frame v-model:dev-view="devView" :sections="sections" :dev="devItems" :settings-hidden="!!views[0] || devView !== 'harbor'">
    <template #providers><ProviderSettings /></template>
    <template #logins><Logins /></template>
    <template #mcp><MCPSettings /></template>
    <main v-if="dev && devView === 'tools'" class="flex min-h-0 flex-1 flex-col overflow-hidden">
      <component :is="dev.AgentToolsPage" />
    </main>
    <main v-if="dev && devView === 'benchmarks'" class="flex min-h-0 flex-1 flex-col overflow-hidden">
      <component :is="dev.BenchmarksPage" />
    </main>
    <main v-if="dev && devView === 'components'" class="flex min-h-0 flex-1 flex-col overflow-hidden">
      <component :is="dev.ComponentsPage" />
    </main>
    <!-- Hidden rather than removed under a developer tool, so an unsaved edit is still there on the way back. -->
    <div v-show="devView === 'harbor'" class="flex min-h-0 flex-1 overflow-hidden">
      <Sidebar />
      <main class="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
        <!-- The key starts each place fresh, so an editor never keeps another document's text. -->
        <template v-if="place">
          <ServicesPage v-if="place.kind === 'services'" />
          <DocumentEditor
            v-else-if="place.editing"
            :key="`edit-${place.kind}-${place.id}`"
            :kind="place.kind"
            :id="place.id"
          />
          <ServicePage v-else-if="place.kind === 'service'" :key="`service-${place.id}`" :id="place.id" />
          <DashboardPage v-else :key="`dashboard-${place.id}`" :id="place.id" />
        </template>
        <Welcome v-else />
      </main>
      <AgentPanel />
    </div>
    <SignInBrowser
      v-if="views[0]"
      :key="views[0].service"
      :service="views[0].service"
      :tab="views[0].tab"
      :heading="views[0].heading"
      :browse="views[0].browse === 1"
      :prompt="prompt"
    />
  </Frame>
</template>
