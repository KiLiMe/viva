//go:build !android

package linux

import (
	"strings"

	"github.com/vivaui/viva/gfx"
)

// GridOwner gives each run exclusive columns. Preserve small runs across line
// breaks, including their exact fractional origin and any clipped overhang.
type tileKey struct {
	family, value           string
	fonts                   fontSettings
	size                    float32
	color                   gfx.Color
	weight                  int32
	italic, ligatures       bool
	origin, span            float64
	width, height, baseline int
	lcd                     bool
}

type gridTile struct {
	key    tileKey
	x      int
	pixels []byte
}

type gridTiles struct {
	entries map[tileKey][]byte
	bytes   int
	pending []gridTile
}

// queue reports whether Cairo can skip this run.
func (c *gridTiles) queue(key tileKey, x int) bool {
	// LCD tiles hold coverage only. The current foreground lives in spans.
	if key.lcd {
		key.color = gfx.Color{}
	}
	pixels := c.entries[key]
	c.pending = append(c.pending, gridTile{key, x, pixels})
	return pixels != nil
}

// Wait for Cairo to flush before touching the surface, even on cache hits.
func (c *gridTiles) finish(dst []byte, stride int) {
	for _, t := range c.pending {
		k := t.key
		row := k.width * 4
		start := t.x * 4
		if t.pixels != nil {
			for y := 0; y < k.height; y++ {
				copy(dst[start+y*stride:], t.pixels[y*row:(y+1)*row])
			}
			continue
		}
		if c.entries[k] != nil {
			continue
		}
		if c.entries == nil || len(c.entries) >= 4096 || c.bytes+row*k.height > 8<<20 {
			c.entries = make(map[tileKey][]byte)
			c.bytes = 0
		}
		pixels := make([]byte, row*k.height)
		for y := 0; y < k.height; y++ {
			at := start + y*stride
			copy(pixels[y*row:], dst[at:at+row])
		}
		k.value = strings.Clone(k.value)
		c.entries[k] = pixels
		c.bytes += len(pixels)
	}
}

func (c *gridTiles) resetPending() {
	clear(c.pending)
	c.pending = c.pending[:0]
}

func cacheableGrid(runs []gfx.TextRun, height int) bool {
	if len(runs) < 2 || height > 128 {
		return false
	}
	var end int64
	for _, r := range runs {
		// Decorations extend outside the clip, so they cannot be part of a tile.
		if r.Underline || r.Strike || r.Cells <= 0 || int64(r.Column) < end {
			return false
		}
		end = int64(r.Column) + int64(r.Cells)
	}
	return true
}
