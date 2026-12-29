# Models

The Models server serves the desktop UI and provides one OpenAI-compatible
API for all its nodes. Nodes own their Hugging Face cache, configurations
and vLLM or SGLang containers. The server owns the node list and the
choice of which configuration serves each model ID.

## Connections

Use **Settings → Connections** to select the server. The desktop starts
the local server on demand and stops it when you switch servers or quit.
For continuous API access, use **Manage servers → Set up over SSH** to
install a server on a Linux machine with systemd user services and
lingering enabled. It can run without a GPU. The desktop connects over
a loopback SSH tunnel on port 7430.

## Nodes

Use **Add node** to register a Linux host with Docker. **This machine**
runs the node inside the Models server. For a remote node, enter the SSH
details as seen by the Models server. It uses OpenSSH with a known host
key, a noninteractive identity or an SSH agent, and no agent forwarding.
The host needs Git, Docker access and lingering. Check the connection,
select the cache directory, and optionally supply a Hugging Face read
token for gated repositories.

The server installs the app's verified launcher as
`desktop-models-node.service` under `~/.models-node/managed`. The agent
uses the Models runtime in node mode, with an independent data directory
and token. The launcher follows the release series, drains active work
and upgrades the runtime. Both control and inference travel through the
server's SSH tunnel to port 7431 on the node's loopback interface.
Downloads and loaded models survive a lost tunnel. Models refreshes
the node on reconnect. A disconnected node cannot serve requests.

**Manage node** edits the registration and tests the new connection.
A blank token keeps the existing value. Cache changes require an idle
node with no published configurations. **Move** renames the entire directory
on the same filesystem to a new path. Switching paths preserves the old
cache and checks for missing revisions. Use a dedicated, writable cache.

**Add node** detects an existing agent and offers to reconnect. One Models
server should manage an agent at a time. The server reconciles API selections
on reconnect. Removing a registration also withdraws its routes. A remote
agent keeps running unless you explicitly uninstall it. Uninstall requires
an idle, unpublished node. The launcher archives its data unless you choose
to delete it. Hugging Face weights stay in the cache.

Install the host drivers and Docker device support for the accelerator.
NVIDIA hosts need the NVIDIA container toolkit and nvidia-smi. AMD and
Intel devices use Linux render nodes. Match the image to the machine
architecture and driver. Use a trusted model and image. Treat management
access as Docker access on each registered node.

An upgrade from 0.2 carries existing configurations and enabled routes
into a local node, retaining its cache path and container ownership.
Use a separate API port while another gateway is serving clients.

## Inference API

The endpoint defaults to http://127.0.0.1:8000/v1 on the Models server.
**Settings → Inference API** lists published models and lets you withdraw a
route even when its node is offline. It changes the port and enables authenticated
network access. Network mode listens on all IPv4 interfaces and requires
a bearer key. Use a trusted network or an encrypted tunnel. Management
uses its own token.

## Models on a node

1. **Download model** searches Hugging Face or accepts a repository ID.
   Browse branches, tags and recent commits, or enter a revision.
   **Download** resolves the revision, checks Git or LFS hashes and
   reuses matching blobs in the standard Hub cache. Files are verified
   before saving a manifest in the repository's `.models` directory.
2. **Maintenance → Rescan cache** discovers snapshots added or removed outside Models.
   A scan checks the manifest and file sizes. External snapshots with
   a model definition and weights appear as external caches. **Verify**
   downloads missing files and checks the full contents with the Hub.
   Scans run every minute. A branch download also follows that branch.
   The server checks for changes every six hours and on demand.
3. **Download update** adds a revision alongside the old one. Review
   changed files, copy settings from another revision, and choose
   **Serve via API** to select a configuration across nodes. Re-enable the earlier configuration
   to roll back. Model IDs stay stable on the gateway.
4. **Keep offline** protects a snapshot against deletion in Models.
   For offline use, verify the snapshot, save the image and test the
   launch while connected. External tools can still remove local files.
   **Delete revision** removes its snapshot and unshared blobs. Saved
   configurations can be reused after downloading that commit again.

## Configurations

Create multiple named configurations for a downloaded revision. Select
the engine and devices, then review the context length, memory target,
quantization and serving policy. Context 0 uses the engine default.
Advanced flags take one `--flag` or `--flag=value` per line. The editor
shows the launch command before saving. Saving resolves image tags to
registry digests and pulls missing images. Use a different tag or digest
to change builds.

**Maintenance → Tracking** lets you follow a branch from a cached revision, stop tracking
or restore a dismissed update. Dismissal applies to one commit. Retry uses
HTTP range requests for partial files when supported. **Repair** checks
hashes and replaces corrupt blobs. Keep the model unloaded and unpublished
during repair.

**Node activity → Engine images** lists saved builds and their configurations. Check a tag
against the registry and edit or duplicate a configuration to use a new
build. Tag resolution requires Docker Buildx. A digest works offline when
already present. Removing an unused image asks Docker to remove that
reference without forcing removal of shared layers.

The editor checks vLLM Recipes for the repository and selected hardware.
SGLang uses a bundled single-node Cookbook catalogue. **Apply** copies
the options into the draft for review. Recommendations target model IDs
and accelerator families. Check compatibility with the actual commit,
driver, device count and image. Unsupported combinations can use manual
settings. Only trusted models should use remote code or relaxed isolation.

To refresh the Cookbook, review the SGLang checkout and update the pinned
revision in `recipes/export.mjs`. Run `node recipes/export.mjs /path/to/sglang`
with Node and Python 3. The exporter reads the upstream deployment selectors
and emits argument arrays. The service never runs upstream JavaScript or
shell commands. See `recipes/LICENSE` for the upstream license.

## Runtime

**Start** starts the engine without publishing it. The first start can
take up to an hour. The engine builds its caches during launch. **Serve via API**
publishes the model in /v1/models. **Remove from API** removes the route.
**Stop** stops the engine while retaining the gateway selection.
Disable and unload before editing or clearing a configuration. **Clear
generated files** deletes its managed compilation directories, retaining
weights and images. Deleting a configuration also removes these directories.

On demand loads a model when requested. Keep loaded reserves its devices
while enabled. Shared allows concurrent models when the configured memory
fractions fit. These engine settings are targets. The gateway queues
switches and waits for active streams before stopping a container.
Requests for a loading model share one startup. The gateway forwards chat,
completions, embeddings, responses, messages, rerank and score requests
when the selected engine supports them.

Runtime samples host resources every five seconds and retains ten minutes
of history. CPU percentages use the whole host. Docker reports container
memory and cumulative block I/O. Linux process memory can overlap.
GPU allocation depends on driver and PID visibility. Unified memory
shares system RAM. Engine metrics depend on the selected build. Image
sizes can include shared layers. Library shows reclaimable snapshot bytes.

The node reconnects to healthy containers on restart. Activity records
transitions and failures. Unload models before uninstalling the server.
The shared launcher manages the application and Docker manages detached
model containers.

## Development

Dev mode uses a simulated GPU, local Hub and fake engines. Production
on this Mac opens the node workspace.

```sh
HARNESS_PROJECT="$PWD" go -C ../../framework run ./cmd/desktop run -mode=dev
HARNESS_PROJECT="$PWD" go -C ../../framework run ./cmd/desktop test
HARNESS_PROJECT="$PWD" go -C ../../framework run ./cmd/desktop record start -mode=dev
```
