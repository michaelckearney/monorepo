package evidence

import (
	"context"
	"fmt"
	"image/color"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

// A browser's video clock starts independently of the test clock. In
// particular, a slow first page can shift a short scenario by seconds.
// Match each checkpoint's screenshot against nearby frames, in order.
const width, height = 64, 36
const frameMS = 40

type thumbnail [width * height]byte

func thumb(file string) (thumbnail, error) {
	var pixels thumbnail
	src, err := os.Open(file)
	if err != nil {
		return pixels, err
	}
	defer src.Close()
	img, err := png.Decode(src)
	if err != nil {
		return pixels, err
	}
	bounds := img.Bounds()
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			var sum, n int
			for py := y * bounds.Dy() / height; py < (y+1)*bounds.Dy()/height; py++ {
				for px := x * bounds.Dx() / width; px < (x+1)*bounds.Dx()/width; px++ {
					sum += int(color.GrayModel.Convert(img.At(px, py)).(color.Gray).Y)
					n++
				}
			}
			if n > 0 {
				pixels[y*width+x] = byte(sum / n)
			}
		}
	}
	return pixels, nil
}

func Align(ctx context.Context, dir string, points Index) error {
	names := points.Names()
	targets := make([]thumbnail, len(names))
	for i, name := range names {
		image, err := thumb(filepath.Join(dir, "screenshots", name+".png"))
		if err != nil {
			return err
		}
		targets[i] = image
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-loglevel", "error", "-i", filepath.Join(dir, "scenario.webm"), "-vf", "fps=25,scale=64:36:flags=area,format=gray", "-f", "rawvideo", "-")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	var frames []thumbnail
	for {
		var f thumbnail
		if _, err = io.ReadFull(out, f[:]); err != nil {
			break
		}
		frames = append(frames, f)
	}
	if wait := cmd.Wait(); wait != nil {
		return wait
	}
	if err != io.EOF {
		return err
	}
	if len(frames) < len(names) {
		return fmt.Errorf("video has too few frames for %d checkpoints", len(names))
	}
	previous := -1
	for i, name := range names {
		expected := int(points[name] / frameMS)
		first, last := previous+1, len(frames)-len(names)+i
		best, score := first, int(^uint(0)>>1)
		for j := first; j <= last; j++ {
			delta := j - expected
			if delta < 0 {
				delta = -delta
			}
			if delta > 75 && j > first && j < last {
				continue
			}
			distance := delta * 3
			for k, p := range targets[i] {
				d := int(p) - int(frames[j][k])
				distance += d * d
			}
			if distance < score {
				best, score = j, distance
			}
		}
		points[name] = int64(best * frameMS)
		previous = best
	}
	return nil
}
