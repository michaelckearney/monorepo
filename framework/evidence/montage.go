// Package evidence cuts the framework's E2E recordings without replaying tests.
package evidence

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type Index map[string]int64

func Parse(raw []byte) (Index, error) {
	var points Index
	if err := json.Unmarshal(raw, &points); err != nil {
		return nil, err
	}
	if _, ok := points["start"]; !ok || points["end"] <= points["start"] {
		return nil, fmt.Errorf("invalid scenario timestamps")
	}
	for name, v := range points {
		if v < points["start"] || v > points["end"] || name == "" {
			return nil, fmt.Errorf("invalid checkpoint %q", name)
		}
	}
	return points, nil
}

func (p Index) Names() []string {
	names := make([]string, 0, len(p))
	for name := range p {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if p[names[i]] == p[names[j]] {
			return names[i] < names[j]
		}
		return p[names[i]] < p[names[j]]
	})
	return names
}

type Clip struct {
	Source     string
	Start, End int64
	Before     bool
}

func (p Index) Span(source, from, to string, before bool) (Clip, error) {
	a, ok := p[from]
	b, ok2 := p[to]
	if !ok || !ok2 || a >= b {
		return Clip{}, fmt.Errorf("choose an ordered span from %s", strings.Join(p.Names(), " → "))
	}
	return Clip{source, a, b, before}, nil
}

// Normalize each selected span separately. Hold the last frame so the
// result of the last action stays visible even for a fast test.
func FFmpeg(clips []Clip, output string) []string {
	args := []string{"ffmpeg", "-nostdin", "-loglevel", "error", "-y"}
	var filters, streams []string
	for i, c := range clips {
		args = append(args, "-ss", fmt.Sprintf("%.3f", float64(c.Start)/1000), "-t", fmt.Sprintf("%.3f", float64(c.End-c.Start)/1000+0.04), "-i", c.Source)
		label := "After"
		if c.Before {
			label = "Before"
		}
		filters = append(filters, fmt.Sprintf("[%d:v]setpts=PTS-STARTPTS,scale=960:540:force_original_aspect_ratio=decrease,pad=960:540:(ow-iw)/2:(oh-ih)/2,setsar=1,fps=25,tpad=stop_mode=clone:stop_duration=0.8,drawtext=text=%s:fontsize=22:fontcolor=white:box=1:boxcolor=black@0.8:boxborderw=8:x=14:y=14[v%d]", i, label, i))
		streams = append(streams, fmt.Sprintf("[v%d]", i))
	}
	filters = append(filters, strings.Join(streams, "")+fmt.Sprintf("concat=n=%d:v=1:a=0[out]", len(clips)))
	return append(args, "-filter_complex", strings.Join(filters, ";"), "-map", "[out]", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "+faststart", output)
}
