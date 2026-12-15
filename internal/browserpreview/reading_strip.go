package browserpreview

import (
	"bytes"
	"context"
	"image"
	"image/draw"
	"image/png"
)

// readingStrip spaces out a single isolated, regularly pitched line. It operates
// only on the authorized PNG. It does not identify characters, inspect the DOM,
// or supply coordinates for actions. The original is always the first image.
func readingStrip(ctx context.Context, data []byte) []byte {
	// Avoid decoding large, busy screenshots. Bound dimensions before allocating
	// and leave ample room under the 5 MiB combined MCP image limit.
	if len(data) > 256<<10 || ctx.Err() != nil {
		return nil
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 2048 || cfg.Height > 1536 || cfg.Width*cfg.Height > 2<<20 {
		return nil
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil || ctx.Err() != nil {
		return nil
	}
	gray := image.NewGray(src.Bounds())
	draw.Draw(gray, gray.Bounds(), src, image.Point{}, draw.Src)
	// Require blank space above and below the line and a light background.
	var top, blank int
	for y := 0; y < cfg.Height; y++ {
		if ctx.Err() != nil {
			return nil
		}
		row := gray.Pix[y*gray.Stride : y*gray.Stride+cfg.Width]
		if !blankRow(row) {
			if blank >= 4 {
				top = y
			}
			blank = 0
			continue
		}
		blank++
		if blank != 4 || top < 4 {
			continue
		}
		bottom := y - 3
		if h := bottom - top; h < 16 || h > 128 {
			continue
		}
		line := image.Rect(0, top-4, cfg.Width, bottom+4)
		if detail := spacedLine(gray, src, line); detail != nil {
			var out bytes.Buffer
			if png.Encode(&out, detail) == nil && out.Len() <= 256<<10 {
				return out.Bytes()
			}
			return nil
		}
	}
	return nil
}

func blankRow(row []uint8) bool {
	for _, v := range row {
		if v < 240 {
			return false
		}
	}
	return true
}

// A complete blank column separates adjacent marks. Reject proportional text,
// natural word gaps, truncated edges and ambiguous lines rather than cutting ink.
func spacedLine(gray *image.Gray, src image.Image, line image.Rectangle) image.Image {
	var marks []image.Rectangle
	inside := false
	for x := 0; x < line.Dx(); x++ {
		ink := false
		for y := line.Min.Y; y < line.Max.Y; y++ {
			if gray.GrayAt(x, y).Y < 240 {
				ink = true
				break
			}
		}
		if ink && !inside {
			if x == 0 || len(marks) >= 32 {
				return nil
			}
			marks = append(marks, image.Rect(x, line.Min.Y, x+1, line.Max.Y))
		}
		if ink {
			marks[len(marks)-1].Max.X = x + 1
		}
		inside = ink
	}
	if inside || len(marks) < 8 {
		return nil
	}
	center := func(m image.Rectangle) int { return (m.Min.X + m.Max.X) / 2 }
	pitch := (center(marks[len(marks)-1]) - center(marks[0])) / (len(marks) - 1)
	if pitch < 10 || pitch > line.Dy()*2 {
		return nil
	}
	for i := 1; i < len(marks); i++ {
		step := center(marks[i]) - center(marks[i-1])
		if step < pitch-pitch/4 || step > pitch+pitch/4 {
			return nil
		}
	}

	// Copy whole groups, including punctuation and all inter-character space.
	// Only the added outer gutters and group breaks are synthetic.
	const group = 3
	start := marks[0].Min.X
	end := marks[len(marks)-1].Max.X
	width := end - start + pitch*(1+(len(marks)-1)/group)
	out := image.NewRGBA(image.Rect(0, 0, width, line.Dy()))
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	x := pitch / 2
	for i := group; i < len(marks)+group; i += group {
		right := end
		if i < len(marks) {
			right = (marks[i-1].Max.X + marks[i].Min.X) / 2
		}
		draw.Draw(out, image.Rect(x, 0, x+right-start, line.Dy()), src, image.Pt(start, line.Min.Y), draw.Src)
		x += right - start + pitch
		start = right
	}
	return out
}
