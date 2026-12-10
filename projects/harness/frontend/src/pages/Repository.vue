<script setup lang="ts">
// The repository on the built-in platform, in five parts, each its own
// address:
//
//   #/repository/code/<branch>/<path>   files and folders on a branch
//   #/repository/commits/<branch>       its newest commits, and each one's diff
//   #/repository/pulls/<n>              pull requests: review, CI, merge
//   #/repository/ci/<run>               CI's runs, and what each printed
//   #/repository/releases               releases, and their files
import { computed, ref, watch } from "vue";
import { ChevronRight, CircleCheck, CircleX, Clock, Download, File as FileIcon, Folder, GitMerge, GitPullRequest, Loader, RotateCw } from "lucide-vue-next";
import { Harness } from "@backend";
import { copyText, saveFile } from "@desktop";
import { Button } from "@ui/components/button";
import { Textarea } from "@ui/components/textarea";
import Markdown from "@ui/components/Markdown.vue";
import Conversation from "@/components/Conversation.vue";
import Diff from "@/components/Diff.vue";
import { image, when } from "@/assets";
import { go, href } from "@/router";
import { usePoll } from "@/poll";
import type { Detail, State } from "@/types";

const props = defineProps<{ parts: string[]; state: State }>();
const tabs = [
  { id: "code", name: "Code" },
  { id: "commits", name: "Commits" },
  { id: "pulls", name: "Pull requests" },
  { id: "ci", name: "CI" },
  { id: "releases", name: "Releases" },
];
const tab = computed(() => (tabs.some((t) => t.id === props.parts[0]) ? props.parts[0] : "code"));
const rest = computed(() => props.parts.slice(1));

const repo = usePoll(() => Harness.Repository(), null as Awaited<ReturnType<typeof Harness.Repository>> | null, 5000);
const branches = computed(() => repo.value.value?.branches ?? []);
const branch = computed(() => (tab.value === "code" || tab.value === "commits" ? rest.value[0] : "") || "main");
const dir = computed(() => (tab.value === "code" ? rest.value.slice(1).join("/") : ""));
const cloneFrom = computed(() => {
  const r = repo.value.value;
  if (!r) return "";
  return r.folder || `${location.origin}/git/${r.name}.git`;
});

// Code: a folder's entries, or a file.
const tree = ref<NonNullable<Awaited<ReturnType<typeof Harness.Tree>>>>([]);
const file = ref<Awaited<ReturnType<typeof Harness.File>> | null>(null);
const codeError = ref("");
async function loadCode() {
  if (tab.value !== "code") return;
  codeError.value = "";
  try {
    tree.value = (await Harness.Tree(branch.value, dir.value)) ?? [];
    file.value = null;
  } catch {
    try {
      file.value = await Harness.File(branch.value, dir.value);
      tree.value = [];
    } catch (e) {
      codeError.value = String(e instanceof Error ? e.message : e);
    }
  }
}
watch(() => [tab.value, branch.value, dir.value].join("|"), loadCode, { immediate: true });
const crumbs = computed(() => {
  const parts = dir.value ? dir.value.split("/") : [];
  return parts.map((p, i) => ({ name: p, path: parts.slice(0, i + 1).join("/") }));
});
const readme = ref("");
watch(
  () => tree.value.map((e) => e.name).join(),
  async () => {
    const r = tree.value.find((e) => !e.dir && /^readme\.md$/i.test(e.name));
    readme.value = r ? (await Harness.File(branch.value, [dir.value, r.name].filter(Boolean).join("/")).catch(() => null))?.text ?? "" : "";
  },
);

// Commits, and the diff of the one you open.
const commits = usePoll(() => (tab.value === "commits" ? Harness.Commits(branch.value) : Promise.resolve([])), [], 5000);
watch(() => tab.value + branch.value, () => commits.reload());
const openCommit = computed(() => (tab.value === "commits" ? rest.value[1] ?? "" : ""));
const commitFiles = ref<NonNullable<Awaited<ReturnType<typeof Harness.Diff>>>>([]);
watch(openCommit, async (sha) => (commitFiles.value = sha ? ((await Harness.Diff(sha).catch(() => [])) ?? []) : []), { immediate: true });

// Pull requests.
const prFilter = ref<"open" | "closed">("open");
const prs = usePoll(() => (tab.value === "pulls" ? Harness.Issues(`is:pr is:${prFilter.value}`) : Promise.resolve([])), [], 2000);
watch(() => tab.value + prFilter.value, () => prs.reload());
const prNumber = computed(() => (tab.value === "pulls" ? Number(rest.value[0] ?? 0) : 0));
const pr = usePoll(() => (prNumber.value ? Harness.Issue(prNumber.value) : Promise.resolve(null as Detail | null)), null as Detail | null, 2000);
watch(prNumber, () => pr.reload());
const review = ref("");
const busy = ref(false);
const prError = ref("");
async function act(f: () => Promise<unknown>) {
  busy.value = true;
  prError.value = "";
  try {
    await f();
    review.value = "";
    await pr.reload();
  } catch (e) {
    prError.value = String(e instanceof Error ? e.message : e);
  } finally {
    busy.value = false;
  }
}
const ciIcon = (s?: string) => (s === "success" ? CircleCheck : s === "failure" ? CircleX : s === "running" ? Loader : Clock);
const ciText = (s?: string) => ({ success: "passed", failure: "failed", running: "running", pending: "waiting to run" })[s ?? ""] ?? "has not run";

// CI.
const runs = usePoll(() => (tab.value === "ci" ? Harness.Runs() : Promise.resolve([])), [], 2000);
watch(tab, () => runs.reload());
const runID = computed(() => (tab.value === "ci" ? Number(rest.value[0] ?? 0) : 0));
const log = usePoll(() => (runID.value ? Harness.RunLog(runID.value) : Promise.resolve("")), "", 1500);
watch(runID, () => log.reload());

async function save(tag: string, name: string) {
  const f = await Harness.SaveAsset(tag, name);
  await saveFile({ id: f.ID, name });
}
const user = (u: string) => (u === "harness" ? "harness[bot]" : u);
</script>

<template>
  <div class="repo">
    <div class="head">
      <nav class="tabs" aria-label="Repository">
        <a v-for="t in tabs" :key="t.id" :href="href('repository', t.id)" :class="{ on: tab === t.id }">{{ t.name }}</a>
      </nav>
      <span v-if="cloneFrom" class="clone">
        <span class="mut">Clone</span>
        <code>git clone {{ cloneFrom }}</code>
        <Button size="xs" variant="ghost" @click="copyText(`git clone ${cloneFrom}`)">Copy</Button>
      </span>
    </div>

    <!-- Code -->
    <section v-if="tab === 'code'" class="pane">
      <div class="crumbs">
        <select :value="branch" class="sel" aria-label="Branch" @change="go('repository', 'code', ($event.target as HTMLSelectElement).value)">
          <option v-for="b in branches" :key="b.name" :value="b.name">{{ b.name }}</option>
        </select>
        <a :href="href('repository', 'code', branch)">{{ repo.value.value?.name }}</a>
        <template v-for="c in crumbs" :key="c.path">
          <ChevronRight :size="13" /><a :href="href('repository', 'code', branch, c.path)">{{ c.name }}</a>
        </template>
      </div>
      <p v-if="codeError" class="err">{{ codeError }}</p>
      <template v-else-if="file">
        <img v-if="file.image" :src="file.image" :alt="file.path" class="img" />
        <pre v-else-if="file.text || file.size === 0" class="code">{{ file.text }}</pre>
        <p v-else class="mut">A binary file of {{ file.size }} bytes.</p>
      </template>
      <template v-else>
        <ul class="entries">
          <li v-for="e in tree" :key="e.name">
            <a :href="href('repository', 'code', branch, [dir, e.name].filter(Boolean).join('/'))">
              <Folder v-if="e.dir" :size="14" class="mut" /><FileIcon v-else :size="14" class="mut" />{{ e.name }}
            </a>
          </li>
        </ul>
        <Markdown v-if="readme" class="readme" :text="readme" :image="image" />
      </template>
    </section>

    <!-- Commits -->
    <section v-else-if="tab === 'commits'" class="pane split">
      <div>
        <select :value="branch" class="sel" aria-label="Branch" @change="go('repository', 'commits', ($event.target as HTMLSelectElement).value)">
          <option v-for="b in branches" :key="b.name" :value="b.name">{{ b.name }}</option>
        </select>
        <ul class="rows">
          <li v-for="c in commits.value.value" :key="c.sha" :class="{ on: c.sha === openCommit }">
            <a :href="href('repository', 'commits', branch, c.sha)">
              <component :is="ciIcon(c.ci)" v-if="c.ci" :size="13" :class="['ci', c.ci]" :title="`CI ${ciText(c.ci)}`" />
              <span class="t">{{ c.subject }}</span>
              <span class="meta"><code>{{ c.sha.slice(0, 7) }}</code> {{ c.author }} · {{ when(c.time) }}</span>
            </a>
          </li>
        </ul>
      </div>
      <div>
        <Diff v-if="openCommit" :files="commitFiles" />
        <p v-else class="mut">Pick a commit to see what it changes.</p>
      </div>
    </section>

    <!-- Pull requests -->
    <section v-else-if="tab === 'pulls'" class="pane split">
      <div>
        <div class="seg">
          <button :class="{ on: prFilter === 'open' }" @click="prFilter = 'open'">Open</button>
          <button :class="{ on: prFilter === 'closed' }" @click="prFilter = 'closed'">Closed</button>
        </div>
        <ul class="rows">
          <li v-for="p in prs.value.value" :key="p.number" :class="{ on: p.number === prNumber }">
            <a :href="href('repository', 'pulls', p.number)">
              <component :is="p.state === 'merged' ? GitMerge : GitPullRequest" :size="13" :class="['ic', p.state, { draft: p.draft }]" />
              <span class="t">{{ p.title }}</span>
              <span class="meta">#{{ p.number }} {{ p.head }} by {{ user(p.user) }} · {{ when(p.updated) }}{{ p.draft ? " · draft" : "" }}</span>
            </a>
          </li>
          <li v-if="!(prs.value.value ?? []).length" class="mut empty">No {{ prFilter }} pull requests.</li>
        </ul>
      </div>
      <div class="scroll">
        <Conversation v-if="pr.value.value" :detail="pr.value.value" @changed="pr.reload(); prs.reload()">
          <section class="sec">
            <h3>Checks</h3>
            <div v-if="pr.value.value.ci" :class="['row', pr.value.value.ci.state]">
              <component :is="ciIcon(pr.value.value.ci.state)" :size="15" /> CI {{ ciText(pr.value.value.ci.state) }}
              <a :href="href('repository', 'ci', pr.value.value.ci.id)">Details</a>
            </div>
            <div v-else class="row mut">CI has not run on this commit yet.</div>
          </section>
          <section class="sec">
            <h3>Files changed <span class="mut">{{ pr.value.value.files?.length ?? 0 }}</span></h3>
            <Diff :files="pr.value.value.files ?? []" />
          </section>
          <section v-if="pr.value.value.state === 'open'" class="sec">
            <h3>Review</h3>
            <Textarea v-model="review" rows="2" placeholder="What to change, if anything" aria-label="Review" />
            <div class="acts">
              <Button size="sm" :disabled="busy" @click="act(() => Harness.Review(prNumber, 'approved', review))">Approve</Button>
              <Button size="sm" variant="outline" :disabled="busy || !review.trim()" @click="act(() => Harness.Review(prNumber, 'changes_requested', review))">Request changes</Button>
              <span class="grow" />
              <Button size="sm" variant="outline" :disabled="busy" @click="act(() => Harness.Merge(prNumber))"><GitMerge :size="13" /> Merge</Button>
            </div>
            <p v-if="prError" class="err">{{ prError }}</p>
          </section>
        </Conversation>
        <p v-else class="mut">Pick a pull request to review it.</p>
      </div>
    </section>

    <!-- CI -->
    <section v-else-if="tab === 'ci'" class="pane split">
      <ul class="rows">
        <li v-for="r in runs.value.value" :key="r.id" :class="{ on: r.id === runID }">
          <a :href="href('repository', 'ci', r.id)">
            <component :is="ciIcon(r.state)" :size="13" :class="['ci', r.state]" />
            <span class="t">{{ r.subject || r.sha.slice(0, 7) }}</span>
            <span class="meta"><code>{{ r.sha.slice(0, 7) }}</code> {{ r.ref === "main" ? "main: tests, then releases" : "tests" }} · {{ ciText(r.state) }} · {{ when(r.started) }}</span>
          </a>
        </li>
        <li v-if="!(runs.value.value ?? []).length" class="mut empty">CI runs on each push to a pull request's branch, and on main.</li>
      </ul>
      <div class="scroll">
        <template v-if="runID">
          <div class="acts">
            <Button size="sm" variant="outline" @click="Harness.Rerun(runID).then(() => runs.reload())"><RotateCw :size="13" /> Run again</Button>
          </div>
          <pre class="code">{{ log.value.value || "Waiting to start…" }}</pre>
        </template>
        <p v-else class="mut">Pick a run to see what it printed.</p>
      </div>
    </section>

    <!-- Releases -->
    <section v-else class="pane">
      <ul class="rels">
        <li v-for="r in repo.value.value?.releases ?? []" :key="r.tag">
          <h3>{{ r.tag }} <span class="mut">{{ when(r.time) }} · <code>{{ r.sha.slice(0, 7) }}</code></span></h3>
          <Markdown class="md" :text="r.notes" />
          <div class="assets">
            <Button v-for="a in r.assets ?? []" :key="a" size="xs" variant="outline" @click="save(r.tag, a)"><Download :size="12" /> {{ a }}</Button>
          </div>
        </li>
        <li v-if="!(repo.value.value?.releases ?? []).length" class="mut empty">
          No releases yet. When CI passes on main, each project with a build command that changed is released.
        </li>
      </ul>
    </section>
  </div>
</template>

<style scoped>
.repo {
  height: 100%;
  display: flex;
  flex-direction: column;
  gap: calc(var(--spacing) * 3);
  padding: calc(var(--spacing) * 3);
}
.head {
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 4);
}
.tabs {
  display: flex;
  gap: calc(var(--spacing) * 1);
}
.tabs a {
  font-size: var(--text-small);
  font-weight: 600;
  color: var(--muted-foreground);
  text-decoration: none;
  border-radius: 8px;
  padding: calc(var(--spacing) * 1) calc(var(--spacing) * 2.5);
}
.tabs a.on {
  color: var(--foreground);
  background: var(--card);
}
.clone {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 2);
  font-size: var(--text-small);
  min-width: 0;
}
.clone code {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.pane {
  flex: 1;
  min-height: 0;
  overflow: auto;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: calc(var(--spacing) * 3) calc(var(--spacing) * 4);
}
.pane.split {
  display: grid;
  grid-template-columns: minmax(300px, 1fr) minmax(400px, 1.4fr);
  gap: calc(var(--spacing) * 4);
  overflow: hidden;
}
.split > * {
  min-height: 0;
  overflow: auto;
}
.scroll {
  overflow: auto;
}
.crumbs {
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 1.5);
  font-size: var(--text-small);
  margin-bottom: calc(var(--spacing) * 3);
}
.crumbs a {
  color: inherit;
}
.sel {
  font: inherit;
  font-size: var(--text-small);
  border: 1px solid var(--border);
  border-radius: 8px;
  padding: calc(var(--spacing) * 1) calc(var(--spacing) * 2);
  background: var(--card);
  color: var(--foreground);
  margin-bottom: calc(var(--spacing) * 2);
}
.entries,
.rows,
.rels {
  list-style: none;
  margin: 0;
  padding: 0;
}
.entries li a {
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 2);
  padding: calc(var(--spacing) * 1.5) calc(var(--spacing) * 1);
  border-bottom: 1px solid var(--border);
  font-size: var(--text-small);
  color: inherit;
  text-decoration: none;
}
.rows li {
  border-bottom: 1px solid var(--border);
}
.rows li.on {
  background: var(--secondary);
}
.rows a {
  display: grid;
  grid-template-columns: 16px 1fr;
  gap: calc(var(--spacing) * 0.5) calc(var(--spacing) * 2);
  padding: calc(var(--spacing) * 2) calc(var(--spacing) * 1);
  font-size: var(--text-small);
  color: inherit;
  text-decoration: none;
}
.rows .t {
  grid-column: 2;
  font-weight: 600;
}
.rows .meta {
  grid-column: 2;
  color: var(--muted-foreground);
  font-size: var(--text-caption);
}
.ci.success,
.row.success,
.ic.open {
  color: var(--ci);
}
.ci.failure,
.row.failure {
  color: var(--destructive);
}
.ic.merged {
  color: var(--impl);
}
.ic.draft,
.ic.closed {
  color: var(--muted-foreground);
}
.code {
  margin: 0;
  white-space: pre-wrap;
  font: var(--text-small) / 1.5 ui-monospace, SFMono-Regular, Menlo, monospace;
}
.img {
  max-width: 100%;
}
.readme {
  margin-top: calc(var(--spacing) * 4);
  font-size: var(--text-small);
}
.seg {
  display: inline-flex;
  border: 1px solid var(--border);
  border-radius: 8px;
  overflow: hidden;
  margin-bottom: calc(var(--spacing) * 2);
}
.seg button {
  font: inherit;
  font-size: var(--text-small);
  background: var(--card);
  color: var(--muted-foreground);
  border: 0;
  padding: calc(var(--spacing) * 1) calc(var(--spacing) * 2.5);
  cursor: pointer;
}
.seg button.on {
  color: var(--foreground);
  background: var(--secondary);
  font-weight: 600;
}
.sec h3,
.rels h3 {
  margin: 0 0 calc(var(--spacing) * 2);
  font-size: var(--text-small);
  font-weight: 650;
}
.row {
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 2);
  font-size: var(--text-small);
}
.acts {
  display: flex;
  align-items: center;
  gap: calc(var(--spacing) * 2);
  margin: calc(var(--spacing) * 2) 0;
}
.grow {
  flex: 1;
}
.rels li {
  border-bottom: 1px solid var(--border);
  padding: calc(var(--spacing) * 3) 0;
}
.assets {
  display: flex;
  flex-wrap: wrap;
  gap: calc(var(--spacing) * 1.5);
  margin-top: calc(var(--spacing) * 2);
}
.md {
  font-size: var(--text-small);
}
code {
  font: var(--text-caption) / 1.4 ui-monospace, SFMono-Regular, Menlo, monospace;
}
.mut {
  color: var(--muted-foreground);
}
.empty {
  padding: calc(var(--spacing) * 3) 0;
  font-size: var(--text-small);
  font-style: italic;
}
.err {
  color: var(--destructive);
  font-size: var(--text-small);
}
</style>
