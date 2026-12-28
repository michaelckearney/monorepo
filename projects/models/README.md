# Models

Models manages vLLM on Linux GPU hosts. The desktop shows one server at a
time. That server serves the Vue UI, keeps its catalogue in SQLite and
runs the OpenAI-compatible gateway. Closing the desktop leaves the remote
service running.

## Connections

In the released desktop app, open **Settings → Connections → Manage
servers → Set up over SSH**. Use a verified SSH host with a Linux user
that has systemd user services, lingering, Git, Docker access, an NVIDIA
GPU, nvidia-smi and the NVIDIA container toolkit. The shared launcher
installs the server as a user service and tunnels the management UI on
port 7430. Set the Hugging Face cache directory, an unused loopback
inference port and, for gated repositories, a read token.

The inference endpoint defaults to http://127.0.0.1:8000/v1 **on the
server**. Clients on other machines need a tunnel. The endpoint accepts
requests from local processes without an API key. The management UI uses
the framework's separate authentication token. Treat access to the UI
as access to Docker on the host. Only use trusted images and models.

## Library

Use a Hugging Face ID or search by name. **Download** resolves the
revision to a commit, validates file sizes and hashes and reuses matching
files in the standard Hub cache. The server keeps the resolved commit
until you remove the cache. **Prepare** starts vLLM offline, allowing
up to an hour for the first launch. **Enable** publishes the model in
/v1/models. Unloading leaves it available. Disable and unload before
changing its configuration or removing its snapshot. Removal reclaims
blobs unused by other snapshots of that repository.

The standard profile uses a tagged vLLM image. The two Spark profiles
supply model-specific settings. Spark 35B trusts repository code and
Spark Flash relaxes the container's seccomp and AppArmor profiles. Change
the revision or image only after checking compatibility.

On the Spark, first retire the existing gateway through its deployment
configuration before using the same port. Add the two models through
the library. Models uses the same model IDs, cache format and inference
endpoint. It has no migration process.

## Runtime

On demand loads a model when requested. Keep loaded reserves the GPU
until you explicitly unload the model. Shared allows concurrent models
when their configured GPU fractions fit. These fractions are vLLM
settings, not hard memory limits. The runtime shows GPU memory or,
on unified-memory hosts, available system memory.

The gateway queues switches in arrival order and waits for active
streams to finish before stopping a container. Requests for a loading
model share one startup. It forwards chat, completions, embeddings,
responses, messages, rerank and score requests to the running model.
Supported routes depend on the image. The gateway never retries a
partially served request.

The server identifies its containers by installation and model, and
reconnects to healthy ones on restart. Its Activity view records
transitions and failures. Unload models before uninstalling the server.
The shared launcher manages the application, while Docker manages the
detached model containers.

## Development

Use the framework commands from this folder. The dev mode uses a
simulated GPU, local Hub and fake vLLM. Production on this Mac opens
Connections for a remote Linux host.

```sh
HARNESS_PROJECT="$PWD" go -C ../../framework run ./cmd/desktop run -mode=dev
HARNESS_PROJECT="$PWD" go -C ../../framework run ./cmd/desktop test
HARNESS_PROJECT="$PWD" go -C ../../framework run ./cmd/desktop record start -mode=dev
```
