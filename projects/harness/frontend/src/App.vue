<script setup lang="ts">
// The app: four pages in the sidebar. Home is what the bots are doing;
// Messaging, Issues and Repository are the built-in platform's, or a link
// to the third party's that the harness uses instead. On this computer,
// before the harness has a repository, the app asks for one.
import { computed, onMounted, ref } from "vue";
import { BookOpen, GitPullRequest, House, ListChecks, MessagesSquare, SquareKanban } from "lucide-vue-next";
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
import Activity from "@/components/Activity.vue";
import NavRow from "@ui/components/NavRow.vue";
import PageHeader from "@ui/components/PageHeader.vue";
import SidePanel from "@ui/components/SidePanel.vue";
import Tip from "@ui/components/Tip.vue";
import Frame from "@ui/components/Frame.vue";

const empty: State = { repo: "", feeds: {}, agents: [], tasks: [], projects: [], started: "", platforms: {}, needs: [] };
const stateError = ref("");
const state = useLive<State>(() => Harness.State(), empty, stateError);
const setup = useLive(() => Harness.Setup(), { local: false, ready: true, problem: "" });
// In dev, the developer bar links to the fixture's story.
const fixture = ref("");
onMounted(async () => (fixture.value = await Harness.Fixture()));
const dev = computed(() => (fixture.value ? [{ label: "The fixture's story", icon: BookOpen, href: fixture.value }] : []));

const pages: { id: Page; name: string; part?: string; icon: typeof House }[] = [
  { id: "home", name: "Home", icon: House },
  { id: "messaging", name: "Messaging", icon: MessagesSquare, part: "messaging" },
  { id: "issues", name: "Issues", icon: SquareKanban, part: "issues" },
  { id: "repository", name: "Repository", icon: GitPullRequest, part: "git" },
];
const page = computed(() => pages.find((p) => p.id === route.value.page) ?? pages[0]);
const platform = computed(() => (page.value.part ? state.value.platforms?.[page.value.part] : undefined));
const needsSetup = computed(() => setup.value.local && !setup.value.ready);
</script>

<template>
  <Frame :dev="dev">
    <template v-if="needsSetup">
      <PageHeader title="Harness" />
      <Setup :problem="setup.problem" />
    </template>
    <template v-else>
      <Needs :needs="state.needs ?? []" :local="setup.local" />
      <div class="flex min-h-0 flex-1">
        <SidePanel
          side="left"
          name="harness.sidebar"
          :other="page.id === 'home' ? 'harness.details' : undefined"
          :initial="{ width: 290, collapsed: false }"
          element="nav"
          landmark="Pages"
          label="the sidebar"
          :icon="ListChecks"
          :minimum="200"
          shortcut="b"
        >
          <template #title>Harness</template>
          <template #collapsed>
            <Tip v-for="p in pages" :key="p.id" :label="p.name" side="right">
              <NavRow :href="href(p.id)" :selected="page.id === p.id" :aria-label="p.name">
                <component :is="p.icon" class="size-4" />
              </NavRow>
            </Tip>
          </template>
          <div class="flex min-h-0 flex-1 flex-col p-2">
            <NavRow v-for="p in pages" :key="p.id" :href="href(p.id)" :selected="page.id === p.id" class="shrink-0">
              <component :is="p.icon" class="size-4 shrink-0 text-muted-foreground" />{{ p.name }}
            </NavRow>
            <Activity v-if="page.id === 'home'" :state="state" class="overflow-y-auto" />
          </div>
        </SidePanel>

        <div class="flex min-w-0 flex-1 flex-col">
          <p v-if="stateError" role="alert" class="px-page py-2 text-small text-destructive">{{ stateError }}</p>
          <Home v-if="page.id === 'home'" :state="state" />
          <main v-else class="flex min-h-0 flex-1 flex-col">
            <PageHeader :title="page.name" :note="state.repo" />
            <div class="min-h-0 flex-1 overflow-auto">
              <Elsewhere v-if="platform && !platform.builtin" :page="page.name" :platform="platform" />
              <Messaging v-else-if="page.id === 'messaging'" :parts="route.parts" />
              <Issues v-else-if="page.id === 'issues'" :parts="route.parts" />
              <Repository v-else-if="page.id === 'repository'" :parts="route.parts" :state="state" />
            </div>
          </main>
        </div>
      </div>
    </template>
  </Frame>
</template>
