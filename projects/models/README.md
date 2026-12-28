# Models

Models manages vLLM and SGLang on Linux hosts. The desktop shows one
connection at a time. The host serves the Vue UI, runs the OpenAI-compatible
gateway, and keeps named configurations in SQLite. Closing the desktop
leaves the remote service running.

## Connections

In the released desktop app, open **Settings → Connections → Manage
servers → Set up over SSH**. Use a verified SSH host with a Linux user
that has systemd user services, lingering, Git and Docker access. Install
the host drivers and Docker device support for the accelerator. NVIDIA
hosts need the NVIDIA container toolkit and nvidia-smi. AMD and Intel
devices use Linux render nodes. CPU and other builds may need a custom
image. Match the image to the machine architecture and driver version.

The shared launcher installs the server as a user service and tunnels
the management UI on port 7430. Set the Hugging Face cache directory,
an unused loopback inference port and, for gated repositories, a read
token. Use a separate port while another gateway is serving clients.

The inference endpoint defaults to http://127.0.0.1:8000/v1 **on the
server**. Clients on other machines need a tunnel. The endpoint accepts
requests from local processes without an API key. The management UI uses
the framework's separate authentication token. Treat access to the UI
as access to Docker on the host. Only use trusted images and models.

## Library

1. **Add model** searches Hugging Face or accepts a repository ID.
   Browse branches, tags and recent commits, or enter a revision.
   **Download** resolves the revision, checks Git or LFS hashes and
   reuses matching blobs in the standard Hub cache. Files are verified
   before saving a manifest in the repository's `.models` directory.
2. **Rescan cache** discovers snapshots added or removed outside Models.
   A scan checks the manifest and file sizes. External snapshots with
   a model definition and weights appear as external caches. **Verify**
   downloads missing files and checks the full contents with the Hub.
   Scans run every minute. A branch download also follows that branch.
   The server checks for changes every six hours and on demand.
3. **Download update** adds a revision alongside the old one. Review
   changed files, copy settings from another revision, and choose
   **Enable** to switch the gateway. Re-enable the earlier configuration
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

**Start** runs the selected configuration privately. The first start can
take up to an hour. The engine builds its caches during launch. **Enable**
publishes the model in /v1/models. **Disable** removes the route.
**Unload** stops the engine while retaining the gateway selection.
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

The server reconnects to healthy containers on restart. Activity records
transitions and failures. Unload models before uninstalling the server.
The shared launcher manages the application and Docker manages detached
model containers.

## Development

Dev mode uses a simulated GPU, local Hub and fake engines. Production
on this Mac opens Connections for a remote Linux host.

```sh
HARNESS_PROJECT="$PWD" go -C ../../framework run ./cmd/desktop run -mode=dev
HARNESS_PROJECT="$PWD" go -C ../../framework run ./cmd/desktop test
HARNESS_PROJECT="$PWD" go -C ../../framework run ./cmd/desktop record start -mode=dev
```
