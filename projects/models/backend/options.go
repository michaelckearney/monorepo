package backend

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

func (c Config) typedFlags() []string {
	tensor, pipeline := "--tensor-parallel-size", "--pipeline-parallel-size"
	if c.Engine == "SGLang" {
		tensor, pipeline = "--tp-size", "--pp-size"
	}
	var args []string
	for _, opt := range []struct {
		flag  string
		value int
	}{
		{tensor, c.Tensor}, {pipeline, c.Pipeline}, {"--max-num-seqs", c.MaxSequences}, {"--max-running-requests", c.MaxRequests},
	} {
		if opt.value > 0 {
			args = append(args, opt.flag+"="+strconv.Itoa(opt.value))
		}
	}
	if c.DType != "" {
		args = append(args, "--dtype="+c.DType)
	}
	return args
}

func validateOptions(c Config) error {
	seen := map[string]bool{}
	for _, line := range strings.Split(c.Environment, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, _, ok := strings.Cut(line, "=")
		if !ok || !envName.MatchString(key) || seen[key] {
			return fmt.Errorf("Check environment variable %q", key)
		}
		seen[key] = true
	}
	for _, line := range strings.Split(c.Arguments, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		flag, _, _ := strings.Cut(line, "=")
		if !flagName.MatchString(flag) {
			return fmt.Errorf("Use one --flag=value per line: %q", flag)
		}
		switch flag {
		case "--host", "--port", "--model", "--model-path", "--enable-metrics", "--served-model-name", "--revision", "--config", "--quantization", "--max-model-len", "--context-length", "--gpu-memory-utilization", "--mem-fraction-static", "--nnodes", "--node-rank", "--dist-init-addr":
			return fmt.Errorf("Managed or unsupported flag %s", flag)
		case "--tp", "--tp-size", "--tensor-parallel-size", "--pp", "--pp-size", "--pipeline-parallel-size", "--dtype", "--max-num-seqs", "--max-running-requests":
			if c.Count > 0 {
				return fmt.Errorf("Use the typed setting for %s", flag)
			}
		}
	}
	return nil
}

// Only recognized options are consumed. Preserve unknown flags, including
// JSON and quoted values, as single arguments without invoking a shell.
func (c *Control) ParseOptions(cfg Config) (Config, error) {
	var extra []string
	for _, line := range strings.Split(cfg.Arguments, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		flag, value, has := strings.Cut(line, "=")
		if !has {
			flag, value, has = strings.Cut(line, " ")
		}
		value = strings.TrimSpace(value)
		if has && value == "" {
			return cfg, fmt.Errorf("Missing value for %s", flag)
		}
		var field *int
		switch flag {
		case "--tp", "--tp-size", "--tensor-parallel-size":
			field = &cfg.Tensor
		case "--pp", "--pp-size", "--pipeline-parallel-size":
			field = &cfg.Pipeline
		case "--max-num-seqs":
			field = &cfg.MaxSequences
		case "--max-running-requests":
			field = &cfg.MaxRequests
		case "--max-model-len", "--context-length":
			field = &cfg.Context
		case "--quantization":
			cfg.Quantization = value
		case "--dtype":
			cfg.DType = value
		case "--gpu-memory-utilization", "--mem-fraction-static":
			n, err := strconv.ParseFloat(value, 64)
			if err != nil || n <= 0 || n > 1 {
				return cfg, errors.New("Enter a memory fraction between 0 and 1")
			}
			cfg.Memory = int(n*100 + 0.5)
		default:
			if has {
				line = flag + "=" + value
			}
			extra = append(extra, line)
		}
		if field != nil {
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 {
				return cfg, fmt.Errorf("Check %s", flag)
			}
			*field = n
		}
	}
	cfg.Arguments = strings.Join(extra, "\n")
	return cfg, validateOptions(cfg)
}
