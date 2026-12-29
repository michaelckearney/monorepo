package backend

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Device struct {
	ID          string  `json:"id"`
	Index       string  `json:"index"`
	Name        string  `json:"name"`
	Vendor      string  `json:"vendor"`
	Path        string  `json:"path"`
	Unified     bool    `json:"unified"`
	Memory      int64   `json:"memory"`
	Used        int64   `json:"used"`
	Load        float64 `json:"load"`
	Power       float64 `json:"power"`
	Temperature float64 `json:"temperature"`
}
type Usage struct {
	Time        string  `json:"time"`
	CPU         float64 `json:"cpu"`
	Memory      int64   `json:"memory"`
	MemoryTotal int64   `json:"memoryTotal"`
	Swap        int64   `json:"swap"`
	SwapTotal   int64   `json:"swapTotal"`
	Disk        int64   `json:"disk"`
	DiskTotal   int64   `json:"diskTotal"`
	Read        int64   `json:"read"`
	Write       int64   `json:"write"`
	GPU         float64 `json:"gpu"`
}
type Workload struct {
	Name     string  `json:"name"`
	Key      string  `json:"key"`
	CPU      float64 `json:"cpu"`
	Memory   int64   `json:"memory"`
	GPUBytes int64   `json:"gpuBytes"`
	Read     int64   `json:"read"`
	Write    int64   `json:"write"`
}

func number(s string) float64 {
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return -1
	}
	return n
}
func read(path string) string {
	b, _ := os.ReadFile(path)
	return strings.TrimSpace(string(b))
}
func bytesAt(path string) int64 { return int64(number(read(path))) }

func detect(ctx context.Context) []Device {
	var devices []Device
	out, _ := command(ctx, "nvidia-smi", "--query-gpu=index,name,memory.total,memory.used,utilization.gpu,power.draw,temperature.gpu", "--format=csv,noheader,nounits")
	for _, line := range strings.Split(out, "\n") {
		cols := strings.Split(line, ",")
		if len(cols) != 7 {
			continue
		}
		index := strings.TrimSpace(cols[0])
		d := Device{ID: index, Index: index, Name: strings.TrimSpace(cols[1]), Vendor: "NVIDIA", Memory: int64(number(cols[2])) << 20, Used: int64(number(cols[3])) << 20, Load: number(cols[4]), Power: number(cols[5]), Temperature: number(cols[6])}
		d.Unified = strings.Contains(d.Name, "GB10") || strings.Contains(d.Name, "GB20") || d.Memory < 0 && strings.Contains(d.Name, "Tegra")
		devices = append(devices, d)
	}
	paths, _ := filepath.Glob("/sys/class/drm/renderD*/device")
	counts := map[string]int{}
	for _, path := range paths {
		vendor := map[string]string{"0x1002": "AMD", "0x8086": "Intel"}[read(filepath.Join(path, "vendor"))]
		if vendor == "" {
			continue
		}
		index := strconv.Itoa(counts[vendor])
		counts[vendor]++
		dev := Device{ID: vendor + index, Index: index, Vendor: vendor, Path: "/dev/dri/" + filepath.Base(filepath.Dir(path)), Name: read(filepath.Join(path, "product_name")), Used: bytesAt(filepath.Join(path, "mem_info_vram_used")), Memory: bytesAt(filepath.Join(path, "mem_info_vram_total")), Load: number(read(filepath.Join(path, "gpu_busy_percent"))), Temperature: -1, Power: -1}
		if dev.Name == "" {
			dev.Name = vendor + " " + read(filepath.Join(path, "device"))
		}
		hw, _ := filepath.Glob(filepath.Join(path, "hwmon/hwmon*"))
		if len(hw) > 0 {
			if p := number(read(filepath.Join(hw[0], "power1_average"))); p >= 0 {
				dev.Power = p / 1e6
			}
			if t := number(read(filepath.Join(hw[0], "temp1_input"))); t >= 0 {
				dev.Temperature = t / 1000
			}
		}
		devices = append(devices, dev)
	}
	cpu := runtime.GOARCH
	for _, line := range strings.Split(read("/proc/cpuinfo"), "\n") {
		if strings.HasPrefix(line, "model name") {
			_, value, _ := strings.Cut(line, ":")
			cpu = strings.TrimSpace(value)
			break
		}
	}
	return append(devices, Device{ID: "cpu", Vendor: "CPU", Name: cpu, Load: -1, Memory: -1, Used: -1, Power: -1, Temperature: -1})
}

type counters struct {
	ticks, idle, read, write int64
	at                       time.Time
}

func hostUsage(ctx context.Context, cache string, devices []Device, last *counters) Usage {
	now := time.Now()
	u := Usage{Time: now.Format("15:04:05"), CPU: -1, GPU: -1, Read: -1, Write: -1}
	var c counters
	c.at = now
	lines := strings.Split(read("/proc/stat"), "\n")
	fields := strings.Fields(lines[0])
	if len(fields) >= 9 {
		for _, value := range fields[1:9] {
			c.ticks += int64(number(value))
		}
		c.idle = int64(number(fields[4]) + number(fields[5]))
		if c.ticks > last.ticks && last.ticks > 0 {
			u.CPU = 100 * (1 - float64(c.idle-last.idle)/float64(c.ticks-last.ticks))
		}
	}
	mem := map[string]int64{}
	for _, line := range strings.Split(read("/proc/meminfo"), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 {
			mem[f[0]] = int64(number(f[1])) * 1024
		}
	}
	u.MemoryTotal = mem["MemTotal:"]
	u.Memory = u.MemoryTotal - mem["MemAvailable:"]
	u.SwapTotal = mem["SwapTotal:"]
	u.Swap = u.SwapTotal - mem["SwapFree:"]
	out, _ := command(ctx, "df", "-Pk", cache)
	rows := strings.Split(out, "\n")
	f := strings.Fields(rows[len(rows)-1])
	if len(f) >= 4 {
		u.DiskTotal = int64(number(f[1])) * 1024
		u.Disk = int64(number(f[2])) * 1024
	}
	for _, line := range strings.Split(read("/proc/diskstats"), "\n") {
		f := strings.Fields(line)
		if len(f) < 10 || strings.HasPrefix(f[2], "loop") {
			continue
		}
		if _, err := os.Stat("/sys/block/" + f[2]); err != nil {
			continue
		}
		c.read += int64(number(f[5])) * 512
		c.write += int64(number(f[9])) * 512
	}
	if !last.at.IsZero() {
		delta := now.Sub(last.at).Seconds()
		u.Read = int64(float64(c.read-last.read) / delta)
		u.Write = int64(float64(c.write-last.write) / delta)
	}
	*last = c
	for _, d := range devices {
		if d.Load > u.GPU {
			u.GPU = d.Load
		}
	}
	return u
}

func parseSize(s string) int64 {
	for suffix, multiplier := range map[string]float64{"GiB": 1 << 30, "MiB": 1 << 20, "KiB": 1024, "GB": 1e9, "MB": 1e6, "kB": 1e3, "B": 1} {
		if strings.HasSuffix(s, suffix) {
			n := number(strings.TrimSuffix(s, suffix))
			if n >= 0 {
				return int64(n * multiplier)
			}
		}
	}
	return -1
}
func (d docker) usage(ctx context.Context, keys map[string]string, host Usage, previous map[string]counters) []Workload {
	out, _ := command(ctx, "docker", "stats", "--no-stream", "--format", "{{.ID}}|{{.Name}}|{{.CPUPerc}}|{{.MemUsage}}|{{.BlockIO}}")
	var result []Workload
	containers := map[string]int{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "|")
		if len(f) != 5 || len(strings.Fields(f[3])) == 0 {
			continue
		}
		w := Workload{Name: f[1], Key: keys[f[1]], CPU: number(strings.TrimSuffix(f[2], "%")) / float64(runtime.NumCPU()), Memory: parseSize(strings.Fields(f[3])[0]), GPUBytes: -1, Read: -1, Write: -1}
		io := strings.Fields(f[4])
		if len(io) == 3 {
			w.Read = parseSize(io[0])
			w.Write = parseSize(io[2])
		}
		containers[f[0]] = len(result)
		result = append(result, w)
	}
	// NVIDIA reports allocations by host PID, which can be a worker
	// process inside the container rather than its entrypoint.
	gpu, _ := command(ctx, "nvidia-smi", "--query-compute-apps=pid,used_gpu_memory", "--format=csv,noheader,nounits")
	for _, line := range strings.Split(gpu, "\n") {
		fields := strings.Split(line, ",")
		if len(fields) != 2 {
			continue
		}
		pid := strings.TrimSpace(fields[0])
		if _, err := strconv.Atoi(pid); err != nil {
			continue
		}
		memory := int64(number(fields[1])) << 20
		group := read("/proc/" + pid + "/cgroup")
		matched := false
		for container, i := range containers {
			if strings.Contains(group, container) {
				if memory >= 0 {
					result[i].GPUBytes = max(0, result[i].GPUBytes) + memory
				}
				matched = true
				break
			}
		}
		if !matched {
			result = append(result, Workload{Name: read("/proc/"+pid+"/comm") + " · " + pid, GPUBytes: memory, CPU: -1, Memory: -1})
		}
	}
	return processes(result, containers, host, previous)
}

// Docker percentages count a full core as 100%. Host and process
// percentages below use the whole machine. Group the remaining processes
// by executable, excluding container cgroups already included above.
func processes(result []Workload, containers map[string]int, host Usage, previous map[string]counters) []Workload {
	now := time.Now()
	seen := map[string]bool{}
	groups := map[string]*Workload{}
	paths, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, path := range paths {
		root := filepath.Dir(path)
		group := read(root + "/cgroup")
		inContainer := false
		for id := range containers {
			if strings.Contains(group, id) {
				inContainer = true
				break
			}
		}
		if inContainer {
			continue
		}
		stat := read(path)
		end := strings.LastIndex(stat, ")")
		if end < 0 {
			continue
		}
		fields := strings.Fields(stat[end+1:])
		if len(fields) < 22 {
			continue
		}
		name := strings.TrimPrefix(stat[:end], filepath.Base(root)+" (")
		if filepath.Base(root) == strconv.Itoa(os.Getpid()) {
			name = "Models server"
		}
		id := root + ":" + fields[19]
		seen[id] = true
		current := counters{at: now, ticks: int64(number(fields[11]) + number(fields[12]))}
		old := previous[id]
		previous[id] = current
		w := groups[name]
		if w == nil {
			w = &Workload{Name: name, CPU: -1, GPUBytes: -1, Read: -1, Write: -1}
			groups[name] = w
		}
		w.Memory += int64(number(fields[21])) * int64(os.Getpagesize())
		if !old.at.IsZero() && current.ticks >= old.ticks {
			w.CPU = max(0, w.CPU) + float64(current.ticks-old.ticks)/now.Sub(old.at).Seconds()/float64(runtime.NumCPU())
		}
	}
	for id := range previous {
		if !seen[id] {
			delete(previous, id)
		}
	}
	var others []Workload
	for _, w := range groups {
		if w.Memory > 0 || w.CPU > 0 {
			others = append(others, *w)
		}
	}
	sort.Slice(others, func(i, j int) bool {
		return others[i].CPU > others[j].CPU || others[i].CPU == others[j].CPU && others[i].Memory > others[j].Memory
	})
	remainder := Workload{Name: "Other processes", GPUBytes: -1, Read: -1, Write: -1}
	for i, w := range others {
		if i < 8 || w.Name == "Models server" {
			result = append(result, w)
		} else {
			remainder.CPU += max(0, w.CPU)
			remainder.Memory += w.Memory
		}
	}
	if remainder.Memory > 0 {
		result = append(result, remainder)
	}
	unattributed := Workload{Name: "Unattributed", CPU: host.CPU, Memory: host.Memory, GPUBytes: -1, Read: -1, Write: -1}
	for _, w := range result {
		if unattributed.CPU >= 0 {
			unattributed.CPU = max(0, unattributed.CPU-max(0, w.CPU))
		}
		if unattributed.Memory >= 0 {
			unattributed.Memory = max(0, unattributed.Memory-max(0, w.Memory))
		}
	}
	return append(result, unattributed)
}

func runtimeMetrics(ctx context.Context, addr string) (float64, float64) {
	tokens, kv := -1.0, -1.0
	req, err := http.NewRequestWithContext(ctx, "GET", addr+"/metrics", nil)
	if err != nil {
		return tokens, kv
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return tokens, kv
	}
	defer resp.Body.Close()
	scanner := bufio.NewScanner(io.LimitReader(resp.Body, 4<<20))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		name, _, _ := strings.Cut(fields[0], "{")
		switch name {
		case "vllm:kv_cache_usage_perc", "sglang:token_usage":
			kv = max(kv, number(fields[1]))
		case "sglang:gen_throughput":
			tokens = max(tokens, number(fields[1]))
		case "vllm:generation_tokens_total":
			tokens = max(0, tokens) + number(fields[1])
		}
	}
	return tokens, kv
}
func sizeOf(root string) int64 {
	var size int64
	filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil {
				size += info.Size()
			}
		}
		return nil
	})
	return size
}
func (m *Library) monitor() {
	defer m.work.Done()
	d := m.engine.(docker)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	var last counters
	processes := map[string]counters{}
	totals := map[string]float64{}
	times := map[string]time.Time{}
	for {
		ctx, cancel := context.WithTimeout(m.ctx, 4*time.Second)
		devices := detect(ctx)
		m.mu.Lock()
		cache := m.cache
		m.mu.Unlock()
		now := hostUsage(ctx, cache, devices, &last)
		m.mu.Lock()
		keys := map[string]string{}
		running := map[string]string{}
		var configs []Model
		for k, v := range m.models {
			configs = append(configs, *v)
			keys[d.name(k)] = k
		}
		for k, addr := range m.running {
			running[k] = addr
		}
		m.mu.Unlock()
		workloads := d.usage(ctx, keys, now, processes)
		for key, addr := range running {
			alive := d.alive(ctx, key)
			tokens, kv := runtimeMetrics(ctx, addr)
			m.mu.Lock()
			v := m.models[key]
			if v != nil && m.running[key] == addr && !m.switching && m.jobs[key] == nil {
				if !alive && ctx.Err() == nil {
					delete(totals, key)
					delete(times, key)
					delete(m.running, key)
					v.Status = "Unloaded"
					v.Started = ""
					v.Problem = "Engine exited"
					m.record(v.ID, v.Problem)
				} else if alive {
					v.KV = kv
					v.Tokens = tokens
					if v.Engine == "vLLM" && tokens >= 0 {
						v.Tokens = -1
						if old, ok := totals[key]; ok && tokens >= old {
							v.Tokens = (tokens - old) / time.Since(times[key]).Seconds()
						}
						times[key] = time.Now()
						totals[key] = tokens
					}
				}
			}
			m.mu.Unlock()
		}
		for _, v := range configs {
			generated := sizeOf(d.generated(v.Key))
			output, err := command(ctx, "docker", "image", "inspect", "--format", "{{.Size}}", v.Image)
			m.mu.Lock()
			if current := m.models[v.Key]; current != nil && current.Config == v.Config {
				current.Generated = generated
				if ctx.Err() == nil {
					current.ImageLocal = err == nil
					current.ImageBytes = int64(number(output))
				}
			}
			m.mu.Unlock()
		}
		cancel()
		m.mu.Lock()
		m.devices = devices
		m.workloads = workloads
		m.history = append(m.history, now)
		if len(m.history) > 120 {
			m.history = m.history[1:]
		}
		m.notify()
		m.mu.Unlock()
		select {
		case <-m.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
