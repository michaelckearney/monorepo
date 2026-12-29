package backend

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

//go:embed cookbook.json
var cookbookData []byte

type Template struct {
	ID     string `json:"id"`
	Engine string `json:"engine"`
}
type Recipe struct {
	Hardware string `json:"hardware"`
	Source   string `json:"source"`
	Label    string `json:"label"`
	Settings Config `json:"settings"`
}

type launchRecipe struct {
	ID       string            `json:"id"`
	Hardware string            `json:"hardware"`
	Target   string            `json:"target"`
	URL      string            `json:"url"`
	Image    string            `json:"docker_image"`
	Variant  string            `json:"variant"`
	Strategy string            `json:"strategy"`
	Nodes    int               `json:"node_count"`
	Env      map[string]string `json:"env"`
	Argv     []string          `json:"argv"`
}

var cookbook struct {
	Revision string         `json:"revision"`
	Recipes  []launchRecipe `json:"recipes"`
}

func init() {
	if err := json.Unmarshal(cookbookData, &cookbook); err != nil {
		panic(err)
	}
}

// Match accelerator families, including alternate names used by the two
// publishers. A generic or unknown card can still use manual settings.
func supports(target string, device Device) bool {
	name := strings.ToLower(device.Name)
	target = strings.ToLower(target)
	switch target {
	case "rtx-spark", "dgx_spark_gb10":
		return strings.Contains(name, "gb10") || strings.Contains(name, "spark")
	case "hopper":
		return strings.Contains(name, "h100") || strings.Contains(name, "h200")
	case "arc_b", "bmg":
		return device.Vendor == "Intel" && (strings.Contains(name, "arc") || strings.Contains(name, "bmg"))
	case "xeon":
		return device.Vendor == "CPU" && strings.Contains(name, "xeon")
	}
	for _, part := range strings.Split(target, "_") {
		if len(part) >= 4 && strings.Contains(name, part) {
			return true
		}
	}
	return false
}

func fetchRecipe(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", "https://recipes.vllm.ai/"+path, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("vLLM Recipes returned %s", resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
}

func vllmRecipes(ctx context.Context, c Config, device Device) ([]launchRecipe, error) {
	var index struct {
		ID      string `json:"hf_id"`
		Command struct {
			Hardware map[string]string `json:"by_hardware"`
		} `json:"recommended_command"`
	}
	if err := fetchRecipe(ctx, c.ID+".json", &index); err != nil {
		return nil, err
	}
	if index.ID != c.ID {
		return nil, nil
	}
	var result []launchRecipe
	for target := range index.Command.Hardware {
		if !revision.MatchString(target) || device.Name != "" && !supports(target, device) {
			continue
		}
		var r launchRecipe
		if err := fetchRecipe(ctx, c.ID+"/hw/"+target+".json", &r); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		if r.Nodes != 1 || r.Hardware != target {
			continue
		}
		r.ID = c.ID
		r.URL = "https://recipes.vllm.ai/" + c.ID
		result = append(result, r)
	}
	return result, nil
}

type TemplateList struct {
	Items   []Template `json:"items"`
	Problem string     `json:"problem"`
}

func (c *Control) Templates(ctx context.Context) TemplateList {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	var list []Template
	var index []struct {
		ID string `json:"hf_id"`
	}
	err := fetchRecipe(ctx, "models.json", &index)
	seen := map[Template]bool{}
	for _, v := range index {
		if validID(v.ID) {
			seen[Template{v.ID, "vLLM"}] = true
		}
	}
	for _, v := range cookbook.Recipes {
		if validID(v.ID) {
			seen[Template{v.ID, "SGLang"}] = true
		}
	}
	for t := range seen {
		list = append(list, t)
	}
	slices.SortFunc(list, func(a, b Template) int { return strings.Compare(a.ID+a.Engine, b.ID+b.Engine) })
	result := TemplateList{Items: list}
	if err != nil {
		result.Problem = "vLLM Recipes unavailable. Showing SGLang Cookbook."
	}
	return result
}

func (c *Control) Variants(ctx context.Context, template Template) ([]Recipe, error) {
	if !validID(template.ID) {
		return nil, errors.New("Invalid model ID")
	}
	cfg := Config{ID: template.ID, Name: template.ID, Revision: "main", Engine: template.Engine}
	var entries []launchRecipe
	switch template.Engine {
	case "vLLM":
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		var err error
		entries, err = vllmRecipes(ctx, cfg, Device{})
		if err != nil {
			return nil, err
		}
	case "SGLang":
		for _, r := range cookbook.Recipes {
			if r.ID == cfg.ID {
				entries = append(entries, r)
			}
		}
	default:
		return nil, errors.New("Unknown engine")
	}
	var result []Recipe
	for _, r := range entries {
		settings, ok := r.config(cfg, 1024, "")
		if !ok {
			continue
		}
		settings.Hardware = r.Hardware
		settings.Count = 1
		settings, err := c.ParseOptions(settings)
		if err != nil {
			continue
		}
		settings.Count = max(1, settings.Tensor) * max(1, settings.Pipeline)
		if settings.Count > 1024 {
			continue
		}
		if settings.Image == "" {
			if settings.Engine == "vLLM" {
				settings.Image = "vllm/vllm-openai:v0.28.0"
			} else {
				settings.Image = "lmsysorg/sglang:v1.0.1"
			}
		}
		label := strings.TrimSpace(r.Variant + " " + r.Strategy)
		if label == "" {
			label = settings.Arguments
		}
		result = append(result, Recipe{r.Hardware, r.URL, label, settings})
	}
	slices.SortFunc(result, func(a, b Recipe) int { return strings.Compare(a.Hardware+a.Label, b.Hardware+b.Label) })
	return result, nil
}

func (m *Library) Recommend(ctx context.Context, c Config) ([]Recipe, error) {
	if !validID(c.ID) || !digest.MatchString(c.Revision) || len(c.Revision) != 40 {
		return nil, errors.New("Choose a downloaded revision")
	}
	m.mu.Lock()
	devices := slices.Clone(m.devices)
	_, fixture := m.engine.(fixtureEngine)
	m.mu.Unlock()
	ids := strings.Split(c.Devices, ",")
	var selected []Device
	for _, id := range ids {
		i := slices.IndexFunc(devices, func(d Device) bool { return d.ID == id })
		if i < 0 {
			return nil, errors.New("Select available hardware")
		}
		selected = append(selected, devices[i])
	}
	var entries []launchRecipe
	switch c.Engine {
	case "SGLang":
		for _, r := range cookbook.Recipes {
			if r.ID != c.ID {
				continue
			}
			matches := true
			for _, d := range selected {
				matches = matches && supports(r.Target, d)
			}
			if matches {
				entries = append(entries, r)
			}
		}
	case "vLLM":
		if fixture {
			return []Recipe{}, nil
		}
		ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		var err error
		entries, err = vllmRecipes(ctx, c, selected[0])
		if err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("Choose an engine")
	}
	result := []Recipe{}
	for _, r := range entries {
		if c.Engine == "vLLM" && slices.ContainsFunc(selected, func(d Device) bool { return !supports(r.Hardware, d) }) {
			continue
		}
		settings, ok := r.config(c, len(ids), selected[0].Vendor)
		if !ok {
			continue
		}
		if _, err := m.Preview(settings); err != nil {
			continue
		}
		label := strings.TrimSpace(r.Variant + " " + r.Strategy)
		if label == "" {
			label = strings.ReplaceAll(settings.Arguments, "\n", " ")
		}
		result = append(result, Recipe{Hardware: r.Hardware, Source: r.URL, Label: label, Settings: settings})
	}
	return result, nil
}

// Only consume a single engine invocation. Convert the typed options once
// and leave the rest visible in the editor, one argument per line.
func (r launchRecipe) config(c Config, count int, vendor string) (Config, bool) {
	args := r.Argv
	c.Arguments, c.Environment, c.Quantization = "", "", ""
	c.Context, c.Memory = 0, 90
	c.Source = r.URL
	c.Unconfined = false
	c.HostIPC = true
	var env, flags []string
	binary := "vllm"
	if c.Engine == "SGLang" {
		binary = "sglang"
		c.Source += " · " + cookbook.Revision[:12]
		for len(args) > 0 && args[0] != binary {
			if !strings.Contains(args[0], "=") {
				return c, false
			}
			env = append(env, args[0])
			args = args[1:]
		}
		if r.Image != "" {
			c.Image = r.Image
		}
	} else {
		if r.Image != "" {
			c.Image = r.Image
		}
		for k, v := range r.Env {
			env = append(env, k+"="+v)
		}
		slices.Sort(env)
	}
	if len(args) < 3 || args[0] != binary || args[1] != "serve" {
		return c, false
	}
	args = args[2:]
	if binary == "sglang" {
		if len(args) < 2 || args[0] != "--model-path" {
			return c, false
		}
		args = args[1:]
	}
	if args[0] != c.ID {
		return c, false
	}
	args = args[1:]
	tp, pp := 1, 1
	for len(args) > 0 {
		flag, value, has := strings.Cut(args[0], "=")
		args = args[1:]
		if !flagName.MatchString(flag) {
			return c, false
		}
		if !has && len(args) > 0 && !strings.HasPrefix(args[0], "--") {
			value = args[0]
			args = args[1:]
		}
		switch flag {
		case "--host", "--port", "--enable-metrics":
			continue
		case "--max-model-len", "--context-length":
			c.Context, _ = strconv.Atoi(value)
			if c.Context <= 0 {
				return c, false
			}
			continue
		case "--gpu-memory-utilization", "--mem-fraction-static":
			c.Memory = int(number(value)*100 + 0.5)
			continue
		case "--quantization":
			c.Quantization = value
			continue
		case "--tp", "--tp-size", "--tensor-parallel-size":
			tp, _ = strconv.Atoi(value)
		case "--pp", "--pp-size", "--pipeline-parallel-size":
			pp, _ = strconv.Atoi(value)
		}
		if value != "" {
			flag += "=" + value
		}
		flags = append(flags, flag)
	}
	if tp < 1 || pp < 1 || vendor != "CPU" && tp*pp > count {
		return c, false
	}
	c.Arguments = strings.Join(flags, "\n")
	c.Environment = strings.Join(env, "\n")
	return c, true
}
