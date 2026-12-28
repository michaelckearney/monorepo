package backend

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type docker struct{ cache, data string }

func command(ctx context.Context, name string, args ...string) (string, error) {
	output, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	text := strings.TrimSpace(string(output))
	if err != nil {
		return "", fmt.Errorf("%s: %w: %s", name, err, text)
	}
	return text, nil
}

func (d docker) name(id string) string {
	return fmt.Sprintf("models-%x", sha256.Sum256([]byte(d.data+"\x00"+id)))[:31]
}
func (d docker) owner() string { return fmt.Sprintf("models.owner=%x", sha256.Sum256([]byte(d.data))) }

func (d docker) gpu(ctx context.Context) string {
	out, err := command(ctx, "nvidia-smi", "--query-gpu=name,memory.used,memory.total", "--format=csv,noheader")
	if err != nil {
		return "GPU metrics unavailable"
	}
	// GB10 reports no separate VRAM counters. Its CUDA allocations share
	// system RAM with the OS and every other process on the Spark.
	if strings.Contains(out, "[N/A]") {
		data, err := os.ReadFile("/proc/meminfo")
		if err == nil {
			var total, available int64
			for _, line := range strings.Split(string(data), "\n") {
				fmt.Sscanf(line, "MemTotal: %d", &total)
				fmt.Sscanf(line, "MemAvailable: %d", &available)
			}
			if total > 0 {
				return strings.Split(out, ",")[0] + fmt.Sprintf(" · %.1f of %.1f GiB unified memory available", float64(available)/1048576, float64(total)/1048576)
			}
		}
	}
	return out
}

func (d docker) alive(ctx context.Context, id string) bool {
	_, err := d.address(ctx, id)
	return err == nil || !strings.Contains(err.Error(), "No such container")
}
func (d docker) arguments(v Model) ([]string, error) {
	args := []string{"run", "--detach", "--rm", "--init", "--name", d.name(v.ID), "--label", d.owner(), "--label", "models.id=" + v.ID, "--label", "models.revision=" + v.Commit,
		"--gpus", "all", "--ipc=host", "--ulimit", "memlock=-1", "--ulimit", "stack=67108864", "-p", "127.0.0.1::8000",
		"-v", d.cache + ":/root/.cache/huggingface/hub:ro",
		"-e", "HF_HUB_OFFLINE=1", "-e", "TRANSFORMERS_OFFLINE=1", "-e", "VLLM_ENGINE_READY_TIMEOUT_S=3600"}
	var flags []string
	switch v.Profile {
	case "Spark 35B":
		flags = []string{"--trust-remote-code", "--kv-cache-dtype=fp8", "--attention-backend=flashinfer", "--moe-backend=marlin", "--max-num-seqs=8", "--max-num-batched-tokens=8192", "--enable-chunked-prefill", "--async-scheduling", "--enable-prefix-caching", "--load-format=fastsafetensors", "--enable-auto-tool-choice", "--tool-call-parser=qwen3_xml", "--reasoning-parser=qwen3", "--language-model-only"}
	case "Spark Flash":
		args = append(args, "--security-opt", "seccomp=unconfined", "--security-opt", "apparmor=unconfined")
		for _, env := range []string{"PYTORCH_CUDA_ALLOC_CONF=expandable_segments:True", "VLLM_PLE_TABLE_MEMORY=disk", "B12X_DISK_BACKEND=io_uring", "CUTE_DSL_ARCH=sm_121a", "SAFETENSORS_FAST_GPU=1", "VLLM_WORKER_MULTIPROC_METHOD=spawn", "VLLM_SSM_CONV_STATE_LAYOUT=DS", "VLLM_USE_AOT_COMPILE=1", "VLLM_USE_MEGA_AOT_ARTIFACT=1", "VLLM_USE_V2_MODEL_RUNNER=1", "B12X_POLICY_MODE=auto", "VLLM_MXFP8_LM_HEAD=1", "VLLM_B12X_MOE_FP4_LAYER_MAX_INPUT_SCALE=w13", "VLLM_B12X_MOE_FP4_FORCE_A16=1", "B12X_W4A16_A4_PREFILL=1"} {
			args = append(args, "-e", env)
		}
		flags = []string{"--tensor-parallel-size=1", "--pipeline-parallel-size=1", "--dtype=bfloat16", "--kv-cache-dtype=fp8", "--block-size=16", "--load-format=b12x", "--max-num-seqs=8", "--max-num-batched-tokens=4096", "--enable-chunked-prefill", "--enable-prefix-caching", "--mamba-cache-mode=align", `--speculative-config={"method":"mtp","num_speculative_tokens":4}`, "--gdn-decode-kernel=b12x", "--linear-backend=b12x", "--moe-backend=b12x", "--no-enable-flashinfer-autotune", "--mm-encoder-tp-mode=data", "--reasoning-parser=qwen3", "--tool-call-parser=qwen3_xml", "--enable-auto-tool-choice", `--compilation-config={"pass_config":{"fuse_act_quant":true}}`}
	}
	for _, dir := range []string{"vllm", "flashinfer", "triton", "b12x"} {
		path := filepath.Join(d.data, "compile", d.name(v.ID), dir)
		if err := os.MkdirAll(path, 0700); err != nil {
			return nil, err
		}
		target := "/root/.cache/" + dir
		if dir == "triton" {
			target = "/root/.triton"
		}
		args = append(args, "-v", path+":"+target)
	}
	args = append(args, "--entrypoint", "vllm", v.Image, "serve", v.ID, "--revision", v.Commit,
		"--host", "0.0.0.0", "--port", "8000", "--max-model-len", strconv.Itoa(v.Context),
		"--gpu-memory-utilization", strconv.FormatFloat(float64(v.Memory)/100, 'f', 2, 64))
	if v.Quantization != "" {
		args = append(args, "--quantization", v.Quantization)
	}
	return append(args, flags...), nil
}

func (d docker) start(ctx context.Context, v Model) (addr string, err error) {
	args, err := d.arguments(v)
	if err != nil {
		return "", err
	}
	if _, err = command(ctx, "docker", args...); err != nil {
		if ctx.Err() != nil {
			cleanup, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			err = errors.Join(err, d.stop(cleanup, v.ID))
		}
		return "", err
	}
	defer func() {
		if err != nil {
			cleanup, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			logs, _ := command(cleanup, "docker", "logs", "--tail", "12", d.name(v.ID))
			if logs != "" {
				err = fmt.Errorf("%w\n%s", err, logs)
			}
			if stopErr := d.stop(cleanup, v.ID); stopErr != nil {
				err = errors.Join(err, stopErr)
			}
		}
	}()
	addr, err = d.address(ctx, v.ID)
	if err != nil {
		return "", err
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if ready(ctx, addr) {
			return addr, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-ticker.C:
		}
		if _, err := d.address(ctx, v.ID); err != nil {
			return "", fmt.Errorf("vLLM exited: %w", err)
		}
	}
}

func ready(ctx context.Context, addr string) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", addr+"/health", nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}

func (d docker) address(ctx context.Context, id string) (string, error) {
	out, err := command(ctx, "docker", "port", d.name(id), "8000/tcp")
	if err != nil {
		return "", err
	}
	port, err := strconv.Atoi(strings.TrimPrefix(out, "127.0.0.1:"))
	if err != nil || port <= 0 || port > 65535 {
		return "", errors.New("Expected a loopback vLLM port")
	}
	return "http://127.0.0.1:" + strconv.Itoa(port), nil
}

func (d docker) stop(ctx context.Context, id string) error {
	owner, err := command(ctx, "docker", "inspect", "--format", "{{index .Config.Labels \"models.owner\"}}", d.name(id))
	if err != nil && strings.Contains(err.Error(), "No such") {
		return nil
	}
	if err != nil {
		return err
	}
	if "models.owner="+owner != d.owner() {
		return errors.New("Container belongs to a different installation")
	}
	_, err = command(ctx, "docker", "stop", "-t", "30", d.name(id))
	if err != nil && strings.Contains(err.Error(), "No such container") {
		return nil
	}
	return err
}

func (d docker) recover(ctx context.Context, models map[string]*Model) (map[string]string, error) {
	names, err := command(ctx, "docker", "ps", "--filter", "label="+d.owner(), "--format", "{{.Names}}")
	if err != nil {
		return nil, err
	}
	result := map[string]string{}
	for _, name := range strings.Fields(names) {
		output, err := command(ctx, "docker", "inspect", "--format", "{{json .Config.Labels}}", name)
		if err != nil {
			return nil, err
		}
		var labels map[string]string
		if err := json.Unmarshal([]byte(output), &labels); err != nil {
			return nil, err
		}
		id := labels["models.id"]
		if name != d.name(id) {
			continue
		}
		v := models[id]
		addr, err := d.address(ctx, id)
		if v != nil && labels["models.revision"] == v.Commit && err == nil && ready(ctx, addr) {
			result[id] = addr
			continue
		}
		if err := d.stop(ctx, id); err != nil {
			return nil, err
		}
	}
	return result, nil
}
