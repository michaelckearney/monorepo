package backend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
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

func overlaps(a, b string) bool {
	for _, id := range strings.Split(a, ",") {
		if slices.Contains(strings.Split(b, ","), id) {
			return true
		}
	}
	return false
}

func (d docker) pin(ctx context.Context, image string) (string, error) {
	if strings.Contains(image, "@sha256:") {
		if _, err := command(ctx, "docker", "image", "inspect", "--format", "{{.Id}}", image); err != nil {
			if _, err := command(ctx, "docker", "pull", image); err != nil {
				return "", err
			}
		}
		return image, nil
	}
	inspect := func() (string, error) {
		out, err := command(ctx, "docker", "image", "inspect", "--format", "{{json .RepoDigests}}", image)
		if err != nil {
			return "", err
		}
		var digests []string
		if err := json.Unmarshal([]byte(out), &digests); err != nil {
			return "", err
		}
		repo := strings.Split(image, ":")[0]
		for _, digest := range digests {
			if strings.HasPrefix(digest, repo+"@sha256:") {
				return digest, nil
			}
		}
		return "", errors.New("Image has no registry digest")
	}
	if pinned, err := inspect(); err == nil {
		return pinned, nil
	}
	if _, err := command(ctx, "docker", "pull", image); err != nil {
		return "", err
	}
	return inspect()
}

func (d docker) generated(key string) string {
	return filepath.Join(d.data, "compile", d.name(key))
}

var flagName = regexp.MustCompile(`^--[a-zA-Z][a-zA-Z0-9_-]*$`)
var envName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)

func (m *Library) Preview(c Config) (string, error) {
	if err := c.validate(); err != nil {
		return "", err
	}
	m.mu.Lock()
	devices := slices.Clone(m.devices)
	m.mu.Unlock()
	d := docker{cache: m.cache, data: m.data}
	args, err := d.arguments(Model{Config: c, Commit: c.Revision}, devices)
	if err != nil {
		return "", err
	}
	for i, arg := range args {
		if strings.ContainsAny(arg, " \t'\"{}[],$<>;|&*()") {
			args[i] = "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
		}
	}
	return "docker " + strings.Join(args, " "), nil
}

func (d docker) arguments(v Model, devices []Device) ([]string, error) {
	args := []string{"run", "--detach", "--rm", "--init", "--name", d.name(v.Key), "--label", d.owner(), "--label", "models.id=" + v.Key, "--label", "models.revision=" + v.Commit,
		"-p", "127.0.0.1::8000", "--ulimit", "memlock=-1", "--ulimit", "stack=67108864",
		"-v", d.cache + ":/root/.cache/huggingface/hub:ro",
		"-e", "HF_HUB_OFFLINE=1", "-e", "TRANSFORMERS_OFFLINE=1"}
	if v.HostIPC {
		args = append(args, "--ipc=host")
	} else {
		args = append(args, "--shm-size=8g")
	}
	if v.Unconfined {
		args = append(args, "--security-opt", "seccomp=unconfined", "--security-opt", "apparmor=unconfined")
	}
	ids := strings.Split(v.Devices, ",")
	seen := map[string]bool{}
	vendor := ""
	var indices []string
	for _, id := range ids {
		if seen[id] {
			return nil, errors.New("Select each device only once")
		}
		seen[id] = true
		index := slices.IndexFunc(devices, func(dev Device) bool { return dev.ID == id })
		if index < 0 {
			return nil, fmt.Errorf("Device %q is unavailable", id)
		}
		dev := devices[index]
		if vendor != "" && vendor != dev.Vendor {
			return nil, errors.New("Choose devices from one vendor")
		}
		vendor = dev.Vendor
		indices = append(indices, dev.Index)
		if dev.Path != "" {
			args = append(args, "--device", dev.Path)
		}
	}
	switch vendor {
	case "NVIDIA":
		selection := "device=" + strings.Join(indices, ",")
		if len(indices) > 1 {
			selection = "\"" + selection + "\""
		}
		args = append(args, "--gpus", selection)
	case "AMD":
		args = append(args, "--device", "/dev/kfd", "--group-add", "video", "-e", "ROCR_VISIBLE_DEVICES="+strings.Join(indices, ","))
	case "Intel":
		args = append(args, "-e", "ZE_AFFINITY_MASK="+strings.Join(indices, ","))
	case "CPU":
		if v.Engine == "SGLang" && !strings.Contains(v.Arguments, "--device=") {
			v.Arguments += "\n--device=cpu"
		}
	default:
		return nil, errors.New("Select a supported device")
	}
	for _, line := range strings.Split(v.Environment, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		name, _, ok := strings.Cut(line, "=")
		if !ok || !envName.MatchString(name) || slices.Contains([]string{"HF_HUB_OFFLINE", "TRANSFORMERS_OFFLINE", "HF_HOME", "HF_HUB_CACHE", "CUDA_VISIBLE_DEVICES", "ROCR_VISIBLE_DEVICES", "ZE_AFFINITY_MASK"}, name) {
			return nil, fmt.Errorf("Invalid or managed variable %q", name)
		}
		args = append(args, "-e", line)
	}
	for _, dir := range []string{"vllm", "sglang", "flashinfer", "triton", "b12x", "torch"} {
		path := filepath.Join(d.generated(v.Key), dir)
		target := "/root/.cache/" + dir
		if dir == "triton" {
			target = "/root/.triton"
		}
		args = append(args, "-v", path+":"+target)
	}
	binary, contextFlag, memoryFlag := "vllm", "--max-model-len", "--gpu-memory-utilization"
	if v.Engine == "SGLang" {
		binary, contextFlag, memoryFlag = "sglang", "--context-length", "--mem-fraction-static"
	}
	if binary == "vllm" && !strings.Contains(v.Environment, "VLLM_ENGINE_READY_TIMEOUT_S=") {
		args = append(args, "-e", "VLLM_ENGINE_READY_TIMEOUT_S=3600")
	}
	args = append(args, "--entrypoint", binary, v.Image, "serve")
	if binary == "sglang" {
		args = append(args, "--enable-metrics", "--model-path")
	}
	args = append(args, v.ID, "--served-model-name", v.ID, "--revision", v.Commit, "--host", "0.0.0.0", "--port", "8000", memoryFlag, strconv.FormatFloat(float64(v.Memory)/100, 'f', 2, 64))
	if v.Context > 0 {
		args = append(args, contextFlag, strconv.Itoa(v.Context))
	}
	if v.Quantization != "" {
		args = append(args, "--quantization", v.Quantization)
	}
	reserved := []string{"--host", "--port", "--model", "--model-path", "--enable-metrics", "--served-model-name", "--revision", "--config", "--quantization", "--max-model-len", "--context-length", "--gpu-memory-utilization", "--mem-fraction-static"}
	for _, line := range strings.Split(v.Arguments, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		flag, _, _ := strings.Cut(line, "=")
		if !flagName.MatchString(flag) || slices.Contains(reserved, flag) {
			return nil, fmt.Errorf("Invalid or managed flag %q. Use one --flag=value per line", flag)
		}
		args = append(args, line)
	}
	return args, nil
}

func (m *Library) clearGenerated(v *Model) error {
	d, ok := m.engine.(docker)
	if ok {
		path := d.generated(v.Key)
		if err := os.RemoveAll(path); err != nil {
			if !os.IsPermission(err) {
				return err
			}
			// Root in an engine image may own nested cache directories. Give
			// ownership back only inside this configuration's managed directory.
			ctx, cancel := context.WithTimeout(m.ctx, 2*time.Minute)
			defer cancel()
			owner := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
			if _, e := command(ctx, "docker", "run", "--rm", "--pull=never", "--network=none", "--entrypoint", "/bin/chown", "-v", path+":/generated", v.Image, "-R", owner, "/generated"); e != nil {
				return errors.Join(err, e)
			}
			if err := os.RemoveAll(path); err != nil {
				return err
			}
		}
	}
	v.Tested = false
	v.Generated = 0
	return m.store(v)
}

func (d docker) alive(ctx context.Context, id string) bool {
	_, err := d.address(ctx, id)
	return err == nil || !strings.Contains(err.Error(), "No such container")
}

// Keep the tail while Docker is running. With --rm the daemon removes
// the logs along with a container that exits before becoming healthy.
type logTail struct{ bytes.Buffer }

func (t *logTail) Write(p []byte) (int, error) {
	n, err := t.Buffer.Write(p)
	if t.Len() > 8192 {
		t.Next(t.Len() - 8192)
	}
	return n, err
}
func (d docker) start(ctx context.Context, v Model) (addr string, err error) {
	devices := detect(ctx)
	args, err := d.arguments(v, devices)
	if err == nil {
		for _, dir := range []string{"vllm", "sglang", "flashinfer", "triton", "b12x", "torch"} {
			if err = os.MkdirAll(filepath.Join(d.generated(v.Key), dir), 0700); err != nil {
				return "", err
			}
		}
	}
	if err != nil {
		return "", err
	}
	if _, err = command(ctx, "docker", args...); err != nil {
		if ctx.Err() != nil {
			cleanup, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			err = errors.Join(err, d.stop(cleanup, v.Key))
		}
		return "", err
	}
	logCtx, endLogs := context.WithCancel(ctx)
	logs := &logTail{}
	follow := exec.CommandContext(logCtx, "docker", "logs", "--follow", "--tail", "40", d.name(v.Key))
	follow.Stdout, follow.Stderr = logs, logs
	started := follow.Start() == nil
	defer func() {
		endLogs()
		if started {
			follow.Wait()
		}
		if err != nil {
			cleanup, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			if logs.Len() > 0 {
				err = fmt.Errorf("%w\n%s", err, logs.String())
			}
			if stopErr := d.stop(cleanup, v.Key); stopErr != nil {
				err = errors.Join(err, stopErr)
			}
		}
	}()
	addr, err = d.address(ctx, v.Key)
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
		if _, err := d.address(ctx, v.Key); err != nil {
			return "", fmt.Errorf("Engine exited: %w", err)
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
		return "", errors.New("Expected a loopback engine port")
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
