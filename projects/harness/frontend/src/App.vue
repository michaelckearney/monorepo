<script setup lang="ts">
// The app: four pages under one header. Home is what the bots are doing;
// Messaging, Issues and Repository are the built-in platform's, or a link
// to the third party's that the harness uses instead. On this computer,
// before the harness has a repository, the app asks for one.
import { computed, onMounted, ref } from "vue";
import { BookOpen } from "lucide-vue-next";
import { Harness } from "@backend";
import { useLive } from "@desktop";
import type { State } from "./types";
import { href, route, type Page } from "./router";
import Home from "@/pages/Home.vue";
import Messaging from "@/pages/Messaging.vue";
import Issues from "@/pages/Issues.vue";
import Repository from "@/pages/Repository.vue";
import Elsewhere from "@/pages/Elsewhere.vue";
import Setup from "@/pages/Setup.vue";
import Needs from "@/components/Needs.vue";
import Frame from "@ui/components/Frame.vue";

const empty: State = { repo: "", feeds: {}, agents: [], tasks: [], projects: [], started: "", platforms: {}, needs: [] };
const stateError = ref("");
const state = useLive<State>(() => Harness.State(), empty, stateError);
const setup = useLive(() => Harness.Setup(), { local: false, ready: true, problem: "" });
// In dev, the developer bar links to the fixture's story.
const fixture = ref("");
onMounted(async () => (fixture.value = await Harness.Fixture()));
const dev = computed(() => (fixture.value ? [{ label: "The fixture's story", icon: BookOpen, href: fixture.value }] : []));

const pages: { id: Page; name: string; part?: string }[] = [
  { id: "home", name: "Home" },
  { id: "messaging", name: "Messaging", part: "messaging" },
  { id: "issues", name: "Issues", part: "issues" },
  { id: "repository", name: "Repository", part: "git" },
];
const page = computed(() => pages.find((p) => p.id === route.value.page) ?? pages[0]);
const platform = computed(() => (page.value.part ? state.value.platforms?.[page.value.part] : undefined));
const needsSetup = computed(() => setup.value.local && !setup.value.ready);
</script>

<template>
  <Frame :dev="dev">
  <div class="shell">
    <header class="top">
      <h1>Harness</h1>
      <span class="repo">{{ state.repo }}</span>
      <nav v-if="!needsSetup" class="pages" aria-label="Pages">
        <a v-for="p in pages" :key="p.id" :href="href(p.id)" :class="{ on: page.id === p.id }" :aria-current="page.id === p.id ? 'page' : undefined">
          {{ p.name }}
        </a>
      </nav>
      <span v-if="stateError && !needsSetup" class="err">{{ stateError }}</span>
    </header>

    <Setup v-if="needsSetup" :problem="setup.problem" />
    <template v-else>
      <Needs :needs="state.needs ?? []" :local="setup.local" />
      <div class="body">
        <Home v-if="page.id === 'home'" :state="state" />
        <Elsewhere v-else-if="platform && !platform.builtin" :page="page.name" :platform="platform" />
        <Messaging v-else-if="page.id === 'messaging'" :parts="route.parts" />
        <Issues v-else-if="page.id === 'issues'" :parts="route.parts" />
        <Repository v-else-if="page.id === 'repository'" :parts="route.parts" :state="state" />
      </div>
    </template>
  </div>
  </Frame>
</template>

<style scoped>
.shell {
  height: 100%;
  display: flex;
  flex-direction: column;
  background: var(--muted);
  color: var(--foreground);
}
.top {
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 4);
  padding: calc(var(--spacing) * 2) calc(var(--spacing) * 4);
  border-bottom: 1px solid var(--border);
  background: var(--card);
}
.top h1 {
  margin: 0;
  font-size: var(--text-title);
  font-weight: 700;
}
.repo {
  color: var(--muted-foreground);
  font-weight: 600;
}
.pages {
  display: flex;
  gap: calc(var(--spacing) * 1);
}
.pages a {
  font-size: var(--text-small);
  font-weight: 600;
  color: var(--muted-foreground);
  text-decoration: none;
  border-radius: 8px;
  padding: calc(var(--spacing) * 1) calc(var(--spacing) * 2.5);
}
.pages a:hover {
  background: var(--secondary);
}
.pages a.on {
  color: var(--foreground);
  background: var(--secondary);
}
.err {
  color: var(--destructive);
  font-size: var(--text-small);
}
.body {
  flex: 1;
  min-height: 0;
}
</style>
